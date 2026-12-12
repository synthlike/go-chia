package address

import (
	"bytes"
	"encoding/hex"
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

// testdata/bytes.json holds chia-blockchain's bech32_encode of payloads
// of several lengths, up to the size of an offer.
func TestBytes(t *testing.T) {
	b, err := os.ReadFile("testdata/bytes.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		Prefix  string `json:"prefix"`
		Data    string `json:"data"`
		Encoded string `json:"encoded"`
	}
	if err := json.Unmarshal(b, &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) == 0 {
		t.Fatal("no vectors")
	}
	for _, v := range vs {
		data, _ := hex.DecodeString(v.Data)
		if got := EncodeBytes(v.Prefix, data); got != v.Encoded {
			t.Errorf("EncodeBytes(%d bytes) = %s, want %s", len(data), got, v.Encoded)
		}
		prefix, got, err := DecodeBytes(" " + v.Encoded + "\n")
		if err != nil || prefix != v.Prefix || !bytes.Equal(got, data) {
			t.Errorf("DecodeBytes(%d bytes): %s %x %v", len(data), prefix, got, err)
		}
		if len(data) == 32 {
			continue
		}
		if _, _, err := Decode(v.Encoded); err == nil {
			t.Errorf("Decode accepted %d bytes", len(data))
		}
	}
	// Uppercase prefix in EncodeBytes must produce valid lowercase bech32m.
	enc := EncodeBytes("XCH", make([]byte, 32))
	if prefix, _, err := Decode(enc); err != nil || prefix != "xch" {
		t.Errorf("EncodeBytes(\"XCH\", ...) = %q, decode: %q %v", enc, prefix, err)
	}
	// Non-ASCII characters (e.g. Kelvin sign U+212A) must be rejected.
	upper := strings.ToUpper(enc)
	if strings.Contains(upper, "K") {
		kelvin := strings.Replace(upper, "K", "\u212A", 1)
		if _, _, err := DecodeBytes(kelvin); err == nil {
			t.Errorf("DecodeBytes accepted Kelvin sign in %q", kelvin)
		}
	}
}
