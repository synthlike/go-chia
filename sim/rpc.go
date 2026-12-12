package sim

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/rpc"
)

// Handler serves s over HTTP as a full node's RPC API, so that rpc.Client,
// and code written against it, can run against the simulator:
//
//	srv := httptest.NewServer(s.Handler())
//	node := rpc.New(srv.URL)
//
// It answers the routes rpc.Client calls (get_blockchain_state,
// get_coin_record_by_name, get_coin_records_by_puzzle_hash,
// get_coin_records_by_puzzle_hashes, get_coin_records_by_hint,
// get_coin_records_by_parent_ids, get_coin_records_by_names,
// get_puzzle_and_solution, push_tx and get_fee_estimate) with the node's
// fields and errors, and two of chia's simulator routes: farm_block, which
// takes a number of blocks and makes no rewards, and get_all_coins.
//
// Fee estimates are always zero: the simulator's mempool is never full.
func (s *Sim) Handler() http.Handler { return handler{s} }

type handler struct{ s *Sim }

// apiError is chia's RpcError: a code from RpcErrorCodes, a message, and
// the structured error's message and data.
type apiError struct {
	code, message, structured string
	data                      map[string]any
}

func (e *apiError) Error() string { return e.message }

func simpleError(code, message string) *apiError {
	return &apiError{code: code, message: message, structured: message, data: map[string]any{}}
}

// request is a route's JSON body, field by field.
type request map[string]json.RawMessage

// get decodes the field key into v; ok is false if it is absent.
func (r request) get(key string, v any) (ok bool, err error) {
	raw, ok := r[key]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return true, simpleError("UNKNOWN", fmt.Sprintf("%s: %v", key, err))
	}
	return true, nil
}

// need decodes a required field, or fails with code and message.
func (r request) need(key string, v any, code, message string) error {
	ok, err := r.get(key, v)
	if err == nil && !ok {
		err = simpleError(code, message)
	}
	return err
}

func (r request) query() (rpc.CoinQuery, error) {
	var q rpc.CoinQuery
	for key, v := range map[string]any{"include_spent_coins": &q.IncludeSpent, "start_height": &q.StartHeight, "end_height": &q.EndHeight} {
		if _, err := r.get(key, v); err != nil {
			return q, err
		}
	}
	return q, nil
}

type route func(s *Sim, r request) (map[string]any, error)

var routes = map[string]route{
	"get_blockchain_state":              blockchainState,
	"get_coin_record_by_name":           coinRecordByName,
	"get_coin_records_by_puzzle_hash":   byPuzzleHash,
	"get_coin_records_by_puzzle_hashes": byPuzzleHashes,
	"get_coin_records_by_hint":          byHint,
	"get_coin_records_by_parent_ids":    byParentIDs,
	"get_coin_records_by_names":         byNames,
	"get_puzzle_and_solution":           puzzleAndSolution,
	"push_tx":                           pushTx,
	"get_fee_estimate":                  feeEstimate,
	"farm_block":                        farmBlock,
	"get_all_coins":                     allCoins,
}

func (h handler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimPrefix(req.URL.Path, "/")
	fn, ok := routes[name]
	switch {
	case !ok:
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "no route " + name})
		return
	case req.Method != http.MethodPost:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"success": false, "error": "use POST"})
		return
	}
	const maxBody = 64 << 20
	body, err := io.ReadAll(io.LimitReader(req.Body, maxBody+1))
	if err == nil && len(body) > maxBody {
		err = fmt.Errorf("request body exceeds %d bytes", maxBody)
	}
	r := request{}
	if err == nil && len(strings.TrimSpace(string(body))) > 0 {
		err = json.Unmarshal(body, &r)
	}
	var resp map[string]any
	if err != nil {
		err = simpleError("UNKNOWN", err.Error())
	} else {
		resp, err = fn(h.s, r)
	}
	if err != nil {
		var e *apiError
		if !errors.As(err, &e) {
			e = simpleError("UNKNOWN", err.Error())
		}
		resp = map[string]any{
			"success":         false,
			"error":           e.message,
			"structuredError": map[string]any{"code": e.code, "message": e.structured, "data": e.data},
		}
	} else {
		resp["success"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// headerHash is a stand-in for the hash of the block at height.
func headerHash(height uint32) chia.Bytes32 {
	return sha256.Sum256(binary.BigEndian.AppendUint32([]byte("sim block"), height))
}

func blockchainState(s *Sim, _ request) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cost, fees uint64
	for _, it := range s.mempool {
		cost += it.cost()
		fees += it.fee
	}
	var prevHeight uint32
	if s.height > 0 {
		prevHeight = s.height - 1
	}
	return map[string]any{"blockchain_state": map[string]any{
		"peak": map[string]any{
			"height":                        s.height,
			"header_hash":                   headerHash(s.height),
			"prev_hash":                     headerHash(prevHeight),
			"prev_transaction_block_height": prevHeight,
			"timestamp":                     s.timestamp,
			"fees":                          s.lastFees,
		},
		"sync":                          map[string]any{"synced": true, "sync_mode": false, "sync_tip_height": 0, "sync_progress_height": 0},
		"genesis_challenge_initialized": true,
		"difficulty":                    0,
		"space":                         0,
		"average_block_time":            s.blockTime,
		"mempool_size":                  len(s.mempool),
		"mempool_cost":                  cost,
		"mempool_fees":                  fees,
		"mempool_min_fees":              map[string]any{"cost_5000000": 0},
		"mempool_max_total_cost":        10 * MaxBlockCost,
		"block_max_cost":                MaxBlockCost,
	}}, nil
}

func coinRecordByName(s *Sim, r request) (map[string]any, error) {
	var id chia.Bytes32
	if err := r.need("name", &id, "NAME_NOT_IN_REQUEST", "Name not in request"); err != nil {
		return nil, err
	}
	rec, ok := s.CoinRecord(id)
	if !ok {
		return nil, &apiError{
			code:       "COIN_RECORD_NOT_FOUND",
			message:    fmt.Sprintf("Coin record 0x%s not found", id),
			structured: "Coin record not found",
			data:       map[string]any{"name": id.String()},
		}
	}
	return map[string]any{"coin_record": rec}, nil
}

// records is a coin_records answer: [] rather than null when empty.
func records(rs []rpc.CoinRecord) map[string]any {
	if rs == nil {
		rs = []rpc.CoinRecord{}
	}
	return map[string]any{"coin_records": rs}
}

// lookup is a get_coin_records_by_* route: key holds a T, which find
// looks up.
func lookup[T any](key, code, message string, find func(*Sim, T, rpc.CoinQuery) []rpc.CoinRecord) route {
	return func(s *Sim, r request) (map[string]any, error) {
		var v T
		if err := r.need(key, &v, code, message); err != nil {
			return nil, err
		}
		q, err := r.query()
		if err != nil {
			return nil, err
		}
		return records(find(s, v, q)), nil
	}
}

var (
	byPuzzleHash = lookup("puzzle_hash", "PUZZLE_HASH_NOT_IN_REQUEST", "Puzzle hash not in request",
		(*Sim).CoinRecordsByPuzzleHash)
	byPuzzleHashes = lookup("puzzle_hashes", "PUZZLE_HASHES_NOT_IN_REQUEST", "Puzzle hashes not in request",
		(*Sim).CoinRecordsByPuzzleHashes)
	byHint      = lookup("hint", "HINT_NOT_IN_REQUEST", "Hint not in request", (*Sim).CoinRecordsByHint)
	byParentIDs = lookup("parent_ids", "PARENT_IDS_NOT_IN_REQUEST", "Parent IDs not in request",
		(*Sim).CoinRecordsByParentIDs)
	byNames = lookup("names", "NAMES_NOT_IN_REQUEST", "Names not in request", (*Sim).CoinRecordsByNames)
)

func allCoins(s *Sim, r request) (map[string]any, error) {
	q, err := r.query()
	if err != nil {
		return nil, err
	}
	return records(s.query(rpc.CoinQuery{IncludeSpent: q.IncludeSpent}, func(*record) bool { return true })), nil
}

func puzzleAndSolution(s *Sim, r request) (map[string]any, error) {
	var id chia.Bytes32
	var height uint32
	if err := r.need("coin_id", &id, "UNKNOWN", "'coin_id'"); err != nil {
		return nil, err
	}
	if err := r.need("height", &height, "UNKNOWN", "'height'"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	var rec rpc.CoinRecord
	var spend chia.CoinSpend
	rCoin, ok := s.coins[id]
	spent := ok && rCoin.spend != nil
	if ok {
		rec = rCoin.CoinRecord
		if spent {
			spend = cloneSpend(*rCoin.spend)
		}
	}
	s.mu.Unlock()
	if !ok || !spent || rec.SpentBlockIndex != height {
		return nil, &apiError{
			code:       "INVALID_HEIGHT_FOR_COIN",
			message:    fmt.Sprintf("Invalid height %d. coin record %+v", height, rec),
			structured: "Invalid height for coin record",
			data:       map[string]any{"height": height},
		}
	}
	return map[string]any{"coin_solution": spend}, nil
}

func pushTx(s *Sim, r request) (map[string]any, error) {
	var sb chia.SpendBundle
	if err := r.need("spend_bundle", &sb, "SPEND_BUNDLE_NOT_IN_REQUEST", "Spend bundle not in request"); err != nil {
		return nil, err
	}
	status, err := s.PushTx(sb)
	if status != "" {
		return map[string]any{"status": status}, nil
	}
	var e *Error
	if !errors.As(err, &e) {
		return nil, err
	}
	id := sb.ID()
	return nil, &apiError{
		code:       "TRANSACTION_FAILED",
		message:    fmt.Sprintf("Failed to include transaction %s, error %s", id, e.Code),
		structured: "Failed to include transaction",
		data:       map[string]any{"spend_name": id.String(), "error": e.Code.String()},
	}
}

func feeEstimate(s *Sim, r request) (map[string]any, error) {
	var times []int64
	if err := r.need("target_times", &times, "TARGET_TIMES_REQUIRED", "Request must contain 'target_times' array"); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(times, func(t int64) bool { return t < 0 }) {
		return nil, simpleError("TARGET_TIMES_NON_NEGATIVE", "'target_times' array members must be non-negative")
	}
	n := 0
	options := []string{"spend_bundle", "cost", "spend_type"}
	for _, k := range options {
		if _, ok := r[k]; ok {
			n++
		}
	}
	if n != 1 {
		return nil, &apiError{
			code:       "REQUEST_MUST_CONTAIN_EXACTLY_ONE",
			message:    fmt.Sprintf("Request must contain exactly one of %q", options),
			structured: "Request must contain exactly one of the required options",
			data:       map[string]any{"options": options},
		}
	}
	slices.Sort(times)
	s.mu.Lock()
	defer s.mu.Unlock()
	var cost, fees uint64
	for _, it := range s.mempool {
		cost += it.cost()
		fees += it.fee
	}
	rate := 0.0
	if s.lastCost > 0 {
		rate = float64(s.lastFees) / float64(s.lastCost)
	}
	return map[string]any{
		"estimates":            make([]uint64, len(times)),
		"target_times":         times,
		"current_fee_rate":     0,
		"mempool_size":         cost,
		"mempool_fees":         fees,
		"num_spends":           len(s.mempool),
		"mempool_max_size":     10 * MaxBlockCost,
		"full_node_synced":     true,
		"peak_height":          s.height,
		"last_peak_timestamp":  s.timestamp,
		"node_time_utc":        s.timestamp,
		"last_block_cost":      s.lastCost,
		"fees_last_block":      s.lastFees,
		"fee_rate_last_block":  rate,
		"last_tx_block_height": s.height,
	}, nil
}

func farmBlock(s *Sim, r request) (map[string]any, error) {
	blocks := 1
	if _, err := r.get("blocks", &blocks); err != nil {
		return nil, err
	}
	if blocks < 0 || blocks > 10_000 {
		return nil, simpleError("UNKNOWN", fmt.Sprintf("blocks %d out of range [0, 10000]", blocks))
	}
	var addr string
	if ok, err := r.get("address", &addr); err != nil {
		return nil, err
	} else if ok {
		if _, _, err := address.Decode(addr); err != nil {
			return nil, simpleError("UNKNOWN", err.Error())
		}
	}
	s.FarmBlocks(blocks)
	return map[string]any{"new_peak_height": s.Height()}, nil
}
