package sim

import (
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/rpc"
)

// readTestdata decodes a gzipped JSON file from testdata.
func readTestdata(t *testing.T, name string, v any) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(z)
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		t.Fatal(err)
	}
}

// testdata/timelocks.json.gz holds bundles of time lock and birth
// conditions, records for their coins and a peak, with chia_rs's
// check_time_locks verdict on each.
func TestCheckTimeLocksAgainstChiaRS(t *testing.T) {
	var c struct {
		Flags uint32 `json:"flags"`
		Cases []struct {
			Bundle     string `json:"bundle"`
			PrevHeight uint32 `json:"prev_height"`
			Timestamp  uint64 `json:"timestamp"`
			Nowrap     bool   `json:"nowrap"`
			Records    []struct {
				CoinID    string `json:"coin_id"`
				Confirmed uint32 `json:"confirmed_block_index"`
				Timestamp uint64 `json:"timestamp"`
			} `json:"records"`
			Error int `json:"error"`
		} `json:"cases"`
	}
	readTestdata(t, "timelocks.json.gz", &c)
	for i, tc := range c.Cases {
		raw, _ := hex.DecodeString(tc.Bundle)
		sb, err := chia.SpendBundleFromBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		conds, err := Validate(sb, MaxTxCost, Flags(c.Flags), network.Mainnet)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		records := map[chia.Bytes32]rpc.CoinRecord{}
		for _, r := range tc.Records {
			id, _ := chia.Bytes32FromHex(r.CoinID)
			records[id] = rpc.CoinRecord{ConfirmedBlockIndex: r.Confirmed, Timestamp: r.Timestamp}
		}
		err = CheckTimeLocks(records, conds, tc.PrevHeight, tc.Timestamp, tc.Nowrap)
		if got := ErrorCode(err); got != Code(tc.Error) {
			t.Errorf("case %d: got %v, chia_rs %v", i, got, Code(tc.Error))
		}
	}
}
