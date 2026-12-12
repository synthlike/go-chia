// Package clawback drives clawback v2 (CHIP-0044): a puzzle, usually the
// inner puzzle of an XCH or CAT coin, that the sender can spend until an
// absolute timestamp and the receiver after it.
//
// The puzzle is p2_1_of_n with a merkle tree of three spend paths:
//
//   - the sender's puzzle, behind ASSERT_BEFORE_SECONDS_ABSOLUTE, to claw
//     the coin back (Recover) or send it on early (Force);
//   - the receiver's puzzle, behind ASSERT_SECONDS_ABSOLUTE, to claim it
//     (Finish);
//   - a fixed list of conditions that anyone may spend after expiry,
//     which sends the coin to the receiver (PushThrough).
//
// A clawback coin is hinted to the receiver, with a second memo, (sender
// seconds), from which a wallet rebuilds the clawback (FromMemos).
package clawback

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// Clawback is a clawback's terms.
type Clawback struct {
	// Sender and Receiver are the puzzle hashes of the two parties'
	// puzzles.
	Sender, Receiver chia.Bytes32
	// Seconds is the timestamp at which the clawback expires: the sender
	// may spend it before, the receiver at or after.
	Seconds uint64
	// Amount is the amount of the clawback coin, which the push-through
	// path sends on.
	Amount uint64
	// Hinted is whether the coins the spend paths create are hinted with
	// their puzzle hash: set it when the clawback is a CAT's inner puzzle,
	// or another wrapped coin's.
	Hinted bool
}

func (c Clawback) senderCondition() conditions.Condition {
	return conditions.AssertBeforeSecondsAbsolute(c.Seconds)
}

func (c Clawback) receiverCondition() conditions.Condition {
	return conditions.AssertSecondsAbsolute(c.Seconds)
}

func pathHash(cond conditions.Condition, puzzleHash chia.Bytes32) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.AugmentedConditionHash, cond.Program().TreeHash(), puzzleHash)
}

// createCoin is the CREATE_COIN of a spend path to ph.
func (c Clawback) createCoin(ph chia.Bytes32) conditions.Condition {
	if c.Hinted {
		return conditions.CreateCoin(ph, c.Amount, ph[:])
	}
	return conditions.CreateCoin(ph, c.Amount)
}

// pushThrough is the push-through path's puzzle: a quoted list of the
// conditions it outputs.
func (c Clawback) pushThrough() chia.Program {
	return chia.Quote(conditions.Program(c.receiverCondition(), c.createCoin(c.Receiver)))
}

func (c Clawback) tree() *merkleTree {
	return newMerkleTree([]chia.Bytes32{
		pathHash(c.senderCondition(), c.Sender),
		pathHash(c.receiverCondition(), c.Receiver),
		c.pushThrough().TreeHash(),
	})
}

// PuzzleHash is the hash of the clawback puzzle.
func (c Clawback) PuzzleHash() chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.P2OneOfNHash, chia.TreeHashAtom(c.tree().root[:]))
}

// Puzzle is the clawback puzzle.
func (c Clawback) Puzzle() chia.Program {
	root := c.tree().root
	return puzzles.P2OneOfN.Curry(chia.Atom(root[:]))
}

// Memos are the memos of the CREATE_COIN that creates the clawback coin:
// the receiver's puzzle hash, as the hint, then (sender seconds).
func (c Clawback) Memos() chia.Program {
	return chia.List(chia.Atom(c.Receiver[:]), chia.List(chia.Atom(c.Sender[:]), chia.Uint(c.Seconds)))
}

// CreateCoin is the condition that creates the clawback coin, with its
// memos. For a CAT clawback, use it in the CAT's inner puzzle: its puzzle
// hash is the clawback's, the CAT's inner puzzle hash.
func (c Clawback) CreateCoin() conditions.Condition {
	ph := c.PuzzleHash()
	return conditions.New(conditions.CreateCoinOp, chia.Atom(ph[:]), chia.Uint(c.Amount), c.Memos())
}

// Spend is a spend of the clawback puzzle: the whole spend of an XCH
// clawback coin, or the inner puzzle and solution of a CAT's.
type Spend struct {
	Puzzle, Solution chia.Program
}

// CoinSpend is the spend of the XCH coin locked by the clawback puzzle.
func (s Spend) CoinSpend(coin chia.Coin) chia.CoinSpend {
	return chia.NewCoinSpend(coin, s.Puzzle, s.Solution)
}

func (c Clawback) spend(leaf chia.Bytes32, puzzle, solution chia.Program) (Spend, error) {
	t := c.tree()
	proof, ok := t.proof(leaf)
	if !ok {
		return Spend{}, errors.New("clawback: the path is not in the tree")
	}
	return Spend{Puzzle: puzzles.P2OneOfN.Curry(chia.Atom(t.root[:])), Solution: chia.List(proof, puzzle, solution)}, nil
}

func (c Clawback) augmented(cond conditions.Condition, ph chia.Bytes32, inner, innerSolution chia.Program) (Spend, error) {
	if inner.TreeHash() != ph {
		return Spend{}, errors.New("clawback: the puzzle does not match the party's puzzle hash")
	}
	puzzle := puzzles.AugmentedCondition.Curry(cond.Program(), inner)
	return c.spend(pathHash(cond, ph), puzzle, chia.List(innerSolution))
}

// SenderSpend spends the clawback through the sender's path, which is
// valid only before it expires, with the sender's puzzle and solution.
func (c Clawback) SenderSpend(sender, solution chia.Program) (Spend, error) {
	return c.augmented(c.senderCondition(), c.Sender, sender, solution)
}

// ReceiverSpend spends the clawback through the receiver's path, which is
// valid only once it expires, with the receiver's puzzle and solution.
func (c Clawback) ReceiverSpend(receiver, solution chia.Program) (Spend, error) {
	return c.augmented(c.receiverCondition(), c.Receiver, receiver, solution)
}

// PushThrough spends the clawback through the push-through path, which
// anyone may do once it expires, with no signature: it sends the coin to
// the receiver.
func (c Clawback) PushThrough() Spend {
	s, err := c.spend(c.pushThrough().TreeHash(), c.pushThrough(), chia.Nil)
	if err != nil {
		panic(err) // the path is always in the tree
	}
	return s
}

func (c Clawback) send(path func(chia.Program, chia.Program) (Spend, error), owner standard.Layer, to chia.Bytes32, extra []conditions.Condition) (Spend, error) {
	conds := append(append([]conditions.Condition{}, extra...), c.createCoin(to))
	return path(owner.Puzzle(), standard.Solution(conds...))
}

// Recover claws the coin back to the sender, whose standard puzzle layer
// signs, before it expires. Extra conditions go in the spend.
func (c Clawback) Recover(sender standard.Layer, extra ...conditions.Condition) (Spend, error) {
	return c.send(c.SenderSpend, sender, c.Sender, extra)
}

// Force sends the coin to the receiver early, signed by the sender's
// standard puzzle layer, before it expires.
func (c Clawback) Force(sender standard.Layer, extra ...conditions.Condition) (Spend, error) {
	return c.send(c.SenderSpend, sender, c.Receiver, extra)
}

// Finish claims the coin to the receiver's puzzle hash, signed by the
// receiver's standard puzzle layer, once it expires.
func (c Clawback) Finish(receiver standard.Layer, extra ...conditions.Condition) (Spend, error) {
	return c.send(c.ReceiverSpend, receiver, c.Receiver, extra)
}

// FromMemos rebuilds a clawback from the memos of the CREATE_COIN that
// created the coin, (receiver (sender seconds)), and the coin's puzzle
// hash (its inner puzzle hash, for a CAT) and amount. It tries the
// clawback with hinted outputs and without, and reports whether either
// has the puzzle hash.
func FromMemos(memos chia.Program, puzzleHash chia.Bytes32, amount uint64) (Clawback, bool) {
	items, ok := memos.ListItems()
	if !ok || len(items) < 2 {
		return Clawback{}, false
	}
	terms, ok := items[1].ListItems()
	if !ok || len(terms) != 2 {
		return Clawback{}, false
	}
	var c Clawback
	var ok1, ok2, ok3 bool
	c.Receiver, ok1 = items[0].AsBytes32()
	c.Sender, ok2 = terms[0].AsBytes32()
	c.Seconds, ok3 = terms[1].AsUint64()
	if !ok1 || !ok2 || !ok3 {
		return Clawback{}, false
	}
	c.Amount = amount
	for _, hinted := range []bool{false, true} {
		c.Hinted = hinted
		if c.PuzzleHash() == puzzleHash {
			return c, true
		}
	}
	return Clawback{}, false
}

// FromParentSpend is the clawback that locks coin, an XCH coin or a CAT
// whose inner puzzle is the clawback, from the spend that created it.
func FromParentSpend(parent chia.CoinSpend, coin chia.Coin) (Clawback, error) {
	if coin.ParentCoinInfo != parent.Coin.ID() {
		return Clawback{}, fmt.Errorf("clawback: coin %s is not a child of coin %s", coin.ID(), parent.Coin.ID())
	}
	puzzle, solution, ph := parent.PuzzleReveal, parent.Solution, coin.PuzzleHash
	if _, inner, ok := cat.Parse(parent.PuzzleReveal); ok {
		child, err := cat.FromParentSpend(parent, coin)
		if err != nil {
			return Clawback{}, err
		}
		puzzle, solution, ph = inner, parent.Solution.First(), child.InnerPuzzleHash
	}
	out, _, err := puzzle.Run(solution, 11_000_000_000)
	if err != nil {
		return Clawback{}, fmt.Errorf("clawback: running the parent's puzzle: %w", err)
	}
	conds, err := conditions.Parse(out)
	if err != nil {
		return Clawback{}, err
	}
	for _, cond := range conds {
		cc, ok := cond.AsCreateCoin()
		if !ok || cc.PuzzleHash != ph || cc.Amount != coin.Amount || len(cond.Args) < 3 {
			continue
		}
		if c, ok := FromMemos(cond.Args[2], ph, coin.Amount); ok {
			return c, nil
		}
	}
	return Clawback{}, fmt.Errorf("clawback: coin %s is not a clawback its parent describes", coin.ID())
}

// merkleTree is the merkle tree p2_1_of_n checks proofs against: leaves
// hash as sha256(1 || leaf) and nodes as sha256(2 || left || right), and
// a list of leaves splits with the extra leaf on the left
// (chia/wallet/util/merkle_utils.py).
type merkleTree struct {
	root   chia.Bytes32
	proofs map[chia.Bytes32]chia.Program
}

type merkleProof struct {
	path   uint64
	hashes []chia.Bytes32
}

func newMerkleTree(leaves []chia.Bytes32) *merkleTree {
	root, proofs := buildMerkle(leaves)
	t := &merkleTree{root: root, proofs: map[chia.Bytes32]chia.Program{}}
	for leaf, p := range proofs {
		items := make([]chia.Program, len(p.hashes))
		for i, h := range p.hashes {
			items[i] = chia.Atom(h[:])
		}
		// (path hash...), the nearest sibling first
		t.proofs[leaf] = chia.Cons(chia.Uint(p.path), chia.List(items...))
	}
	return t
}

func (t *merkleTree) proof(leaf chia.Bytes32) (chia.Program, bool) {
	p, ok := t.proofs[leaf]
	return p, ok
}

func buildMerkle(leaves []chia.Bytes32) (chia.Bytes32, map[chia.Bytes32]merkleProof) {
	if len(leaves) == 1 {
		return sha256.Sum256(append([]byte{1}, leaves[0][:]...)), map[chia.Bytes32]merkleProof{leaves[0]: {}}
	}
	mid := (len(leaves) + 1) / 2
	left, lp := buildMerkle(leaves[:mid])
	right, rp := buildMerkle(leaves[mid:])
	root := sha256.Sum256(append(append([]byte{2}, left[:]...), right[:]...))
	proofs := map[chia.Bytes32]merkleProof{}
	for leaf, p := range lp {
		proofs[leaf] = merkleProof{p.path, append(p.hashes, right)}
	}
	for leaf, p := range rp {
		proofs[leaf] = merkleProof{p.path | 1<<len(p.hashes), append(p.hashes, left)}
	}
	return root, proofs
}
