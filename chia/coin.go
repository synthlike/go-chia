package chia

import (
	"crypto/sha256"
	"math/big"

	clvm "github.com/synthlike/go-clvm"
)

// Coin is an unspent or spent coin: the coin that created it, the hash of
// the puzzle that locks it, and its value in mojos.
type Coin struct {
	ParentCoinInfo Bytes32 `json:"parent_coin_info"`
	PuzzleHash     Bytes32 `json:"puzzle_hash"`
	Amount         uint64  `json:"amount"`
}

// ID is the coin's name: sha256(parent || puzzle hash || amount), with the
// amount as a minimal CLVM integer.
func (c Coin) ID() Bytes32 {
	h := sha256.New()
	h.Write(c.ParentCoinInfo[:])
	h.Write(c.PuzzleHash[:])
	h.Write(AmountBytes(c.Amount))
	var r Bytes32
	h.Sum(r[:0])
	return r
}

// AmountBytes is an amount as a minimal CLVM integer, as coin IDs and
// AGG_SIG messages use it.
func AmountBytes(amount uint64) []byte {
	return clvm.NumberToBytes(new(big.Int).SetUint64(amount))
}
