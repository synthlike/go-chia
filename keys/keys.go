// Package keys derives a chia wallet's keys as chia-blockchain's keychain
// does: a 24-word (or shorter) BIP-0039 mnemonic, its seed, the master
// key, and the keys at chia's derivation paths (EIP-2334 style, starting
// 12381/8444), including the unhardened wallet keys a watch-only wallet
// can derive from the master public key.
package keys

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/synthlike/go-chia/bls"
)

//go:embed english.txt
var englishTxt string

var (
	words  = strings.Split(strings.TrimSpace(englishTxt), "\n")
	byWord = func() map[string]int {
		m := make(map[string]int, len(words))
		for i, w := range words {
			m[w] = i
		}
		return m
	}()
	// byPrefix maps each word's first four letters (or the whole word, if
	// shorter) to the word: they are unique, and backups often keep only
	// them.
	byPrefix = func() map[string]string {
		m := make(map[string]string, len(words))
		for _, w := range words {
			m[prefix(w)] = w
		}
		return m
	}()
)

func prefix(w string) string {
	if len(w) > 4 {
		return w[:4]
	}
	return w
}

// NewMnemonic is the mnemonic of entropy, which is 16, 20, 24, 28 or 32
// bytes, for 12 to 24 words.
func NewMnemonic(entropy []byte) (string, error) {
	switch len(entropy) {
	case 16, 20, 24, 28, 32:
	default:
		return "", fmt.Errorf("keys: entropy is %d bytes, want 16, 20, 24, 28 or 32", len(entropy))
	}
	sum := sha256.Sum256(entropy)
	cs := len(entropy) / 4 // checksum bits
	bits := new(big.Int).SetBytes(entropy)
	bits.Lsh(bits, uint(cs))
	bits.Or(bits, big.NewInt(int64(sum[0]>>(8-cs))))
	n := (len(entropy)*8 + cs) / 11
	out := make([]string, n)
	mask := big.NewInt(2047)
	for i := n - 1; i >= 0; i-- {
		out[i] = words[new(big.Int).And(bits, mask).Int64()]
		bits.Rsh(bits, 11)
	}
	return strings.Join(out, " "), nil
}

// GenerateMnemonic is a new 24-word mnemonic of 32 random bytes.
func GenerateMnemonic() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return NewMnemonic(b[:])
}

// expand is the mnemonic's words in full, accepting each word's first
// four letters as chia does, or an error if a word is unknown or the
// count is not 12, 15, 18, 21 or 24.
func expand(mnemonic string) ([]string, error) {
	ws := strings.Fields(mnemonic)
	switch len(ws) {
	case 12, 15, 18, 21, 24:
	default:
		return nil, fmt.Errorf("keys: the mnemonic has %d words, want 12, 15, 18, 21 or 24", len(ws))
	}
	full := make([]string, len(ws))
	for i, w := range ws {
		if len(w) == 4 {
			f, ok := byPrefix[w]
			if !ok {
				return nil, fmt.Errorf("keys: %q is not in the word list", w)
			}
			full[i] = f
			continue
		}
		if _, ok := byWord[w]; !ok {
			return nil, fmt.Errorf("keys: %q is not in the word list", w)
		}
		full[i] = w
	}
	return full, nil
}

// Entropy is the entropy a mnemonic encodes, after checking its checksum.
// As in chia, a word may be shortened to its first four letters.
func Entropy(mnemonic string) ([]byte, error) {
	ws, err := expand(mnemonic)
	if err != nil {
		return nil, err
	}
	bits := new(big.Int)
	for _, w := range ws {
		bits.Lsh(bits, 11)
		bits.Or(bits, big.NewInt(int64(byWord[w])))
	}
	cs := len(ws) / 3
	checksum := new(big.Int).And(bits, big.NewInt(int64(1)<<cs-1)).Int64()
	entropy := make([]byte, (len(ws)*11-cs)/8)
	bits.Rsh(bits, uint(cs)).FillBytes(entropy)
	sum := sha256.Sum256(entropy)
	if int64(sum[0]>>(8-cs)) != checksum {
		return nil, errors.New("keys: the mnemonic's checksum is wrong: are the words in order?")
	}
	return entropy, nil
}

// Seed is the BIP-0039 seed of a mnemonic, with no passphrase, as chia
// computes it: PBKDF2-HMAC-SHA512 of the words in full, 2048 rounds.
// The mnemonic must be valid (see Entropy).
func Seed(mnemonic string) ([]byte, error) {
	if _, err := Entropy(mnemonic); err != nil {
		return nil, err
	}
	ws, _ := expand(mnemonic)
	return pbkdf2.Key(sha512.New, strings.Join(ws, " "), []byte("mnemonic"), 2048, 64)
}

// MasterFromMnemonic is the master private key of a mnemonic, the key
// chia's keychain stores and names by its fingerprint.
func MasterFromMnemonic(mnemonic string) (bls.SecretKey, error) {
	seed, err := Seed(mnemonic)
	if err != nil {
		return bls.SecretKey{}, err
	}
	return bls.KeyGen(seed)
}

func derive(sk bls.SecretKey, path ...uint32) bls.SecretKey {
	for _, i := range path {
		sk = sk.DeriveHardened(i)
	}
	return sk
}

func deriveUnhardened(sk bls.SecretKey, path ...uint32) bls.SecretKey {
	for _, i := range path {
		sk = sk.DeriveUnhardened(i)
	}
	return sk
}

func derivePublic(pk bls.PublicKey, path ...uint32) bls.PublicKey {
	for _, i := range path {
		pk = pk.DeriveUnhardened(i)
	}
	return pk
}

// The derivation path's first elements: 12381 for BLS12-381, 8444 for
// chia, then the key's use.
const (
	purpose  = 12381
	coinType = 8444

	useFarmer         = 0
	usePool           = 1
	useWallet         = 2
	useLocal          = 3
	useSingletonOwner = 5
	usePoolAuth       = 6
)

// WalletIntermediate is the parent of the hardened wallet keys,
// m/12381/8444/2: its DeriveHardened(index) is Wallet(master, index).
// Deriving many wallet keys from it saves deriving the path each time.
func WalletIntermediate(master bls.SecretKey) bls.SecretKey {
	return derive(master, purpose, coinType, useWallet)
}

// WalletIntermediateUnhardened is the parent of the unhardened wallet
// keys: its DeriveUnhardened(index) is WalletUnhardened(master, index).
func WalletIntermediateUnhardened(master bls.SecretKey) bls.SecretKey {
	return deriveUnhardened(master, purpose, coinType, useWallet)
}

// WalletIntermediatePublicKey is the public key of
// WalletIntermediateUnhardened, from the master public key: its
// DeriveUnhardened(index) is WalletPublicKey(master, index).
func WalletIntermediatePublicKey(master bls.PublicKey) bls.PublicKey {
	return derivePublic(master, purpose, coinType, useWallet)
}

// Wallet is the hardened wallet key at index, m/12381/8444/2/index. Chia
// wallets look for coins of both kinds; the unhardened keys are the
// usual ones.
func Wallet(master bls.SecretKey, index uint32) bls.SecretKey {
	return derive(master, purpose, coinType, useWallet, index)
}

// WalletUnhardened is the unhardened wallet key at index, the key of the
// standard puzzle at a wallet's index-th address.
func WalletUnhardened(master bls.SecretKey, index uint32) bls.SecretKey {
	return deriveUnhardened(master, purpose, coinType, useWallet, index)
}

// WalletPublicKey is the public key of WalletUnhardened(master, index),
// from the master public key alone: what a watch-only wallet or an
// indexer needs to find a wallet's coins.
func WalletPublicKey(master bls.PublicKey, index uint32) bls.PublicKey {
	return derivePublic(master, purpose, coinType, useWallet, index)
}

// Farmer is the farmer key, m/12381/8444/0/0.
func Farmer(master bls.SecretKey) bls.SecretKey {
	return derive(master, purpose, coinType, useFarmer, 0)
}

// Pool is the pool key, m/12381/8444/1/0.
func Pool(master bls.SecretKey) bls.SecretKey {
	return derive(master, purpose, coinType, usePool, 0)
}

// Local is the local key, m/12381/8444/3/0, which signs a farmer's
// plots' local part.
func Local(master bls.SecretKey) bls.SecretKey {
	return derive(master, purpose, coinType, useLocal, 0)
}

// SingletonOwner is the owner key of a plot NFT (pool wallet) at index,
// m/12381/8444/5/index.
func SingletonOwner(master bls.SecretKey, poolWalletIndex uint32) bls.SecretKey {
	return derive(master, purpose, coinType, useSingletonOwner, poolWalletIndex)
}

// PoolingAuthentication is a plot NFT's pool authentication key,
// m/12381/8444/6/(poolWalletIndex*10000 + index).
func PoolingAuthentication(master bls.SecretKey, poolWalletIndex, index uint32) bls.SecretKey {
	return derive(master, purpose, coinType, usePoolAuth, poolWalletIndex*10000+index)
}
