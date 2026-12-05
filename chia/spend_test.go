package chia

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSpendBundleVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/spend_bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Bytes     string          `json:"bytes"`
		ID        Bytes32         `json:"id"`
		JSON      json.RawMessage `json:"json"`
		Additions []struct {
			Parent     Bytes32 `json:"parent"`
			PuzzleHash Bytes32 `json:"puzzle_hash"`
			Amount     uint64  `json:"amount"`
		} `json:"additions"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var sb SpendBundle
	if err := json.Unmarshal(v.JSON, &sb); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(sb.Bytes()); got != v.Bytes {
		t.Errorf("Bytes = %s\nwant    %s", got, v.Bytes)
	}
	if sb.ID() != v.ID {
		t.Errorf("ID = %s, want %s", sb.ID(), v.ID)
	}
	b, _ := hex.DecodeString(v.Bytes)
	sb2, err := SpendBundleFromBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	if sb2.ID() != v.ID || len(sb2.CoinSpends) != len(sb.CoinSpends) || !sb2.AggregatedSignature.Equal(sb.AggregatedSignature) {
		t.Error("SpendBundleFromBytes does not round trip")
	}
	if _, err := SpendBundleFromBytes(b[:len(b)-1]); err == nil {
		t.Error("truncated bundle accepted")
	}
	out, err := json.Marshal(sb)
	if err != nil {
		t.Fatal(err)
	}
	var a, c any
	json.Unmarshal(out, &a)
	json.Unmarshal(v.JSON, &c)
	if ja, _ := json.Marshal(a); string(ja) != func() string { jc, _ := json.Marshal(c); return string(jc) }() {
		t.Errorf("JSON = %s\nwant   %s", out, v.JSON)
	}
	adds, err := sb.Additions()
	if err != nil {
		t.Fatal(err)
	}
	if len(adds) != len(v.Additions) {
		t.Fatalf("%d additions, want %d", len(adds), len(v.Additions))
	}
	for i, want := range v.Additions {
		if adds[i] != (Coin{want.Parent, want.PuzzleHash, want.Amount}) {
			t.Errorf("addition %d = %+v", i, adds[i])
		}
	}
	if out, _ := json.Marshal(SpendBundle{}); string(out) != `{"coin_spends":[],"aggregated_signature":"0xc0`+strings.Repeat("0", 190)+`"}` {
		t.Errorf("empty bundle JSON = %s", out)
	}
	both := Aggregate(SpendBundle{CoinSpends: sb.CoinSpends[:1]}, SpendBundle{CoinSpends: sb.CoinSpends[1:], AggregatedSignature: sb.AggregatedSignature})
	if both.ID() != sb.ID() {
		t.Error("Aggregate of the two halves differs from the bundle")
	}
}
