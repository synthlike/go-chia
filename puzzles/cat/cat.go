// Package cat drives CAT2, Chia's fungible token standard.
//
// A CAT coin's puzzle is the CAT2 outer puzzle curried with the token's
// asset ID (the hash of its TAIL, the program that controls issuance)
// and an inner puzzle, usually the standard puzzle, which owns the coin.
// Spending CATs needs each coin's lineage proof (from the spend of its
// parent, see FromParentSpend) and spends all the coins of one asset
// together in a ring (see SpendAll).
package cat

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
)

var catModHashHash = chia.TreeHashAtom(puzzles.CATHash[:])

// Puzzle is the CAT puzzle for asset assetID owned by inner.
func Puzzle(assetID chia.Bytes32, inner chia.Program) chia.Program {
	return puzzles.CAT.Curry(chia.Atom(puzzles.CATHash[:]), chia.Atom(assetID[:]), inner)
}

// PuzzleHash is the puzzle hash of a CAT of asset assetID whose inner
// puzzle hashes to innerPuzzleHash.
func PuzzleHash(assetID, innerPuzzleHash chia.Bytes32) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.CATHash, catModHashHash, chia.TreeHashAtom(assetID[:]), innerPuzzleHash)
}

// Parse reports whether puzzle is a CAT2 puzzle, and returns its asset ID
// and inner puzzle.
func Parse(puzzle chia.Program) (assetID chia.Bytes32, inner chia.Program, ok bool) {
	mod, args, ok := puzzle.Uncurry()
	if !ok || len(args) != 3 || !mod.Equal(puzzles.CAT) {
		return assetID, nil, false
	}
	modHash, ok := args[0].AsBytes32()
	if !ok || modHash != puzzles.CATHash {
		return assetID, nil, false
	}
	assetID, ok = args[1].AsBytes32()
	if !ok {
		return assetID, nil, false
	}
	return assetID, args[2], true
}

// LineageProof proves a CAT coin's parent was a CAT of the same asset: the
// parent's parent, inner puzzle hash and amount.
type LineageProof struct {
	ParentParentCoinInfo  chia.Bytes32
	ParentInnerPuzzleHash chia.Bytes32
	ParentAmount          uint64
}

func (lp *LineageProof) program() chia.Program {
	if lp == nil {
		return chia.Nil
	}
	return chia.List(chia.Atom(lp.ParentParentCoinInfo[:]), chia.Atom(lp.ParentInnerPuzzleHash[:]), chia.Uint(lp.ParentAmount))
}

// Cat is a CAT coin with what spending it needs.
type Cat struct {
	Coin            chia.Coin
	AssetID         chia.Bytes32
	InnerPuzzleHash chia.Bytes32
	// Lineage is nil for an eve coin, one whose parent is not a CAT of
	// this asset; spending it needs the TAIL's permission.
	Lineage *LineageProof
}

// Children are the CAT coins that a CAT coin's spend creates.
func Children(spend chia.CoinSpend) ([]Cat, error) {
	assetID, inner, ok := Parse(spend.PuzzleReveal)
	if !ok {
		return nil, errors.New("cat: the spend is not of a CAT coin")
	}
	innerSolution := spend.Solution.First()
	if innerSolution == nil {
		return nil, errors.New("cat: the spend's solution is not a CAT solution")
	}
	conds, err := innerConditions(inner, innerSolution)
	if err != nil {
		return nil, err
	}
	lineage := &LineageProof{
		ParentParentCoinInfo:  spend.Coin.ParentCoinInfo,
		ParentInnerPuzzleHash: inner.TreeHash(),
		ParentAmount:          spend.Coin.Amount,
	}
	parent := spend.Coin.ID()
	var r []Cat
	for _, c := range conds {
		cc, ok := c.AsCreateCoin()
		if !ok {
			continue // includes the TAIL's magic CREATE_COIN with amount -113
		}
		r = append(r, Cat{
			Coin:            chia.Coin{ParentCoinInfo: parent, PuzzleHash: PuzzleHash(assetID, cc.PuzzleHash), Amount: cc.Amount},
			AssetID:         assetID,
			InnerPuzzleHash: cc.PuzzleHash,
			Lineage:         lineage,
		})
	}
	return r, nil
}

// FromParentSpend is the CAT coin that parent's spend created, for
// spending it. The parent spend comes from the node (rpc.Client's
// ParentSpend).
func FromParentSpend(parent chia.CoinSpend, coin chia.Coin) (Cat, error) {
	if parent.Coin.ID() != coin.ParentCoinInfo {
		return Cat{}, errors.New("cat: the spend is not of the coin's parent")
	}
	children, err := Children(parent)
	if err != nil {
		return Cat{}, err
	}
	for _, c := range children {
		if c.Coin == coin {
			return c, nil
		}
	}
	return Cat{}, fmt.Errorf("cat: the parent spend did not create coin %s as a CAT", coin.ID())
}

func innerConditions(inner, solution chia.Program) ([]conditions.Condition, error) {
	out, _, err := inner.Run(solution, 0)
	if err != nil {
		return nil, fmt.Errorf("cat: running the inner puzzle: %w", err)
	}
	return conditions.Parse(out)
}

// TailMagicAmount is the amount of the CREATE_COIN condition with which an
// inner puzzle reveals and runs the TAIL.
const TailMagicAmount = -113

// RunTail is the condition an inner puzzle outputs to run tail with
// solution, as issuing, melting or otherwise changing the supply needs.
func RunTail(tail, solution chia.Program) conditions.Condition {
	return conditions.New(conditions.CreateCoinOp, chia.Nil, chia.Int(TailMagicAmount), tail, solution)
}

// Spend is one CAT coin to spend in SpendAll.
type Spend struct {
	Cat           Cat
	InnerPuzzle   chia.Program
	InnerSolution chia.Program
	// ExtraDelta is the change in supply this coin's TAIL allows: negative
	// to melt, positive to issue.
	ExtraDelta int64
}

// SpendAll spends CAT coins of one asset together. Their inner puzzles'
// outputs, plus the extra deltas, must add up to their inputs. The
// result still needs signatures (see the sign package).
func SpendAll(spends []Spend) ([]chia.CoinSpend, error) {
	n := len(spends)
	if n == 0 {
		return nil, errors.New("cat: nothing to spend")
	}
	deltas := make([]*big.Int, n)
	sum := new(big.Int)
	for i, s := range spends {
		if s.Cat.AssetID != spends[0].Cat.AssetID {
			return nil, errors.New("cat: spends of different assets")
		}
		if s.InnerPuzzle.TreeHash() != s.Cat.InnerPuzzleHash {
			return nil, fmt.Errorf("cat: coin %s: inner puzzle does not match its hash", s.Cat.Coin.ID())
		}
		if PuzzleHash(s.Cat.AssetID, s.Cat.InnerPuzzleHash) != s.Cat.Coin.PuzzleHash {
			return nil, fmt.Errorf("cat: coin %s is not a CAT of asset %s with this inner puzzle", s.Cat.Coin.ID(), s.Cat.AssetID)
		}
		conds, err := innerConditions(s.InnerPuzzle, s.InnerSolution)
		if err != nil {
			return nil, err
		}
		total := new(big.Int).Neg(big.NewInt(s.ExtraDelta))
		tailMagic := big.NewInt(TailMagicAmount)
		for _, c := range conds {
			if c.Opcode != conditions.CreateCoinOp || len(c.Args) < 2 {
				continue
			}
			amount, ok := c.Args[1].AsBigInt()
			if !ok {
				return nil, fmt.Errorf("cat: coin %s: bad CREATE_COIN amount", s.Cat.Coin.ID())
			}
			if amount.Cmp(tailMagic) == 0 {
				continue // the TAIL's magic -113
			}
			if amount.Sign() < 0 {
				return nil, fmt.Errorf("cat: coin %s: negative CREATE_COIN amount %s", s.Cat.Coin.ID(), amount)
			}
			total.Add(total, amount)
		}
		deltas[i] = new(big.Int).Sub(new(big.Int).SetUint64(s.Cat.Coin.Amount), total)
		sum.Add(sum, deltas[i])
	}
	if sum.Sign() != 0 {
		return nil, fmt.Errorf("cat: inputs and outputs differ by %s mojos", sum)
	}
	// subtotals: running sums of the deltas, shifted so the smallest is 0
	subtotals := make([]*big.Int, n)
	running, lowest := new(big.Int), new(big.Int)
	for i, d := range deltas {
		subtotals[i] = new(big.Int).Set(running)
		if running.Cmp(lowest) < 0 {
			lowest.Set(running)
		}
		running.Add(running, d)
	}
	r := make([]chia.CoinSpend, n)
	for i, s := range spends {
		prev := spends[(i+n-1)%n].Cat.Coin
		next := spends[(i+1)%n].Cat
		c := s.Cat.Coin
		solution := chia.List(
			s.InnerSolution,
			s.Cat.Lineage.program(),
			chia.Atom(idBytes(prev.ID())),
			chia.List(chia.Atom(c.ParentCoinInfo[:]), chia.Atom(c.PuzzleHash[:]), chia.Uint(c.Amount)),
			chia.List(chia.Atom(next.Coin.ParentCoinInfo[:]), chia.Atom(next.InnerPuzzleHash[:]), chia.Uint(next.Coin.Amount)),
			chia.BigInt(new(big.Int).Sub(subtotals[i], lowest)),
			chia.Int(s.ExtraDelta),
		)
		r[i] = chia.NewCoinSpend(c, Puzzle(s.Cat.AssetID, s.InnerPuzzle), solution)
	}
	return r, nil
}

func idBytes(b chia.Bytes32) []byte { return b[:] }
