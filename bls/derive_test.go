package bls

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// ../keys/testdata/vectors.json, from tools/gen_vectors.py, holds chia_rs's
// key_gen, derive_child_sk, derive_child_sk_unhardened,
// derive_child_pk_unhardened and get_fingerprint for seeds of several
// lengths.
func TestDerive(t *testing.T) {
	var v struct {
		Indices     []uint32 `json:"indices"`
		Derivations []struct {
			Seed         string   `json:"seed"`
			SK           string   `json:"sk"`
			Fingerprint  uint32   `json:"fingerprint"`
			Hardened     []string `json:"hardened"`
			Unhardened   []string `json:"unhardened"`
			UnhardenedPK []string `json:"unhardened_pk"`
		} `json:"derivations"`
	}
	b, err := os.ReadFile("../keys/testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Derivations) == 0 {
		t.Fatal("no vectors")
	}
	hexOf := func(b []byte) string { return hex.EncodeToString(b) }
	for _, d := range v.Derivations {
		seed, _ := hex.DecodeString(d.Seed)
		sk, err := KeyGen(seed)
		if err != nil {
			t.Fatal(err)
		}
		if got := sk.Bytes(); hexOf(got[:]) != d.SK {
			t.Fatalf("KeyGen(%d bytes) = %x, want %s", len(seed), got, d.SK)
		}
		pk := sk.PublicKey()
		if pk.Fingerprint() != d.Fingerprint {
			t.Errorf("fingerprint %d, want %d", pk.Fingerprint(), d.Fingerprint)
		}
		for i, idx := range v.Indices {
			h, u, upk := sk.DeriveHardened(idx).Bytes(), sk.DeriveUnhardened(idx), pk.DeriveUnhardened(idx).Bytes()
			ub := u.Bytes()
			if hexOf(h[:]) != d.Hardened[i] {
				t.Errorf("hardened child %d differs", idx)
			}
			if hexOf(ub[:]) != d.Unhardened[i] {
				t.Errorf("unhardened child %d differs", idx)
			}
			if hexOf(upk[:]) != d.UnhardenedPK[i] || !u.PublicKey().Equal(pk.DeriveUnhardened(idx)) {
				t.Errorf("unhardened public child %d differs", idx)
			}
		}
	}
	if _, err := KeyGen(make([]byte, 31)); err == nil {
		t.Error("KeyGen took a 31-byte seed")
	}
}
