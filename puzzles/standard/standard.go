// Package standard drives the standard wallet puzzle,
// p2_delegated_puzzle_or_hidden_puzzle, which locks XCH (and the inner
// puzzle of CATs and other assets) to a key.
//
// The puzzle is curried with a synthetic key: the wallet's public key
// plus an offset derived from a hidden puzzle. Spending it needs a
// signature by the synthetic secret key (SyntheticSecretKey) of the hash
// of a delegated puzzle, which returns the spend's conditions.
package standard

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"

	clvm "github.com/synthlike/go-clvm"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
)

// SyntheticOffset is the scalar added to a public key with a hidden
// puzzle: sha256(public key || hidden puzzle hash), as a signed integer,
// modulo the group order.
func SyntheticOffset(pk bls.PublicKey, hiddenPuzzleHash chia.Bytes32) bls.SecretKey {
	b := pk.Bytes()
	h := sha256.Sum256(append(b[:], hiddenPuzzleHash[:]...))
	return bls.SecretKeyFromInt(clvm.NumberFromBytes(h[:]))
}

// SyntheticPublicKey is pk with the default hidden puzzle: the key the
// standard puzzle is curried with.
func SyntheticPublicKey(pk bls.PublicKey) bls.PublicKey {
	return SyntheticPublicKeyWithHidden(pk, puzzles.DefaultHiddenPuzzleHash)
}

// SyntheticPublicKeyWithHidden is pk with the given hidden puzzle.
func SyntheticPublicKeyWithHidden(pk bls.PublicKey, hiddenPuzzleHash chia.Bytes32) bls.PublicKey {
	return pk.Add(SyntheticOffset(pk, hiddenPuzzleHash).PublicKey())
}

// SyntheticSecretKey is the secret key of SyntheticPublicKey(sk's public
// key): the key that signs standard puzzle spends.
func SyntheticSecretKey(sk bls.SecretKey) bls.SecretKey {
	return SyntheticSecretKeyWithHidden(sk, puzzles.DefaultHiddenPuzzleHash)
}

// SyntheticSecretKeyWithHidden is SyntheticSecretKey with the given hidden
// puzzle.
func SyntheticSecretKeyWithHidden(sk bls.SecretKey, hiddenPuzzleHash chia.Bytes32) bls.SecretKey {
	return sk.Add(SyntheticOffset(sk.PublicKey(), hiddenPuzzleHash))
}

// Layer is the standard puzzle for one synthetic key.
type Layer struct {
	SyntheticKey bls.PublicKey
}

// New is the standard puzzle of the wallet key pk, with the default hidden
// puzzle.
func New(pk bls.PublicKey) Layer { return Layer{SyntheticKey: SyntheticPublicKey(pk)} }

// FromSyntheticKey is the standard puzzle curried with the synthetic key
// sk.
func FromSyntheticKey(sk bls.PublicKey) Layer { return Layer{SyntheticKey: sk} }

// Puzzle is the curried puzzle.
func (l Layer) Puzzle() chia.Program {
	b := l.SyntheticKey.Bytes()
	return puzzles.Standard.Curry(chia.Atom(b[:]))
}

// PuzzleHash is the puzzle's tree hash: the puzzle hash of the coins it
// locks.
func (l Layer) PuzzleHash() chia.Bytes32 {
	b := l.SyntheticKey.Bytes()
	return chia.CurryTreeHash(puzzles.StandardHash, chia.TreeHashAtom(b[:]))
}

// Address is the puzzle hash as an address on a network with the given
// prefix, such as "xch".
func (l Layer) Address(prefix string) string { return address.Encode(l.PuzzleHash(), prefix) }

// DelegatedSolution is the solution that runs delegatedPuzzle with
// delegatedSolution. The spend needs the synthetic key's AGG_SIG_ME
// signature of delegatedPuzzle's tree hash.
func DelegatedSolution(delegatedPuzzle, delegatedSolution chia.Program) chia.Program {
	return chia.List(chia.Nil, delegatedPuzzle, delegatedSolution)
}

// Solution is the solution that outputs conds, through the delegated
// puzzle (q . conds).
func Solution(conds ...conditions.Condition) chia.Program {
	return DelegatedSolution(chia.Quote(conditions.Program(conds...)), chia.Nil)
}

// Spend spends coin, which this puzzle locks, with conds as its
// conditions.
func (l Layer) Spend(coin chia.Coin, conds ...conditions.Condition) chia.CoinSpend {
	return chia.NewCoinSpend(coin, l.Puzzle(), Solution(conds...))
}

// Payment is an output of Send.
type Payment struct {
	PuzzleHash chia.Bytes32
	Amount     uint64
	// Memos go in the CREATE_COIN condition. Wallets expect the first to
	// be the receiver's puzzle hash (a hint); see Hinted.
	Memos [][]byte
}

// Hinted is a payment of amount to ph with ph as its hint, as wallets
// send.
func Hinted(ph chia.Bytes32, amount uint64) Payment {
	return Payment{PuzzleHash: ph, Amount: amount, Memos: [][]byte{ph[:]}}
}

// Send spends coins, all locked by this puzzle, to make the payments,
// leave fee for the farmer, and send what is left to change. The first
// coin creates the outputs and outputs the extra conditions, such as an
// announcement assertion that ties the spend to others; the other coins
// require it to be spent with them. CREATE_COINs among the extra
// conditions are paid for like payments.
func (l Layer) Send(coins []chia.Coin, payments []Payment, fee uint64, change chia.Bytes32, extra ...conditions.Condition) ([]chia.CoinSpend, error) {
	if len(coins) == 0 {
		return nil, errors.New("standard: no coins to spend")
	}
	ph := l.PuzzleHash()
	var in, out big.Int
	for _, c := range coins {
		if c.PuzzleHash != ph {
			return nil, fmt.Errorf("standard: coin %s is not locked by this puzzle", c.ID())
		}
		in.Add(&in, new(big.Int).SetUint64(c.Amount))
	}
	var conds []conditions.Condition
	for _, p := range payments {
		out.Add(&out, new(big.Int).SetUint64(p.Amount))
		conds = append(conds, conditions.CreateCoin(p.PuzzleHash, p.Amount, p.Memos...))
	}
	for _, c := range extra {
		if cc, ok := c.AsCreateCoin(); ok {
			out.Add(&out, new(big.Int).SetUint64(cc.Amount))
		}
	}
	out.Add(&out, new(big.Int).SetUint64(fee))
	left := new(big.Int).Sub(&in, &out)
	if left.Sign() < 0 {
		return nil, fmt.Errorf("standard: coins hold %s mojos, payments and fee need %s", &in, &out)
	}
	if left.Sign() > 0 {
		if !left.IsUint64() {
			return nil, errors.New("standard: change does not fit in a coin")
		}
		conds = append(conds, conditions.CreateCoin(change, left.Uint64()))
	}
	if fee > 0 {
		conds = append(conds, conditions.ReserveFee(fee))
	}
	conds = append(conds, extra...)
	primary := coins[0]
	spends := []chia.CoinSpend{l.Spend(primary, conds...)}
	for _, c := range coins[1:] {
		spends = append(spends, l.Spend(c, conditions.AssertConcurrentSpend(primary.ID())))
	}
	return spends, nil
}
