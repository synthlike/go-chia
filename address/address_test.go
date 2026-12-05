package address

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/synthlike/go-chia/chia"
)

// testdata/vectors.json comes from chia-blockchain's bech32m, through
// tools/gen_vectors.py.
func TestVectors(t *testing.T) {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		PuzzleHash chia.Bytes32 `json:"puzzle_hash"`
		Prefix     string       `json:"prefix"`
		Address    string       `json:"address"`
	}
	if err := json.Unmarshal(b, &vs); err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if got := Encode(v.PuzzleHash, v.Prefix); got != v.Address {
			t.Errorf("Encode = %s, want %s", got, v.Address)
		}
		prefix, ph, err := Decode(v.Address)
		if err != nil || prefix != v.Prefix || ph != v.PuzzleHash {
			t.Errorf("Decode(%s) = %s %s %v", v.Address, prefix, ph, err)
		}
		if _, _, err := Decode(strings.ToUpper(v.Address)); err != nil {
			t.Errorf("upper case: %v", err)
		}
		bad := []byte(v.Address)
		last := len(bad) - 1
		if bad[last] == 'q' {
			bad[last] = 'p'
		} else {
			bad[last] = 'q'
		}
		if _, _, err := Decode(string(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, _, err := Decode("xch1Qqqq"); err == nil {
		t.Error("mixed case accepted")
	}
}
