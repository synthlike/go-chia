// Package singleton drives singleton_top_layer_v1_1, the outer puzzle that
// makes a coin unique: exactly one coin at a time carries a launcher ID,
// each spend recreating it with an odd amount. NFTs, DIDs, pool plot NFTs
// and vaults are singletons.
//
// A singleton is created by spending a coin to the launcher puzzle (see
// Launch), spent with a lineage proof of its parent (see Spend and Next),
// and destroyed by melting (see Melt). Coins locked by P2Puzzle can be
// claimed only by the singleton's spends (see ClaimP2).
package singleton

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
)

// MeltAmount is the amount of the CREATE_COIN condition with which a
// singleton's inner puzzle destroys it.
const MeltAmount = -113

// Struct is the singleton struct curried into the puzzle:
// (mod_hash . (launcher_id . launcher_puzzle_hash)).
func Struct(launcherID chia.Bytes32) chia.Program {
	return chia.Cons(chia.Atom(puzzles.SingletonHash[:]),
		chia.Cons(chia.Atom(launcherID[:]), chia.Atom(puzzles.SingletonLauncherHash[:])))
}

// Puzzle is the puzzle of the singleton launcherID with inner puzzle inner.
func Puzzle(launcherID chia.Bytes32, inner chia.Program) chia.Program {
	return puzzles.Singleton.Curry(Struct(launcherID), inner)
}

// PuzzleHash is the puzzle hash of the singleton launcherID whose inner
// puzzle hashes to innerPuzzleHash.
func PuzzleHash(launcherID, innerPuzzleHash chia.Bytes32) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.SingletonHash, Struct(launcherID).TreeHash(), innerPuzzleHash)
}

// Parse reports whether puzzle is a singleton puzzle, and returns its
// launcher ID and inner puzzle.
func Parse(puzzle chia.Program) (launcherID chia.Bytes32, inner chia.Program, ok bool) {
	mod, args, ok := puzzle.Uncurry()
	if !ok || len(args) != 2 || !mod.Equal(puzzles.Singleton) {
		return launcherID, nil, false
	}
	st := args[0]
	if !st.IsPair() || !st.Rest().IsPair() {
		return launcherID, nil, false
	}
	launcherID, ok = st.Rest().First().AsBytes32()
	if !ok || !st.Equal(Struct(launcherID)) {
		return launcherID, nil, false
	}
	return launcherID, args[1], true
}

// LineageProof proves a singleton coin's parent: the parent's parent,
// inner puzzle hash and amount.
type LineageProof struct {
	ParentParentCoinInfo chia.Bytes32
	// ParentInnerPuzzleHash is nil when the parent is the launcher, for
	// the first singleton coin (the eve coin).
	ParentInnerPuzzleHash *chia.Bytes32
	ParentAmount          uint64
}

// Program is the proof as the singleton's solution holds it.
func (lp LineageProof) Program() chia.Program {
	if lp.ParentInnerPuzzleHash == nil {
		return chia.List(chia.Atom(lp.ParentParentCoinInfo[:]), chia.Uint(lp.ParentAmount))
	}
	return chia.List(chia.Atom(lp.ParentParentCoinInfo[:]), chia.Atom(lp.ParentInnerPuzzleHash[:]), chia.Uint(lp.ParentAmount))
}

// Singleton is a singleton coin with what spending it needs.
type Singleton struct {
	Coin       chia.Coin
	LauncherID chia.Bytes32
	// InnerPuzzleHash is the hash of the inner puzzle that owns the coin.
	InnerPuzzleHash chia.Bytes32
	Lineage         LineageProof
}

// Launched is what Launch returns.
type Launched struct {
	// Conditions are for the spend of the parent coin: they create the
	// launcher and assert its announcement, so the launcher cannot be
	// spent to a different puzzle.
	Conditions    []conditions.Condition
	LauncherSpend chia.CoinSpend
	// Singleton is the eve coin that the launcher spend creates.
	Singleton Singleton
}

// Launch creates the singleton whose launcher is a child of parent, with
// an odd amount and owned by the inner puzzle hashing to innerPuzzleHash.
// Metadata goes in the launcher's solution, where wallets look for an
// NFT's or DID's details; nil leaves it empty. The parent's spend must
// output the returned conditions, and the bundle must include the
// launcher spend.
func Launch(parent chia.Coin, innerPuzzleHash chia.Bytes32, amount uint64, metadata chia.Program) (Launched, error) {
	if amount%2 == 0 {
		return Launched{}, errors.New("singleton: the amount must be odd")
	}
	if metadata == nil {
		metadata = chia.Nil
	}
	launcher := chia.Coin{ParentCoinInfo: parent.ID(), PuzzleHash: puzzles.SingletonLauncherHash, Amount: amount}
	launcherID := launcher.ID()
	full := PuzzleHash(launcherID, innerPuzzleHash)
	solution := chia.List(chia.Atom(full[:]), chia.Uint(amount), metadata)
	announced := solution.TreeHash()
	return Launched{
		Conditions: []conditions.Condition{
			conditions.CreateCoin(puzzles.SingletonLauncherHash, amount),
			conditions.AssertCoinAnnouncement(conditions.CoinAnnouncementID(launcherID, announced[:])),
		},
		LauncherSpend: chia.NewCoinSpend(launcher, puzzles.SingletonLauncher, solution),
		Singleton: Singleton{
			Coin:            chia.Coin{ParentCoinInfo: launcherID, PuzzleHash: full, Amount: amount},
			LauncherID:      launcherID,
			InnerPuzzleHash: innerPuzzleHash,
			Lineage:         LineageProof{ParentParentCoinInfo: parent.ID(), ParentAmount: amount},
		},
	}, nil
}

// Spend spends s with its inner puzzle and solution. The inner puzzle
// must output exactly one CREATE_COIN with an odd amount: to the next
// inner puzzle hash, which the singleton wraps, or with MeltAmount to
// melt it. The result still needs signatures.
func Spend(s Singleton, inner, innerSolution chia.Program) (chia.CoinSpend, error) {
	if inner.TreeHash() != s.InnerPuzzleHash {
		return chia.CoinSpend{}, fmt.Errorf("singleton: coin %s: inner puzzle does not match its hash", s.Coin.ID())
	}
	if PuzzleHash(s.LauncherID, s.InnerPuzzleHash) != s.Coin.PuzzleHash {
		return chia.CoinSpend{}, fmt.Errorf("singleton: coin %s is not singleton %s with this inner puzzle", s.Coin.ID(), s.LauncherID)
	}
	solution := chia.List(s.Lineage.Program(), chia.Uint(s.Coin.Amount), innerSolution)
	return chia.NewCoinSpend(s.Coin, Puzzle(s.LauncherID, inner), solution), nil
}

// Melt is the condition with which an inner puzzle destroys its singleton.
func Melt() conditions.Condition {
	return conditions.New(conditions.CreateCoinOp, chia.Nil, chia.Int(MeltAmount))
}

// ErrMelted is Next's answer for a spend that destroyed the singleton.
var ErrMelted = errors.New("singleton: melted")

// Next is the singleton coin that spend, of a singleton coin or of its
// launcher, creates. A launcher's spend reveals only the eve coin's full
// puzzle hash, so for one Next needs the eve inner puzzle hash; for other
// spends innerPuzzleHash is ignored and may be zero.
func Next(spend chia.CoinSpend, innerPuzzleHash chia.Bytes32) (Singleton, error) {
	if spend.Coin.PuzzleHash == puzzles.SingletonLauncherHash {
		return fromLauncher(spend, innerPuzzleHash)
	}
	launcherID, inner, ok := Parse(spend.PuzzleReveal)
	if !ok {
		return Singleton{}, errors.New("singleton: the spend is not of a singleton")
	}
	items, ok := spend.Solution.ListItems()
	if !ok || len(items) != 3 {
		return Singleton{}, errors.New("singleton: the spend's solution is not a singleton solution")
	}
	out, _, err := inner.Run(items[2], 0)
	if err != nil {
		return Singleton{}, fmt.Errorf("singleton: running the inner puzzle: %w", err)
	}
	conds, err := conditions.Parse(out)
	if err != nil {
		return Singleton{}, err
	}
	var next *Singleton
	for _, c := range conds {
		if c.Opcode != conditions.CreateCoinOp || len(c.Args) < 2 {
			continue
		}
		if b, ok := c.Args[1].AtomBytes(); ok && len(b) == 1 && b[0] == 0x8f {
			return Singleton{}, ErrMelted
		}
		cc, ok := c.AsCreateCoin()
		if !ok || cc.Amount%2 == 0 {
			continue
		}
		if next != nil {
			return Singleton{}, errors.New("singleton: the spend creates more than one odd coin")
		}
		innerPH := inner.TreeHash()
		s := Singleton{
			Coin:            chia.Coin{ParentCoinInfo: spend.Coin.ID(), PuzzleHash: PuzzleHash(launcherID, cc.PuzzleHash), Amount: cc.Amount},
			LauncherID:      launcherID,
			InnerPuzzleHash: cc.PuzzleHash,
			Lineage: LineageProof{
				ParentParentCoinInfo:  spend.Coin.ParentCoinInfo,
				ParentInnerPuzzleHash: &innerPH,
				ParentAmount:          spend.Coin.Amount,
			},
		}
		next = &s
	}
	if next == nil {
		return Singleton{}, errors.New("singleton: the spend creates no odd coin")
	}
	return *next, nil
}

func fromLauncher(spend chia.CoinSpend, innerPuzzleHash chia.Bytes32) (Singleton, error) {
	if !spend.PuzzleReveal.Equal(puzzles.SingletonLauncher) {
		return Singleton{}, errors.New("singleton: not a launcher spend")
	}
	items, ok := spend.Solution.ListItems()
	if !ok || len(items) < 2 {
		return Singleton{}, errors.New("singleton: the launcher's solution is malformed")
	}
	full, ok1 := items[0].AsBytes32()
	amount, ok2 := items[1].AsUint64()
	if !ok1 || !ok2 || amount%2 == 0 || amount != spend.Coin.Amount {
		return Singleton{}, errors.New("singleton: the launcher's solution is malformed")
	}
	launcherID := spend.Coin.ID()
	if PuzzleHash(launcherID, innerPuzzleHash) != full {
		return Singleton{}, errors.New("singleton: the launcher created a singleton with a different inner puzzle hash")
	}
	return Singleton{
		Coin:            chia.Coin{ParentCoinInfo: launcherID, PuzzleHash: full, Amount: amount},
		LauncherID:      launcherID,
		InnerPuzzleHash: innerPuzzleHash,
		Lineage:         LineageProof{ParentParentCoinInfo: spend.Coin.ParentCoinInfo, ParentAmount: spend.Coin.Amount},
	}, nil
}

// P2Puzzle is the p2_singleton puzzle: coins it locks can be spent only
// together with a spend of the singleton launcherID.
func P2Puzzle(launcherID chia.Bytes32) chia.Program {
	return puzzles.P2Singleton.Curry(chia.Atom(puzzles.SingletonHash[:]), chia.Atom(launcherID[:]), chia.Atom(puzzles.SingletonLauncherHash[:]))
}

// P2PuzzleHash is the puzzle hash of P2Puzzle(launcherID), the address
// to pay the singleton at.
func P2PuzzleHash(launcherID chia.Bytes32) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.P2SingletonHash, chia.TreeHashAtom(puzzles.SingletonHash[:]),
		chia.TreeHashAtom(launcherID[:]), chia.TreeHashAtom(puzzles.SingletonLauncherHash[:]))
}

// ClaimP2 spends coin, locked by P2Puzzle(s.LauncherID), into a spend of s
// in the same bundle. The singleton's inner puzzle must output the
// returned conditions, and then decides where the claimed mojos go: its
// CREATE_COINs may spend them, since the claim adds them to the bundle.
func ClaimP2(s Singleton, coin chia.Coin) (chia.CoinSpend, []conditions.Condition) {
	id := coin.ID()
	h := sha256.Sum256(append(id[:], '$'))
	spend := chia.NewCoinSpend(coin, P2Puzzle(s.LauncherID),
		chia.List(chia.Atom(s.InnerPuzzleHash[:]), chia.Atom(id[:])))
	return spend, []conditions.Condition{
		conditions.CreatePuzzleAnnouncement(id[:]),
		conditions.AssertCoinAnnouncement(h),
	}
}
