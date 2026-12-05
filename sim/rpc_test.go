package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
)

func serve(t *testing.T, s *Sim) *rpc.Client {
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return rpc.New(srv.URL)
}

func farm(t *testing.T, node *rpc.Client, blocks int) uint32 {
	t.Helper()
	var r struct {
		Height uint32 `json:"new_peak_height"`
	}
	if err := node.Call(context.Background(), "farm_block", map[string]any{"blocks": blocks}, &r); err != nil {
		t.Fatal(err)
	}
	return r.Height
}

// TestRPCCAT issues and sends a CAT with every chain access through
// rpc.Client, as an application talking to a node would.
func TestRPCCAT(t *testing.T) {
	ctx := context.Background()
	s := New()
	node := serve(t, s)
	alice, bob := newWallet(1), newWallet(2)
	s.Mint(alice.PuzzleHash(), 1_000_000)

	recs, err := node.CoinRecordsByPuzzleHash(ctx, alice.PuzzleHash(), rpc.CoinQuery{})
	if err != nil || len(recs) != 1 {
		t.Fatalf("alice's coins: %v, %v", recs, err)
	}
	issued, err := cat.IssueGenesisByCoinID(alice.Layer, []chia.Coin{recs[0].Coin}, 1000, 0, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	if status, err := node.PushTx(ctx, alice.bundle(t, s, issued.Spends)); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("PushTx: %q, %v", status, err)
	}
	if h := farm(t, node, 1); h != 10_000_001 {
		t.Fatalf("new peak %d", h)
	}

	cats := func(w wallet) []cat.Cat {
		recs, err := node.CoinRecordsByHint(ctx, w.PuzzleHash(), rpc.CoinQuery{})
		if err != nil {
			t.Fatal(err)
		}
		var out []cat.Cat
		for _, r := range recs {
			parent, err := node.ParentSpend(ctx, r.Coin)
			if err != nil {
				t.Fatal(err)
			}
			if c, err := cat.FromParentSpend(parent, r.Coin); err == nil && c.AssetID == issued.AssetID {
				out = append(out, c)
			}
		}
		return out
	}
	spends, err := cat.Send(alice.Layer, cats(alice), []standard.Payment{standard.Hinted(bob.PuzzleHash(), 300)}, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	sb := alice.bundle(t, s, spends)
	if _, err := node.PushTx(ctx, sb); err != nil {
		t.Fatal(err)
	}
	farm(t, node, 1)
	if got := cats(bob); len(got) != 1 || got[0].Coin.Amount != 300 {
		t.Fatalf("bob's CATs: %+v", got)
	}

	// the node's answer to a double spend
	_, err = node.PushTx(ctx, sb)
	var e *rpc.Error
	if !errors.As(err, &e) || e.Code != "TRANSACTION_FAILED" || e.Data["error"] != "DOUBLE_SPEND" || e.Data["spend_name"] != sb.ID().String() {
		t.Fatalf("double spend: %#v", err)
	}
}

func TestRPCRoutes(t *testing.T) {
	ctx := context.Background()
	s := New()
	node := serve(t, s)
	alice := newWallet(1)
	coin := s.Mint(alice.PuzzleHash(), 1000)

	st, err := node.BlockchainState(ctx)
	if err != nil || st.Peak.Height != s.Height() || st.Peak.Timestamp == nil || *st.Peak.Timestamp != s.Timestamp() || !st.Sync.Synced {
		t.Fatalf("blockchain state %+v, %v", st, err)
	}
	if r, err := node.CoinRecord(ctx, coin.ID()); err != nil || r.Coin != coin || r.Spent {
		t.Fatalf("coin record %+v, %v", r, err)
	}
	if _, err := node.CoinRecord(ctx, chia.Bytes32{1}); !rpc.IsNotFound(err) {
		t.Fatalf("missing coin: %v", err)
	}
	if r, err := node.CoinRecordsByNames(ctx, []chia.Bytes32{coin.ID()}, rpc.CoinQuery{}); err != nil || len(r) != 1 {
		t.Fatalf("by names: %v, %v", r, err)
	}
	if r, err := node.CoinRecordsByParentIDs(ctx, []chia.Bytes32{{9}}, rpc.CoinQuery{}); err != nil || len(r) != 0 {
		t.Fatalf("by parent IDs: %v, %v", r, err)
	}

	// pending, then farmed: through the node
	spends, _ := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash(), conditions.AssertHeightRelative(1))
	if status, err := node.PushTx(ctx, alice.bundle(t, s, spends)); err != nil || status != rpc.StatusPending {
		t.Fatalf("PushTx: %q, %v", status, err)
	}
	height := farm(t, node, 2)
	r, err := node.CoinRecordsByPuzzleHashes(ctx, []chia.Bytes32{alice.PuzzleHash()}, rpc.CoinQuery{IncludeSpent: true})
	if err != nil || len(r) != 2 || r[0].SpentBlockIndex != height {
		t.Fatalf("records after farming: %+v, %v", r, err)
	}
	if _, err := node.PuzzleAndSolution(ctx, coin.ID(), height-1); err == nil {
		t.Fatal("puzzle and solution at the wrong height")
	}
	if cs, err := node.PuzzleAndSolution(ctx, coin.ID(), height); err != nil || cs.Coin != coin {
		t.Fatalf("puzzle and solution: %v", err)
	}

	fe, err := node.FeeEstimate(ctx, 5_000_000, []uint64{300, 60})
	if err != nil || len(fe.Estimates) != 2 || fe.TargetTimes[0] != 60 || fe.PeakHeight != height {
		t.Fatalf("fee estimate %+v, %v", fe, err)
	}

	var e *rpc.Error
	err = node.Call(ctx, "get_coin_records_by_puzzle_hash", map[string]any{}, nil)
	if !errors.As(err, &e) || e.Code != "PUZZLE_HASH_NOT_IN_REQUEST" {
		t.Fatalf("missing puzzle hash: %v", err)
	}
	if err := node.Call(ctx, "get_routes", nil, nil); err == nil {
		t.Fatal("an unknown route answered")
	}
}

// keys lists the paths of the object keys in a JSON value.
func keys(v any, prefix string, out map[string]bool) {
	if m, ok := v.(map[string]any); ok {
		for k, x := range m {
			out[prefix+k] = true
			keys(x, prefix+k+".", out)
		}
	}
}

// TestRPCFieldsMatchNode checks that the handler answers only with fields
// a real node's answers have, as recorded in ../rpc/testdata.
func TestRPCFieldsMatchNode(t *testing.T) {
	s := New()
	alice := newWallet(1)
	coin := s.Mint(alice.PuzzleHash(), 1000)
	spends, _ := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash())
	if _, err := s.PushTx(alice.bundle(t, s, spends)); err != nil {
		t.Fatal(err)
	}
	b := s.Farm()
	h := s.Handler()
	for _, tc := range []struct {
		file, route string
		req         map[string]any
	}{
		{"get_blockchain_state", "get_blockchain_state", nil},
		{"get_coin_record_by_name", "get_coin_record_by_name", map[string]any{"name": coin.ID()}},
		{"not_found", "get_coin_record_by_name", map[string]any{"name": chia.Bytes32{1}}},
		{"get_puzzle_and_solution", "get_puzzle_and_solution", map[string]any{"coin_id": coin.ID(), "height": b.Height}},
		{"get_fee_estimate", "get_fee_estimate", map[string]any{"cost": 1, "target_times": []int{60}}},
	} {
		raw, err := os.ReadFile("../rpc/testdata/" + tc.file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var node any
		json.Unmarshal(raw, &node)
		want := map[string]bool{}
		keys(node, "", want)

		body, _ := json.Marshal(tc.req)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/"+tc.route, bytes.NewReader(body)))
		var ours any
		json.Unmarshal(w.Body.Bytes(), &ours)
		got := map[string]bool{}
		keys(ours, "", got)
		var extra []string
		for k := range got {
			if !want[k] {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		if len(extra) > 0 || len(got) == 0 {
			t.Errorf("%s: fields a node does not send: %v (answer %s)", tc.file, extra, w.Body.String())
		}
	}
}

// TestRPCConcurrent pushes, reads and farms from several goroutines at
// once; run it with -race.
func TestRPCConcurrent(t *testing.T) {
	ctx := context.Background()
	s := New()
	node := serve(t, s)
	alice := newWallet(1)
	var bundles []chia.SpendBundle
	for range 8 {
		coin := s.Mint(alice.PuzzleHash(), 1000)
		spends, _ := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash())
		bundles = append(bundles, alice.bundle(t, s, spends))
	}
	errs := make(chan error, len(bundles))
	for _, sb := range bundles {
		go func() {
			_, err := node.PushTx(ctx, sb)
			if err == nil {
				_, err = node.CoinRecordsByPuzzleHash(ctx, alice.PuzzleHash(), rpc.CoinQuery{IncludeSpent: true})
			}
			if err == nil {
				_, err = node.BlockchainState(ctx)
			}
			errs <- err
		}()
	}
	for range 3 {
		s.Farm()
	}
	for range bundles {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	s.Farm()
	if r := s.CoinRecordsByPuzzleHash(alice.PuzzleHash(), rpc.CoinQuery{}); len(r) != len(bundles) {
		t.Fatalf("%d unspent coins, want %d", len(r), len(bundles))
	}
}
