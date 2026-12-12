package bls

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/consensys/gnark-crypto/ecc/bls12-381/fr"
)

// testdata/vectors.json comes from chia_rs, through tools/gen_vectors.py.
type vectors struct {
	Keys []struct {
		SK, PK, Msg, Sig string
	}
	Aggregate   string
	PKSum01     string `json:"pk_sum_0_1"`
	InfinitySig string `json:"infinity_sig"`
}

func load(t *testing.T) vectors {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSignVectors(t *testing.T) {
	v := load(t)
	var sigs []Signature
	var pks []PublicKey
	var msgs [][]byte
	for i, k := range v.Keys {
		sk, err := SecretKeyFromBytes(unhex(t, k.SK))
		if err != nil {
			t.Fatal(err)
		}
		pk := sk.PublicKey()
		if pk.String() != k.PK {
			t.Errorf("key %d: public key %s, want %s", i, pk, k.PK)
		}
		pk2, err := PublicKeyFromHex(k.PK)
		if err != nil || !pk2.Equal(pk) {
			t.Errorf("key %d: PublicKeyFromHex: %v", i, err)
		}
		msg := unhex(t, k.Msg)
		sig := Sign(sk, msg)
		if sig.String() != k.Sig {
			t.Errorf("key %d: signature %s, want %s", i, sig, k.Sig)
		}
		if !Verify(pk, msg, sig) {
			t.Errorf("key %d: signature does not verify", i)
		}
		if Verify(pk, append(msg, 0), sig) {
			t.Errorf("key %d: signature verifies another message", i)
		}
		sigs = append(sigs, sig)
		pks = append(pks, pk)
		msgs = append(msgs, msg)
	}
	agg := Aggregate(sigs...)
	if agg.String() != v.Aggregate {
		t.Errorf("aggregate %s, want %s", agg, v.Aggregate)
	}
	if !AggregateVerify(pks, msgs, agg) {
		t.Error("aggregate does not verify")
	}
	if AggregateVerify(pks[1:], msgs[1:], agg) {
		t.Error("aggregate verifies without one of its signatures")
	}
	if pks[0].Add(pks[1]).String() != v.PKSum01 {
		t.Errorf("public key sum %s, want %s", pks[0].Add(pks[1]), v.PKSum01)
	}
	sk0, _ := SecretKeyFromBytes(unhex(t, v.Keys[0].SK))
	sk1, _ := SecretKeyFromBytes(unhex(t, v.Keys[1].SK))
	if !sk0.Add(sk1).PublicKey().Equal(pks[0].Add(pks[1])) {
		t.Error("secret key sum does not match the public key sum")
	}
}

func TestInfinity(t *testing.T) {
	v := load(t)
	var zero Signature
	if zero.String() != v.InfinitySig {
		t.Errorf("zero Signature = %s, want %s", zero, v.InfinitySig)
	}
	if !AggregateVerify(nil, nil, zero) || !Aggregate().Equal(zero) {
		t.Error("the empty aggregate is not the infinity signature")
	}
	if _, err := SignatureFromHex(v.InfinitySig); err != nil {
		t.Error(err)
	}
	var infPK PublicKey
	if Verify(infPK, []byte("msg"), zero) {
		t.Error("Verify accepted infinity public key")
	}
	sk, err := SecretKeyFromBytes(unhex(t, v.Keys[0].SK))
	if err != nil {
		t.Fatal(err)
	}
	sig := Sign(sk, []byte("a"))
	if AggregateVerify([]PublicKey{sk.PublicKey(), infPK}, [][]byte{[]byte("a"), []byte("b")}, sig) {
		t.Error("AggregateVerify accepted infinity public key in aggregate")
	}
}

func TestBadInput(t *testing.T) {
	if _, err := SecretKeyFromBytes(fr.Modulus().FillBytes(make([]byte, 32))); err == nil {
		t.Error("secret key equal to the group order accepted")
	}
	if _, err := SecretKeyFromBytes(make([]byte, 31)); err == nil {
		t.Error("short secret key accepted")
	}
	if _, err := PublicKeyFromBytes(make([]byte, 48)); err == nil {
		t.Error("all-zero public key accepted")
	}
	bad := unhex(t, load(t).Keys[1].PK)
	bad[47] ^= 1
	if _, err := PublicKeyFromBytes(bad); err == nil {
		t.Error("public key off the curve accepted")
	}
	sk := SecretKeyFromInt(new(big.Int).Add(fr.Modulus(), big.NewInt(5)))
	if !sk.Equal(SecretKeyFromInt(big.NewInt(5))) {
		t.Error("SecretKeyFromInt does not reduce")
	}
	neg := SecretKeyFromInt(big.NewInt(-1))
	if !neg.Add(SecretKeyFromInt(big.NewInt(1))).Equal(SecretKey{}) {
		t.Error("SecretKeyFromInt(-1) + 1 != 0")
	}
	if !SecretKeyFromInt(nil).Equal(SecretKey{}) {
		t.Error("SecretKeyFromInt(nil) != 0")
	}
	if s := fmt.Sprintf("%v %#v", sk, sk); strings.Contains(s, "5") || !strings.Contains(s, "REDACTED") {
		t.Errorf("SecretKey formatting leaked or did not redact: %q", s)
	}
	if _, err := PublicKeyFromHex("0x0X" + load(t).Keys[0].PK); err == nil {
		t.Error("double 0x0X prefix accepted")
	}
}

func TestJSON(t *testing.T) {
	v := load(t)
	var j struct {
		PK  PublicKey
		Sig Signature
	}
	in := `{"PK":"0x` + v.Keys[2].PK + `","Sig":"0x` + v.Keys[2].Sig + `"}`
	if err := json.Unmarshal([]byte(in), &j); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(j)
	if string(out) != in {
		t.Errorf("JSON round trip: %s", out)
	}
}
