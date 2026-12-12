package chia

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/synthlike/go-chia/bls"
)

// CoinSpend is the spend of one coin: the coin, its puzzle (whose tree hash
// must be the coin's puzzle hash) and the solution the puzzle runs with.
type CoinSpend struct {
	Coin         Coin    `json:"coin"`
	PuzzleReveal Program `json:"puzzle_reveal"`
	Solution     Program `json:"solution"`
}

// NewCoinSpend is a CoinSpend.
func NewCoinSpend(coin Coin, puzzle, solution Program) CoinSpend {
	return CoinSpend{Coin: coin, PuzzleReveal: puzzle, Solution: solution}
}

// Conditions runs the puzzle with the solution and returns the conditions
// it outputs, with the cost of running it.
func (cs CoinSpend) Conditions() (Program, uint64, error) {
	return cs.PuzzleReveal.Run(cs.Solution, 0)
}

// SpendBundle is a transaction: coin spends that go into a block together,
// with one aggregated signature for all of them.
type SpendBundle struct {
	CoinSpends          []CoinSpend   `json:"coin_spends"`
	AggregatedSignature bls.Signature `json:"aggregated_signature"`
}

// MarshalJSON writes the bundle in the RPC's form, with coin_spends a
// list even when empty.
func (sb SpendBundle) MarshalJSON() ([]byte, error) {
	type plain SpendBundle
	if sb.CoinSpends == nil {
		sb.CoinSpends = []CoinSpend{}
	}
	return json.Marshal(plain(sb))
}

// ID is the bundle's name, the hash of its streamable encoding.
func (sb SpendBundle) ID() Bytes32 { return sha256.Sum256(sb.Bytes()) }

// Bytes is the bundle in Chia's streamable encoding.
func (sb SpendBundle) Bytes() []byte {
	var b []byte
	b = binary.BigEndian.AppendUint32(b, uint32(len(sb.CoinSpends)))
	for _, cs := range sb.CoinSpends {
		b = appendCoin(b, cs.Coin)
		b = append(b, cs.PuzzleReveal...)
		b = append(b, cs.Solution...)
	}
	sig := sb.AggregatedSignature.Bytes()
	return append(b, sig[:]...)
}

// Bytes is the coin in Chia's streamable encoding.
func (c Coin) Bytes() []byte { return appendCoin(nil, c) }

func appendCoin(b []byte, c Coin) []byte {
	b = append(b, c.ParentCoinInfo[:]...)
	b = append(b, c.PuzzleHash[:]...)
	return binary.BigEndian.AppendUint64(b, c.Amount)
}

// SpendBundleFromBytes reads a spend bundle in Chia's streamable encoding.
func SpendBundleFromBytes(b []byte) (SpendBundle, error) {
	var sb SpendBundle
	if len(b) < 4 {
		return sb, errShort
	}
	n := binary.BigEndian.Uint32(b)
	b = b[4:]
	for range n {
		if len(b) < 72 {
			return SpendBundle{}, errShort
		}
		var cs CoinSpend
		copy(cs.Coin.ParentCoinInfo[:], b)
		copy(cs.Coin.PuzzleHash[:], b[32:])
		cs.Coin.Amount = binary.BigEndian.Uint64(b[64:])
		b = b[72:]
		var err error
		if cs.PuzzleReveal, b, err = readProgram(b); err != nil {
			return SpendBundle{}, err
		}
		if cs.Solution, b, err = readProgram(b); err != nil {
			return SpendBundle{}, err
		}
		sb.CoinSpends = append(sb.CoinSpends, cs)
	}
	if len(b) != 96 {
		return SpendBundle{}, fmt.Errorf("chia: %d bytes for the signature, want 96", len(b))
	}
	sig, err := bls.SignatureFromBytes(b)
	if err != nil {
		return SpendBundle{}, err
	}
	sb.AggregatedSignature = sig
	return sb, nil
}

var errShort = errors.New("chia: truncated spend bundle")

// readProgram reads a serialized program (without back references) from
// the front of b.
func readProgram(b []byte) (Program, []byte, error) {
	end, err := skip(b, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("chia: bad program in spend bundle: %w", err)
	}
	return Program(bytes.Clone(b[:end])), b[end:], nil
}

// Aggregate combines spend bundles into one.
func Aggregate(bundles ...SpendBundle) SpendBundle {
	var r SpendBundle
	sigs := make([]bls.Signature, len(bundles))
	for i, b := range bundles {
		r.CoinSpends = append(r.CoinSpends, b.CoinSpends...)
		sigs[i] = b.AggregatedSignature
	}
	r.AggregatedSignature = bls.Aggregate(sigs...)
	return r
}

// Additions are the coins the bundle creates, from the CREATE_COIN
// conditions of its spends.
func (sb SpendBundle) Additions() ([]Coin, error) {
	var r []Coin
	for _, cs := range sb.CoinSpends {
		conds, _, err := cs.Conditions()
		if err != nil {
			return nil, fmt.Errorf("chia: running the puzzle of coin %s: %w", cs.Coin.ID(), err)
		}
		items, ok := conds.ListItems()
		if !ok {
			return nil, fmt.Errorf("chia: coin %s's conditions are not a list", cs.Coin.ID())
		}
		parent := cs.Coin.ID()
		for _, c := range items {
			args, ok := c.ListItems()
			if !ok || len(args) < 3 || !args[0].Equal(Program{51}) {
				continue
			}
			ph, ok1 := args[1].AsBytes32()
			amount, ok2 := args[2].AsUint64()
			if !ok1 || !ok2 {
				return nil, fmt.Errorf("chia: malformed CREATE_COIN in coin %s's spend", parent)
			}
			r = append(r, Coin{ParentCoinInfo: parent, PuzzleHash: ph, Amount: amount})
		}
	}
	return r, nil
}
