package keys

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/puzzles/standard"
)

func h(k bls.SecretKey) string {
	b := k.Bytes()
	return hex.EncodeToString(b[:])
}

// testdata/vectors.json, from tools/gen_vectors.py, holds chia-blockchain's
// bytes_to_mnemonic, mnemonic_to_seed and master keys for each mnemonic
// length, and for one 24-word mnemonic the keys of derive_keys, with
// the standard puzzle hash and address of each unhardened wallet key.
func TestVectors(t *testing.T) {
	var v struct {
		Mnemonics []struct {
			Entropy     string `json:"entropy"`
			Mnemonic    string `json:"mnemonic"`
			Seed        string `json:"seed"`
			Master      string `json:"master"`
			Fingerprint uint32 `json:"fingerprint"`
		} `json:"mnemonics"`
		Short  string  `json:"short"`
		Bad    *string `json:"bad_checksum"`
		Wallet []struct {
			Index        uint32 `json:"index"`
			Hardened     string `json:"hardened"`
			Unhardened   string `json:"unhardened"`
			UnhardenedPK string `json:"unhardened_pk"`
			PuzzleHash   string `json:"puzzle_hash"`
			Address      string `json:"address"`
		} `json:"wallet"`
		Farmer         string `json:"farmer"`
		Pool           string `json:"pool"`
		Local          string `json:"local"`
		SingletonOwner string `json:"singleton_owner_3"`
		PoolAuth       string `json:"pool_auth_3_2"`
	}
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Mnemonics) != 5 || len(v.Wallet) == 0 || v.Bad == nil {
		t.Fatal("incomplete vectors")
	}
	var master bls.SecretKey
	for _, m := range v.Mnemonics {
		entropy, _ := hex.DecodeString(m.Entropy)
		got, err := NewMnemonic(entropy)
		if err != nil || got != m.Mnemonic {
			t.Fatalf("NewMnemonic = %q, %v; want %q", got, err, m.Mnemonic)
		}
		back, err := Entropy(m.Mnemonic)
		if err != nil || !bytes.Equal(back, entropy) {
			t.Fatalf("Entropy(%q) = %x, %v", m.Mnemonic, back, err)
		}
		seed, err := Seed(m.Mnemonic)
		if err != nil || hex.EncodeToString(seed) != m.Seed {
			t.Fatalf("Seed differs: %v", err)
		}
		master, err = MasterFromMnemonic(m.Mnemonic)
		if err != nil || h(master) != m.Master || master.PublicKey().Fingerprint() != m.Fingerprint {
			t.Fatalf("master key differs: %v", err)
		}
	}
	// the last mnemonic, with words shortened to four letters and spaced
	// unevenly, is the same key
	if short, err := MasterFromMnemonic("  " + strings.ReplaceAll(v.Short, " ", "\n  ")); err != nil || !short.Equal(master) {
		t.Errorf("shortened mnemonic: %v", err)
	}
	if _, err := Entropy(*v.Bad); err == nil {
		t.Error("accepted words out of order")
	}
	for _, bad := range []string{"abandon abandon", strings.Repeat("abandon ", 11) + "zzzz", ""} {
		if _, err := Seed(bad); err == nil {
			t.Errorf("Seed(%q) succeeded", bad)
		}
	}

	for _, w := range v.Wallet {
		u := WalletUnhardened(master, w.Index)
		pk := WalletPublicKey(master.PublicKey(), w.Index)
		pkb := pk.Bytes()
		if h(Wallet(master, w.Index)) != w.Hardened || h(u) != w.Unhardened || hex.EncodeToString(pkb[:]) != w.UnhardenedPK {
			t.Fatalf("wallet key %d differs", w.Index)
		}
		if !WalletIntermediate(master).DeriveHardened(w.Index).Equal(Wallet(master, w.Index)) ||
			!WalletIntermediateUnhardened(master).DeriveUnhardened(w.Index).Equal(u) ||
			!WalletIntermediatePublicKey(master.PublicKey()).DeriveUnhardened(w.Index).Equal(pk) {
			t.Errorf("wallet key %d differs from its intermediate's child", w.Index)
		}
		ph := standard.New(pk).PuzzleHash()
		addr := address.Encode(ph, "xch")
		if hex.EncodeToString(ph[:]) != w.PuzzleHash || addr != w.Address {
			t.Errorf("wallet %d: %s, %s", w.Index, ph, addr)
		}
	}
	for name, pair := range map[string][2]string{
		"farmer": {h(Farmer(master)), v.Farmer}, "pool": {h(Pool(master)), v.Pool}, "local": {h(Local(master)), v.Local},
		"singleton owner": {h(SingletonOwner(master, 3)), v.SingletonOwner},
		"pool auth":       {h(PoolingAuthentication(master, 3, 2)), v.PoolAuth},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s key differs", name)
		}
	}
}

func TestGenerate(t *testing.T) {
	m, err := GenerateMnemonic()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Fields(m)); n != 24 {
		t.Fatalf("%d words", n)
	}
	if _, err := Entropy(m); err != nil {
		t.Fatal(err)
	}
	if _, err := NewMnemonic(make([]byte, 15)); err == nil {
		t.Error("made a mnemonic of 15 bytes")
	}
	// 4-letter prefixes are accepted, but misspelled longer words sharing a prefix must be rejected.
	ws := strings.Fields(m)
	short := make([]string, len(ws))
	for i, w := range ws {
		short[i] = prefix(w)
	}
	if _, err := Entropy(strings.Join(short, " ")); err != nil {
		t.Errorf("4-letter prefix mnemonic rejected: %v", err)
	}
	ws[0] = prefix(ws[0]) + "zzzz"
	if _, err := Entropy(strings.Join(ws, " ")); err == nil {
		t.Error("misspelled word sharing 4-letter prefix accepted")
	}
}
