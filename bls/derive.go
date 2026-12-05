package bls

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math/big"

	"github.com/consensys/gnark-crypto/ecc/bls12-381/fr"
)

// KeyGen derives a private key from a seed of at least 32 bytes, as
// chia's AugSchemeMPL.key_gen does: the KeyGen of the third draft of the
// IETF BLS signature standard, with the salt "BLS-SIG-KEYGEN-SALT-" and
// no key info. This is how a master key comes from a mnemonic's seed.
func KeyGen(seed []byte) (SecretKey, error) {
	if len(seed) < 32 {
		return SecretKey{}, errors.New("bls: the seed is shorter than 32 bytes")
	}
	ikm := append(append([]byte{}, seed...), 0) // IKM || I2OSP(0, 1)
	prk := hmacSHA256([]byte("BLS-SIG-KEYGEN-SALT-"), ikm)
	// L = 48: info is empty, then I2OSP(L, 2)
	okm, err := hkdf.Expand(sha256.New, prk, string([]byte{0, 48}), 48)
	if err != nil {
		return SecretKey{}, err
	}
	return SecretKeyFromInt(new(big.Int).SetBytes(okm)), nil
}

func hmacSHA256(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)
}

// DeriveHardened is the child key at index of EIP-2333's derive_child_SK
// (with KeyGen as chia's): a child that only the parent's private key can
// derive.
func (sk SecretKey) DeriveHardened(index uint32) SecretKey {
	b := sk.Bytes()
	var salt [4]byte
	binary.BigEndian.PutUint32(salt[:], index)
	not := b
	for i := range not {
		not[i] ^= 0xff
	}
	h := sha256.New()
	for _, ikm := range [][32]byte{b, not} {
		// the lamport private key: 255 chunks of 32 bytes, each hashed
		prk, err := hkdf.Extract(sha256.New, ikm[:], salt[:])
		if err != nil {
			panic(err)
		}
		lamport, err := hkdf.Expand(sha256.New, prk, "", 255*32)
		if err != nil {
			panic(err)
		}
		for i := 0; i < len(lamport); i += 32 {
			chunk := sha256.Sum256(lamport[i : i+32])
			h.Write(chunk[:])
		}
	}
	child, err := KeyGen(h.Sum(nil))
	if err != nil {
		panic(err) // a 32-byte hash is always long enough
	}
	return child
}

// unhardenedOffset is sha256(pk || index), as a big-endian integer modulo
// the group order: the offset an unhardened child adds to its parent.
func unhardenedOffset(pk PublicKey, index uint32) *big.Int {
	b := pk.Bytes()
	var idx [4]byte
	binary.BigEndian.PutUint32(idx[:], index)
	d := sha256.Sum256(append(b[:], idx[:]...))
	return new(big.Int).Mod(new(big.Int).SetBytes(d[:]), fr.Modulus())
}

// DeriveUnhardened is chia's unhardened child key at index: the parent
// key plus sha256(parent public key || index). Its public key is the
// parent public key's DeriveUnhardened, so a watch-only wallet can find
// the children's public keys without the private key.
func (sk SecretKey) DeriveUnhardened(index uint32) SecretKey {
	return SecretKeyFromInt(new(big.Int).Add(&sk.s, unhardenedOffset(sk.PublicKey(), index)))
}

// DeriveUnhardened is the public key of the parent private key's
// unhardened child at index.
func (pk PublicKey) DeriveUnhardened(index uint32) PublicKey {
	return pk.Add(SecretKeyFromInt(unhardenedOffset(pk, index)).PublicKey())
}

// Fingerprint is the key's fingerprint, by which chia names keys: the
// first four bytes of the public key's sha256, as a big-endian integer.
func (pk PublicKey) Fingerprint() uint32 {
	b := pk.Bytes()
	d := sha256.Sum256(b[:])
	return binary.BigEndian.Uint32(d[:4])
}
