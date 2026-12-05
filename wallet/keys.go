// Package wallet holds what a wallet or an indexer needs on top of the
// drivers: a wallet's derived keys, which sign for it and recognize its
// puzzle hashes (Keys); finding how many of its addresses are in use
// (Discover); telling what a coin is and who owns it (Classify,
// Identify); and explaining what a spend bundle does to the wallet
// before it signs one that someone else built (Explain).
package wallet

import (
	"context"
	"sync"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

// Key is one of a wallet's keys: the wallet key at an index of chia's
// derivation, and the standard puzzle it owns.
type Key struct {
	Index    uint32
	Hardened bool
	// PublicKey is the wallet key's public key; the standard puzzle
	// commits to its synthetic key.
	PublicKey  bls.PublicKey
	PuzzleHash chia.Bytes32
}

// Layer is the standard puzzle layer of the key.
func (k Key) Layer() standard.Layer { return standard.New(k.PublicKey) }

// Keys is a wallet's keys at its first indices, derived from the master
// key as chia's wallet derives them: unhardened keys, the usual
// addresses, and, when the private key is known, hardened ones too. It
// looks up keys by puzzle hash, and signs for the keys and their
// synthetic keys. It is safe for concurrent use.
type Keys struct {
	mu sync.RWMutex
	// the intermediate keys of the wallet path: hardened is nil, and
	// unhardened's secret unknown, for a watch-only wallet
	hardened   *bls.SecretKey
	unhardened *bls.SecretKey
	public     bls.PublicKey

	count      uint32
	unhardKeys []Key // by index
	hardKeys   []Key // by index, if the private key is known
	byPH       map[chia.Bytes32]Key
	// secret keys by public key: the wallet keys and their synthetic keys
	secrets map[[48]byte]bls.SecretKey
	// public keys (wallet and synthetic) of a watch-only wallet
	publics map[[48]byte]bool
}

// FromMaster is the wallet of a master private key, as
// keys.MasterFromMnemonic makes, with no keys derived yet (see Derive).
func FromMaster(master bls.SecretKey) *Keys {
	h, u := keys.WalletIntermediate(master), keys.WalletIntermediateUnhardened(master)
	return &Keys{hardened: &h, unhardened: &u, public: u.PublicKey(),
		byPH: map[chia.Bytes32]Key{}, secrets: map[[48]byte]bls.SecretKey{}, publics: map[[48]byte]bool{}}
}

// WatchOnly is the wallet of a master public key: it knows only the
// unhardened keys' public keys, so it recognizes the wallet's usual
// puzzle hashes but cannot sign.
func WatchOnly(master bls.PublicKey) *Keys {
	return &Keys{public: keys.WalletIntermediatePublicKey(master),
		byPH: map[chia.Bytes32]Key{}, secrets: map[[48]byte]bls.SecretKey{}, publics: map[[48]byte]bool{}}
}

// Derive derives the keys at indices below n, if not yet derived.
func (k *Keys) Derive(n uint32) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for ; k.count < n; k.count++ {
		i := k.count
		if k.unhardened != nil {
			k.add(i, false, k.unhardened.DeriveUnhardened(i))
			k.add(i, true, k.hardened.DeriveHardened(i))
		} else {
			pk := k.public.DeriveUnhardened(i)
			key := Key{Index: i, PublicKey: pk, PuzzleHash: standard.New(pk).PuzzleHash()}
			k.byPH[key.PuzzleHash] = key
			k.unhardKeys = append(k.unhardKeys, key)
			k.publics[pk.Bytes()] = true
			k.publics[standard.SyntheticPublicKey(pk).Bytes()] = true
		}
	}
}

func (k *Keys) add(i uint32, hardened bool, sk bls.SecretKey) {
	pk := sk.PublicKey()
	key := Key{Index: i, Hardened: hardened, PublicKey: pk, PuzzleHash: standard.New(pk).PuzzleHash()}
	k.byPH[key.PuzzleHash] = key
	if hardened {
		k.hardKeys = append(k.hardKeys, key)
	} else {
		k.unhardKeys = append(k.unhardKeys, key)
	}
	synth := standard.SyntheticSecretKey(sk)
	for _, s := range []bls.SecretKey{sk, synth} {
		b := s.PublicKey().Bytes()
		k.secrets[b] = s
		k.publics[b] = true
	}
}

// Count is the number of indices derived.
func (k *Keys) Count() uint32 {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.count
}

// CanSign reports whether the wallet knows its private keys.
func (k *Keys) CanSign() bool { return k.unhardened != nil }

// Key is the unhardened key at index, deriving keys up to it if needed.
func (k *Keys) Key(index uint32) Key {
	k.Derive(index + 1)
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.unhardKeys[index]
}

// Hardened is the hardened key at index, deriving keys up to it if
// needed; it reports false for a watch-only wallet.
func (k *Keys) Hardened(index uint32) (Key, bool) {
	if !k.CanSign() {
		return Key{}, false
	}
	k.Derive(index + 1)
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.hardKeys[index], true
}

// Lookup is the derived key whose standard puzzle hashes to ph.
func (k *Keys) Lookup(ph chia.Bytes32) (Key, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	key, ok := k.byPH[ph]
	return key, ok
}

// Owns reports whether ph is the puzzle hash of a derived key.
func (k *Keys) Owns(ph chia.Bytes32) bool {
	_, ok := k.Lookup(ph)
	return ok
}

// HasKey reports whether pk is a derived wallet key or the synthetic key
// of one, that is, whether a signature by pk is the wallet's.
func (k *Keys) HasKey(pk bls.PublicKey) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.publics[pk.Bytes()]
}

// Sign signs each requirement with the derived key, or synthetic key, for
// its public key, as a sign.Signer: chia's standard puzzle, and so XCH,
// CATs, NFTs and DIDs the wallet owns, ask for the synthetic key's
// signature. A key the wallet has not derived, or a watch-only wallet,
// gives a *sign.MissingKeyError.
func (k *Keys) Sign(_ context.Context, reqs []sign.Required) ([]bls.Signature, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	sigs := make([]bls.Signature, len(reqs))
	for i, r := range reqs {
		sk, ok := k.secrets[r.PublicKey.Bytes()]
		if !ok {
			return nil, &sign.MissingKeyError{PublicKey: r.PublicKey}
		}
		sigs[i] = bls.Sign(sk, r.Message)
	}
	return sigs, nil
}

var _ sign.Signer = (*Keys)(nil)
