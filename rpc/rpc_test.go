package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/synthlike/go-chia/chia"
)

// The files in testdata are coinset.org's mainnet answers, recorded in
// December 2026. The spent coin is 0020908c...; its puzzle hash e50f19ac....
var (
	fixtureCoin = chia.MustBytes32("0020908cd8ecc8d5e7b95a35e3e6d2ea576896598902bae986313f5dc8189df6")
	fixturePH   = chia.MustBytes32("e50f19acffc067e5a7800ca480f163391ff10a070d0d195e1c93b6244939bfa3")
)

// server replays testdata/ROUTE.json and records the requests it gets.
func server(t *testing.T, requests map[string]map[string]any) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := strings.TrimPrefix(r.URL.Path, "/")
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		requests[route] = body
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Api-Key") != "k" {
			t.Errorf("%s: headers %v", route, r.Header)
		}
		file := "testdata/" + route + ".json"
		if route == "get_coin_record_by_name" && body["name"] != "0x"+fixtureCoin.String() {
			file = "testdata/not_found.json"
		}
		b, err := os.ReadFile(file)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", WithHeader("X-Api-Key", "k"))
}

func TestClient(t *testing.T) {
	reqs := map[string]map[string]any{}
	c := server(t, reqs)
	ctx := context.Background()

	st, err := c.BlockchainState(ctx)
	if err != nil || st.Peak.Height == 0 || !st.Sync.Synced || st.BlockMaxCost != 11_000_000_000 {
		t.Errorf("BlockchainState = %+v, %v", st, err)
	}

	rec, err := c.CoinRecord(ctx, fixtureCoin)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Coin.ID() != fixtureCoin || !rec.Spent || rec.SpentBlockIndex == 0 || rec.Coin.PuzzleHash != fixturePH {
		t.Errorf("CoinRecord = %+v", rec)
	}

	_, err = c.CoinRecord(ctx, chia.Bytes32{31: 1})
	var rpcErr *Error
	if !IsNotFound(err) || !errors.As(err, &rpcErr) || rpcErr.Route != "get_coin_record_by_name" {
		t.Errorf("missing coin: %v", err)
	}

	q := CoinQuery{IncludeSpent: true, StartHeight: rec.ConfirmedBlockIndex, EndHeight: rec.ConfirmedBlockIndex + 1}
	recs, err := c.CoinRecordsByPuzzleHash(ctx, fixturePH, q)
	if err != nil || len(recs) == 0 {
		t.Fatalf("CoinRecordsByPuzzleHash = %v, %v", recs, err)
	}
	want := map[string]any{"puzzle_hash": "0x" + fixturePH.String(), "include_spent_coins": true,
		"start_height": float64(q.StartHeight), "end_height": float64(q.EndHeight)}
	for k, v := range want {
		if reqs["get_coin_records_by_puzzle_hash"][k] != v {
			t.Errorf("request %s = %v, want %v", k, reqs["get_coin_records_by_puzzle_hash"][k], v)
		}
	}

	cs, err := c.PuzzleAndSolution(ctx, fixtureCoin, rec.SpentBlockIndex)
	if err != nil {
		t.Fatal(err)
	}
	if cs.Coin.ID() != fixtureCoin || cs.PuzzleReveal.TreeHash() != fixturePH {
		t.Errorf("PuzzleAndSolution = coin %s, puzzle hash %s", cs.Coin.ID(), cs.PuzzleReveal.TreeHash())
	}
	if _, _, err := cs.Conditions(); err != nil {
		t.Errorf("running the fetched spend: %v", err)
	}

	fe, err := c.FeeEstimate(ctx, 20_000_000, []uint64{60, 300})
	if err != nil || len(fe.Estimates) != 2 {
		t.Errorf("FeeEstimate = %+v, %v", fe, err)
	}
}

// TestLive runs against a real endpoint: CHIA_RPC_URL=https://api.coinset.org.
func TestLive(t *testing.T) {
	url := os.Getenv("CHIA_RPC_URL")
	if url == "" {
		t.Skip("set CHIA_RPC_URL to a mainnet full node RPC endpoint")
	}
	c := New(url)
	ctx := context.Background()
	st, err := c.BlockchainState(ctx)
	if err != nil || st.Peak.Height == 0 {
		t.Fatalf("BlockchainState = %+v, %v", st, err)
	}
	rec, err := c.CoinRecord(ctx, fixtureCoin)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := c.PuzzleAndSolution(ctx, fixtureCoin, rec.SpentBlockIndex)
	if err != nil || cs.PuzzleReveal.TreeHash() != fixturePH {
		t.Fatalf("PuzzleAndSolution: %v", err)
	}
	parent, err := c.ParentSpend(ctx, rec.Coin)
	if err != nil {
		t.Fatal(err)
	}
	if parent.Coin.ID() != rec.Coin.ParentCoinInfo {
		t.Errorf("ParentSpend returned coin %s", parent.Coin.ID())
	}
	// an empty bundle is rejected, and its name is the empty bundle's ID
	_, err = c.PushTx(ctx, chia.SpendBundle{})
	var e *Error
	if !errors.As(err, &e) || e.Code != "TRANSACTION_FAILED" || e.Data["spend_name"] != (chia.SpendBundle{}).ID().String() {
		t.Errorf("PushTx(empty) = %v %+v", err, e)
	}
}
