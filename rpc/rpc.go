// Package rpc is a client for the Chia full node RPC API, as hosted
// services such as coinset.org serve it: finding coins, fetching the
// spends that created them, estimating fees and submitting transactions.
package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/synthlike/go-chia/chia"
)

// Hosted endpoints that need no credentials.
const (
	MainnetURL   = "https://api.coinset.org"
	Testnet11URL = "https://testnet11.api.coinset.org"
)

// Client calls a full node RPC endpoint.
type Client struct {
	base   string
	http   *http.Client
	header http.Header
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient makes the client use h, for timeouts, proxies or TLS
// client certificates (which a node's own RPC port needs). A nil h is ignored.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithHeader adds a header to every request, such as an API key.
func WithHeader(key, value string) Option { return func(c *Client) { c.header.Add(key, value) } }

// New is a client for the endpoint at baseURL, such as MainnetURL.
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		base:   strings.TrimRight(baseURL, "/"),
		http:   &http.Client{Timeout: 30 * time.Second},
		header: http.Header{},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Error is a request the node answered with success: false.
type Error struct {
	Route   string
	Message string
	// Code is the node's error code, such as COIN_RECORD_NOT_FOUND or
	// TRANSACTION_FAILED, when it gives one.
	Code string
	// Data holds the error's details, such as the mempool's reason for
	// rejecting a transaction under "error".
	Data map[string]any
}

func (e *Error) Error() string { return fmt.Sprintf("rpc %s: %s", e.Route, e.Message) }

// IsNotFound reports whether err is the node's answer that a coin record
// does not exist.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == "COIN_RECORD_NOT_FOUND"
}

// Call posts request to route and decodes the answer into response. It
// is for routes this package has no method for.
func (c *Client) Call(ctx context.Context, route string, request, response any) error {
	if request == nil {
		request = struct{}{}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	route = strings.TrimLeft(route, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/"+route, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.header {
		req.Header[k] = slices.Clone(v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("rpc %s: %w", route, err)
	}
	defer resp.Body.Close()
	const maxResponse = 64 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("rpc %s: %w", route, err)
	}
	if len(data) > maxResponse {
		return fmt.Errorf("rpc %s: response exceeds %d bytes", route, maxResponse)
	}
	var status struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
		Struct  *struct {
			Code string         `json:"code"`
			Data map[string]any `json:"data"`
		} `json:"structuredError"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return fmt.Errorf("rpc %s: HTTP %d, not JSON: %.200s", route, resp.StatusCode, data)
	}
	if !status.Success {
		e := &Error{Route: route, Message: status.Error}
		if e.Message == "" {
			e.Message = fmt.Sprintf("HTTP %d: %.200s", resp.StatusCode, data)
		}
		if status.Struct != nil {
			e.Code, e.Data = status.Struct.Code, status.Struct.Data
		}
		return e
	}
	if response == nil {
		return nil
	}
	if err := json.Unmarshal(data, response); err != nil {
		return fmt.Errorf("rpc %s: %w", route, err)
	}
	return nil
}

// BlockchainState is the node's view of the chain.
type BlockchainState struct {
	Peak struct {
		Height     uint32       `json:"height"`
		HeaderHash chia.Bytes32 `json:"header_hash"`
		// Timestamp is set only for transaction blocks.
		Timestamp *uint64 `json:"timestamp"`
	} `json:"peak"`
	Sync struct {
		Synced             bool   `json:"synced"`
		SyncMode           bool   `json:"sync_mode"`
		SyncTipHeight      uint32 `json:"sync_tip_height"`
		SyncProgressHeight uint32 `json:"sync_progress_height"`
	} `json:"sync"`
	Difficulty          uint64      `json:"difficulty"`
	Space               json.Number `json:"space"`
	MempoolSize         uint64      `json:"mempool_size"`
	MempoolCost         uint64      `json:"mempool_cost"`
	MempoolFees         uint64      `json:"mempool_fees"`
	MempoolMaxTotalCost uint64      `json:"mempool_max_total_cost"`
	BlockMaxCost        uint64      `json:"block_max_cost"`
}

// BlockchainState returns the node's peak and sync status.
func (c *Client) BlockchainState(ctx context.Context) (BlockchainState, error) {
	var r struct {
		State BlockchainState `json:"blockchain_state"`
	}
	err := c.Call(ctx, "get_blockchain_state", nil, &r)
	return r.State, err
}

// CoinRecord is a coin with where it was created and spent.
type CoinRecord struct {
	Coin                chia.Coin `json:"coin"`
	ConfirmedBlockIndex uint32    `json:"confirmed_block_index"`
	// SpentBlockIndex is 0 for an unspent coin.
	SpentBlockIndex uint32 `json:"spent_block_index"`
	Spent           bool   `json:"spent"`
	Coinbase        bool   `json:"coinbase"`
	// Timestamp is when the coin was created.
	Timestamp uint64 `json:"timestamp"`
}

// CoinQuery narrows coin record lookups. The zero value asks for unspent
// coins at any height.
type CoinQuery struct {
	IncludeSpent bool
	// StartHeight and EndHeight, if not zero, bound the confirmation
	// height: StartHeight <= height < EndHeight.
	StartHeight, EndHeight uint32
}

func (q CoinQuery) fields(m map[string]any) map[string]any {
	m["include_spent_coins"] = q.IncludeSpent
	if q.StartHeight != 0 {
		m["start_height"] = q.StartHeight
	}
	if q.EndHeight != 0 {
		m["end_height"] = q.EndHeight
	}
	return m
}

// CoinRecord returns the record of the coin with this ID. A coin the node
// does not know gives an error for which IsNotFound is true.
func (c *Client) CoinRecord(ctx context.Context, id chia.Bytes32) (CoinRecord, error) {
	var r struct {
		Record CoinRecord `json:"coin_record"`
	}
	err := c.Call(ctx, "get_coin_record_by_name", map[string]any{"name": id}, &r)
	return r.Record, err
}

func (c *Client) coinRecords(ctx context.Context, route string, req map[string]any) ([]CoinRecord, error) {
	var r struct {
		Records []CoinRecord `json:"coin_records"`
	}
	err := c.Call(ctx, route, req, &r)
	return r.Records, err
}

// CoinRecordsByPuzzleHash returns the coins locked by a puzzle hash.
func (c *Client) CoinRecordsByPuzzleHash(ctx context.Context, ph chia.Bytes32, q CoinQuery) ([]CoinRecord, error) {
	return c.coinRecords(ctx, "get_coin_records_by_puzzle_hash", q.fields(map[string]any{"puzzle_hash": ph}))
}

func nonNilBytes32(s []chia.Bytes32) []chia.Bytes32 {
	if s == nil {
		return []chia.Bytes32{}
	}
	return s
}

// CoinRecordsByPuzzleHashes returns the coins locked by any of the puzzle
// hashes.
func (c *Client) CoinRecordsByPuzzleHashes(ctx context.Context, phs []chia.Bytes32, q CoinQuery) ([]CoinRecord, error) {
	return c.coinRecords(ctx, "get_coin_records_by_puzzle_hashes", q.fields(map[string]any{"puzzle_hashes": nonNilBytes32(phs)}))
}

// CoinRecordsByHint returns the coins created with hint as their first
// memo, which is how wallets find CATs and NFTs sent to them: the hint is
// the receiver's inner puzzle hash.
func (c *Client) CoinRecordsByHint(ctx context.Context, hint chia.Bytes32, q CoinQuery) ([]CoinRecord, error) {
	return c.coinRecords(ctx, "get_coin_records_by_hint", q.fields(map[string]any{"hint": hint}))
}

// CoinRecordsByParentIDs returns the coins created by the spends of these
// coins.
func (c *Client) CoinRecordsByParentIDs(ctx context.Context, ids []chia.Bytes32, q CoinQuery) ([]CoinRecord, error) {
	return c.coinRecords(ctx, "get_coin_records_by_parent_ids", q.fields(map[string]any{"parent_ids": nonNilBytes32(ids)}))
}

// CoinRecordsByNames returns the records of the coins with these IDs.
func (c *Client) CoinRecordsByNames(ctx context.Context, ids []chia.Bytes32, q CoinQuery) ([]CoinRecord, error) {
	return c.coinRecords(ctx, "get_coin_records_by_names", q.fields(map[string]any{"names": nonNilBytes32(ids)}))
}

// PuzzleAndSolution returns the spend of a coin spent at height (its
// record's SpentBlockIndex).
func (c *Client) PuzzleAndSolution(ctx context.Context, coinID chia.Bytes32, height uint32) (chia.CoinSpend, error) {
	var r struct {
		Spend chia.CoinSpend `json:"coin_solution"`
	}
	err := c.Call(ctx, "get_puzzle_and_solution", map[string]any{"coin_id": coinID, "height": height}, &r)
	return r.Spend, err
}

// ParentSpend returns the spend that created coin, which drivers need to
// prove a CAT's or singleton's lineage.
func (c *Client) ParentSpend(ctx context.Context, coin chia.Coin) (chia.CoinSpend, error) {
	parent, err := c.CoinRecord(ctx, coin.ParentCoinInfo)
	if err != nil {
		return chia.CoinSpend{}, err
	}
	if !parent.Spent || parent.SpentBlockIndex == 0 {
		return chia.CoinSpend{}, fmt.Errorf("rpc: parent %s of coin %s is not spent", coin.ParentCoinInfo, coin.ID())
	}
	return c.PuzzleAndSolution(ctx, coin.ParentCoinInfo, parent.SpentBlockIndex)
}

// Mempool inclusion statuses PushTx returns.
const (
	StatusSuccess = "SUCCESS"
	StatusPending = "PENDING"
)

// PushTx submits a spend bundle to the mempool and returns its status:
// StatusSuccess when it is in the mempool, StatusPending when the node
// keeps it to retry. A rejected bundle gives an *Error whose Data["error"]
// is the reason, such as INVALID_SPEND_BUNDLE or DOUBLE_SPEND.
func (c *Client) PushTx(ctx context.Context, sb chia.SpendBundle) (string, error) {
	var r struct {
		Status string `json:"status"`
	}
	err := c.Call(ctx, "push_tx", map[string]any{"spend_bundle": sb}, &r)
	return r.Status, err
}

// FeeEstimate is the node's estimate of the fee for a transaction.
type FeeEstimate struct {
	// Estimates are fees in mojos, one for each target time.
	Estimates   []uint64 `json:"estimates"`
	TargetTimes []uint64 `json:"target_times"`
	// CurrentFeeRate is in mojos per unit of cost.
	CurrentFeeRate    float64 `json:"current_fee_rate"`
	MempoolSize       uint64  `json:"mempool_size"`
	MempoolMaxSize    uint64  `json:"mempool_max_size"`
	FullNodeSynced    bool    `json:"full_node_synced"`
	PeakHeight        uint32  `json:"peak_height"`
	LastBlockCost     uint64  `json:"last_block_cost"`
	FeesLastBlock     uint64  `json:"fees_last_block"`
	LastTxBlockHeight uint32  `json:"last_tx_block_height"`
	NodeTimeUTC       uint64  `json:"node_time_utc"`
	LastPeakTimestamp uint64  `json:"last_peak_timestamp"`
}

// FeeEstimate estimates the fee for a transaction of the given CLVM cost
// to be included within each of targetTimes seconds.
func (c *Client) FeeEstimate(ctx context.Context, cost uint64, targetTimes []uint64) (FeeEstimate, error) {
	var r FeeEstimate
	err := c.Call(ctx, "get_fee_estimate", map[string]any{"cost": cost, "target_times": targetTimes}, &r)
	return r, err
}
