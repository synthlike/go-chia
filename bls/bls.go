// Package bls implements the BLS12-381 signatures Chia uses: the
// augmented scheme (AugSchemeMPL), in which the signer's public key is
// prepended to each message, with G1 public keys and G2 signatures.
package bls

import (
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	bls12381 "github.com/consensys/gnark-crypto/ecc/bls12-381"
	"github.com/consensys/gnark-crypto/ecc/bls12-381/fr"
)

// augDST is the hash-to-curve domain separation tag of AugSchemeMPL.
var augDST = []byte("BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_AUG_")

// SecretKey is a private key: a scalar modulo the group order.
type SecretKey struct{ s big.Int }

// SecretKeyFromBytes reads a 32-byte big-endian private key, which must be
// less than the group order.
func SecretKeyFromBytes(b []byte) (SecretKey, error) {
	var sk SecretKey
	if len(b) != 32 {
		return sk, fmt.Errorf("bls: secret key is %d bytes, want 32", len(b))
	}
	sk.s.SetBytes(b)
	if sk.s.Cmp(fr.Modulus()) >= 0 {
		return SecretKey{}, errors.New("bls: secret key is not less than the group order")
	}
	return sk, nil
}

// SecretKeyFromInt is n modulo the group order, as a private key.
// A nil n returns the zero key.
func SecretKeyFromInt(n *big.Int) SecretKey {
	var sk SecretKey
	if n != nil {
		sk.s.Mod(n, fr.Modulus())
	}
	return sk
}

// String redacts the secret key so formatting it does not leak key material.
func (sk SecretKey) String() string { return "bls.SecretKey{REDACTED}" }

// GoString redacts the secret key so %#v formatting does not leak key material.
func (sk SecretKey) GoString() string { return "bls.SecretKey{REDACTED}" }

// Bytes is the key in 32 bytes, big-endian.
func (sk SecretKey) Bytes() [32]byte {
	var r [32]byte
	sk.s.FillBytes(r[:])
	return r
}

// Equal reports whether sk and o are the same key, in constant time.
func (sk SecretKey) Equal(o SecretKey) bool {
	a, b := sk.Bytes(), o.Bytes()
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// PublicKey is the key's public key, the generator times the key.
func (sk SecretKey) PublicKey() PublicKey {
	var pk PublicKey
	pk.p.ScalarMultiplicationBase(&sk.s)
	return pk
}

// Add is the private key of the sum of the two public keys.
func (sk SecretKey) Add(o SecretKey) SecretKey {
	var r big.Int
	return SecretKeyFromInt(r.Add(&sk.s, &o.s))
}

// PublicKey is a G1 point. The zero value is the point at infinity.
type PublicKey struct{ p bls12381.G1Affine }

// PublicKeyFromBytes reads a 48-byte compressed G1 point, checking that it
// is on the curve and in the subgroup.
func PublicKeyFromBytes(b []byte) (PublicKey, error) {
	var pk PublicKey
	if len(b) != bls12381.SizeOfG1AffineCompressed {
		return pk, fmt.Errorf("bls: public key is %d bytes, want 48", len(b))
	}
	if _, err := pk.p.SetBytes(b); err != nil {
		return PublicKey{}, fmt.Errorf("bls: bad public key: %w", err)
	}
	return pk, nil
}

// PublicKeyFromHex is PublicKeyFromBytes of hex, with or without 0x.
func PublicKeyFromHex(s string) (PublicKey, error) {
	b, err := decodeHex(s)
	if err != nil {
		return PublicKey{}, err
	}
	return PublicKeyFromBytes(b)
}

// Bytes is the compressed point.
func (pk PublicKey) Bytes() [48]byte { return pk.p.Bytes() }

func (pk PublicKey) String() string {
	b := pk.Bytes()
	return hex.EncodeToString(b[:])
}

// Equal reports whether pk and o are the same point.
func (pk PublicKey) Equal(o PublicKey) bool { return pk.p.Equal(&o.p) }

// Add is the sum of two public keys.
func (pk PublicKey) Add(o PublicKey) PublicKey {
	var r PublicKey
	r.p.Add(&pk.p, &o.p)
	return r
}

func (pk PublicKey) MarshalText() ([]byte, error) { return []byte("0x" + pk.String()), nil }

func (pk *PublicKey) UnmarshalText(text []byte) error {
	v, err := PublicKeyFromHex(string(text))
	if err != nil {
		return err
	}
	*pk = v
	return nil
}

// Signature is a G2 point. The zero value is the point at infinity, the
// signature of nothing, which is what a spend bundle that needs no
// signatures carries.
type Signature struct{ p bls12381.G2Affine }

// SignatureFromBytes reads a 96-byte compressed G2 point, checking that it
// is on the curve and in the subgroup.
func SignatureFromBytes(b []byte) (Signature, error) {
	var s Signature
	if len(b) != bls12381.SizeOfG2AffineCompressed {
		return s, fmt.Errorf("bls: signature is %d bytes, want 96", len(b))
	}
	if _, err := s.p.SetBytes(b); err != nil {
		return Signature{}, fmt.Errorf("bls: bad signature: %w", err)
	}
	return s, nil
}

// SignatureFromHex is SignatureFromBytes of hex, with or without 0x.
func SignatureFromHex(s string) (Signature, error) {
	b, err := decodeHex(s)
	if err != nil {
		return Signature{}, err
	}
	return SignatureFromBytes(b)
}

// Bytes is the compressed point.
func (s Signature) Bytes() [96]byte { return s.p.Bytes() }

func (s Signature) String() string {
	b := s.Bytes()
	return hex.EncodeToString(b[:])
}

// Equal reports whether s and o are the same point.
func (s Signature) Equal(o Signature) bool { return s.p.Equal(&o.p) }

func (s Signature) MarshalText() ([]byte, error) { return []byte("0x" + s.String()), nil }

func (s *Signature) UnmarshalText(text []byte) error {
	v, err := SignatureFromHex(string(text))
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// Aggregate is the sum of signatures, which verifies against all their
// public keys and messages together.
func Aggregate(sigs ...Signature) Signature {
	var r Signature
	for i := range sigs {
		r.p.Add(&r.p, &sigs[i].p)
	}
	return r
}

func hashToG2(pk PublicKey, msg []byte) bls12381.G2Affine {
	b := pk.Bytes()
	h, err := bls12381.HashToG2(append(b[:], msg...), augDST)
	if err != nil {
		// HashToG2 fails only for a DST longer than 255 bytes
		panic(err)
	}
	return h
}

// Sign signs msg with sk, as AugSchemeMPL.sign does: the signature is of
// the public key followed by msg.
func Sign(sk SecretKey, msg []byte) Signature {
	h := hashToG2(sk.PublicKey(), msg)
	var s Signature
	s.p.ScalarMultiplication(&h, &sk.s)
	return s
}

// Verify reports whether sig is pk's signature of msg.
func Verify(pk PublicKey, msg []byte, sig Signature) bool {
	return AggregateVerify([]PublicKey{pk}, [][]byte{msg}, sig)
}

// AggregateVerify reports whether sig is the aggregate of the signatures
// of msgs[i] by pks[i].
func AggregateVerify(pks []PublicKey, msgs [][]byte, sig Signature) bool {
	if len(pks) != len(msgs) {
		return false
	}
	if len(pks) == 0 {
		return sig.p.IsInfinity()
	}
	_, _, g1, _ := bls12381.Generators()
	var negG1 bls12381.G1Affine
	negG1.Neg(&g1)
	P := make([]bls12381.G1Affine, 1, len(pks)+1)
	Q := make([]bls12381.G2Affine, 1, len(pks)+1)
	P[0] = negG1
	Q[0] = sig.p
	for i, pk := range pks {
		if pk.p.IsInfinity() {
			return false
		}
		P = append(P, pk.p)
		Q = append(Q, hashToG2(pk, msgs[i]))
	}
	ok, err := bls12381.PairingCheck(P, Q)
	return err == nil && ok
}

func decodeHex(s string) ([]byte, error) {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("bls: bad hex: %w", err)
	}
	return b, nil
}
