// Package did drives DID1 decentralized identifiers (CHIP-0004):
// singletons whose inner puzzle, did_innerpuz, holds the owner's p2
// puzzle, a list of DIDs that may recover it, and metadata.
//
// The DID inner puzzle runs the p2 puzzle and returns its conditions
// unchanged, so the p2 puzzle's odd CREATE_COIN names the next coin's
// whole DID inner puzzle hash; its first memo, by convention, is the
// next owner's p2 puzzle hash, which wallets find the DID by.
//
// The recovery list is kept and preserved, but recovery spends (mode 0)
// are not driven: the reference wallet no longer makes them.
package did

import (
	"errors"
	"fmt"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// DID is a DID coin with what spending it needs.
type DID struct {
	Coin       chia.Coin
	LauncherID chia.Bytes32
	// RecoveryListHash is the tree hash of the list of DIDs that may
	// recover this one, or nil for none.
	RecoveryListHash *chia.Bytes32
	// NumVerificationsRequired is how many of them a recovery needs.
	NumVerificationsRequired uint64
	Metadata                 chia.Program
	// P2PuzzleHash is the hash of the owner's puzzle.
	P2PuzzleHash chia.Bytes32
	Lineage      singleton.LineageProof
}

// RecoveryListHash is the hash a DID holds for a list of recovery DIDs:
// nil for an empty list, as the reference wallet curries it.
func RecoveryListHash(ids []chia.Bytes32) *chia.Bytes32 {
	if len(ids) == 0 {
		return nil
	}
	items := make([]chia.Program, len(ids))
	for i, id := range ids {
		items[i] = chia.Atom(id[:])
	}
	h := chia.List(items...).TreeHash()
	return &h
}

func optional(b *chia.Bytes32) chia.Program {
	if b == nil {
		return chia.Nil
	}
	return chia.Atom(b[:])
}

func (d DID) innerPuzzleHash(p2 chia.Bytes32) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.DIDInnerPuzzleHash, p2, optional(d.RecoveryListHash).TreeHash(),
		chia.Uint(d.NumVerificationsRequired).TreeHash(), singleton.Struct(d.LauncherID).TreeHash(), d.Metadata.TreeHash())
}

// InnerPuzzleHash is the hash of the singleton's inner puzzle, the DID
// inner puzzle around the owner's p2 puzzle.
func (d DID) InnerPuzzleHash() chia.Bytes32 { return d.innerPuzzleHash(d.P2PuzzleHash) }

// PuzzleHash is the DID's full puzzle hash for the p2 puzzle hash p2.
func (d DID) PuzzleHash(p2 chia.Bytes32) chia.Bytes32 {
	return singleton.PuzzleHash(d.LauncherID, d.innerPuzzleHash(p2))
}

func (d DID) innerPuzzle(p2 chia.Program) chia.Program {
	return puzzles.DIDInnerPuzzle.Curry(p2, optional(d.RecoveryListHash), chia.Uint(d.NumVerificationsRequired),
		singleton.Struct(d.LauncherID), d.Metadata)
}

// Puzzle is the DID's full puzzle around the p2 puzzle.
func (d DID) Puzzle(p2 chia.Program) chia.Program {
	return singleton.Puzzle(d.LauncherID, d.innerPuzzle(p2))
}

// Spend spends the DID with its owner's p2 puzzle and solution, in the
// mode that runs the p2 puzzle (1). The p2 puzzle must output one
// CREATE_COIN with an odd amount, whose puzzle hash is the next coin's
// DID inner puzzle hash, unless it melts the DID.
func Spend(d DID, p2, p2Solution chia.Program) (chia.CoinSpend, error) {
	if p2.TreeHash() != d.P2PuzzleHash {
		return chia.CoinSpend{}, fmt.Errorf("did: coin %s: p2 puzzle does not match its hash", d.Coin.ID())
	}
	s := singleton.Singleton{Coin: d.Coin, LauncherID: d.LauncherID, InnerPuzzleHash: d.InnerPuzzleHash(), Lineage: d.Lineage}
	return singleton.Spend(s, d.innerPuzzle(p2), chia.List(chia.Int(1), p2Solution))
}

// Field is a metadata entry. DID metadata is a list of (key . value)
// pairs of strings.
type Field struct{ Key, Value string }

// Metadata is DID metadata with the fields, in order.
func Metadata(fields ...Field) chia.Program {
	items := make([]chia.Program, len(fields))
	for i, f := range fields {
		items[i] = chia.Cons(chia.String(f.Key), chia.String(f.Value))
	}
	return chia.List(items...)
}

// ParseMetadata reads DID metadata as the reference wallet does: a list
// of (key . value) atoms with no key twice.
func ParseMetadata(p chia.Program) ([]Field, bool) {
	items, ok := p.ListItems()
	if !ok {
		return nil, false
	}
	seen := map[string]bool{}
	fields := make([]Field, len(items))
	for i, it := range items {
		k, v, ok := it.Pair()
		if !ok {
			return nil, false
		}
		kb, ok1 := k.AtomBytes()
		vb, ok2 := v.AtomBytes()
		if !ok1 || !ok2 || seen[string(kb)] {
			return nil, false
		}
		seen[string(kb)] = true
		fields[i] = Field{string(kb), string(vb)}
	}
	return fields, true
}

// Created is what Create returns.
type Created struct {
	// Conditions are for the spend of the parent coin: they create the
	// launcher and assert its announcement.
	Conditions []conditions.Condition
	// Spends spend the launcher and the eve coin, which reveals the DID's
	// inner puzzle; the eve spend needs the owner's signature.
	Spends []chia.CoinSpend
	DID    DID
}

// Create launches a DID of one mojo from parent, owned by the standard
// puzzle layer, with metadata and the DIDs in recoveryIDs, of which a
// recovery needs numRequired. The eve spend recreates the DID with the
// same inner puzzle, as the reference wallet does, so that wallets can
// read it from the eve spend. The bundle must also spend parent with the
// returned conditions.
func Create(owner standard.Layer, parent chia.Coin, metadata chia.Program, recoveryIDs []chia.Bytes32, numRequired uint64) (Created, error) {
	if numRequired > uint64(len(recoveryIDs)) {
		return Created{}, fmt.Errorf("did: %d verifications required of %d recovery DIDs", numRequired, len(recoveryIDs))
	}
	if metadata == nil {
		metadata = chia.Nil
	}
	launcherID := chia.Coin{ParentCoinInfo: parent.ID(), PuzzleHash: puzzles.SingletonLauncherHash, Amount: 1}.ID()
	eve := DID{LauncherID: launcherID, RecoveryListHash: RecoveryListHash(recoveryIDs), NumVerificationsRequired: numRequired,
		Metadata: metadata, P2PuzzleHash: owner.PuzzleHash()}
	l, err := singleton.Launch(parent, eve.InnerPuzzleHash(), 1, nil)
	if err != nil {
		return Created{}, err
	}
	eve.Coin, eve.Lineage = l.Singleton.Coin, l.Singleton.Lineage
	spend, next, err := Message(owner, eve)
	if err != nil {
		return Created{}, err
	}
	return Created{Conditions: l.Conditions, Spends: []chia.CoinSpend{l.LauncherSpend, spend}, DID: next}, nil
}

// recreate spends d, owned by the standard puzzle layer, to next (whose
// Coin and Lineage it fills in), hinted to next's owner, with the extra
// conditions.
func recreate(owner standard.Layer, d, next DID, extra []conditions.Condition) (chia.CoinSpend, DID, error) {
	inner := next.InnerPuzzleHash()
	conds := append([]conditions.Condition{conditions.CreateCoin(inner, d.Coin.Amount, next.P2PuzzleHash[:])}, extra...)
	spend, err := Spend(d, owner.Puzzle(), standard.Solution(conds...))
	if err != nil {
		return chia.CoinSpend{}, DID{}, err
	}
	parentInner := d.InnerPuzzleHash()
	next.Coin = chia.Coin{ParentCoinInfo: d.Coin.ID(), PuzzleHash: singleton.PuzzleHash(d.LauncherID, inner), Amount: d.Coin.Amount}
	next.Lineage = singleton.LineageProof{ParentParentCoinInfo: d.Coin.ParentCoinInfo, ParentInnerPuzzleHash: &parentInner, ParentAmount: d.Coin.Amount}
	return spend, next, nil
}

// Message spends the DID, which the standard puzzle layer owns and keeps,
// unchanged, to output the extra conditions: announcements or messages
// that other spends assert.
func Message(owner standard.Layer, d DID, extra ...conditions.Condition) (chia.CoinSpend, DID, error) {
	return recreate(owner, d, d, extra)
}

// ApproveNFTs is the DID's spend that lets NFTs be assigned to it: a
// puzzle announcement of each NFT's launcher ID, which the NFTs' transfer
// programs assert. The NFT spends name the DID's launcher ID and its
// inner puzzle hash before this spend (see nft.SetDID).
func ApproveNFTs(owner standard.Layer, d DID, launcherIDs ...chia.Bytes32) (chia.CoinSpend, DID, error) {
	extra := make([]conditions.Condition, len(launcherIDs))
	for i, id := range launcherIDs {
		extra[i] = conditions.CreatePuzzleAnnouncement(id[:])
	}
	return Message(owner, d, extra...)
}

// Transfer sends the DID to the p2 puzzle hash to, keeping its metadata
// and recovery list. Extra conditions go in the spend.
func Transfer(owner standard.Layer, d DID, to chia.Bytes32, extra ...conditions.Condition) (chia.CoinSpend, DID, error) {
	next := d
	next.P2PuzzleHash = to
	return recreate(owner, d, next, extra)
}

// UpdateMetadata replaces the DID's metadata. The spend that changes it
// reveals only the next coin's puzzle hash, so, as the reference wallet
// does, a second spend spends the new coin unchanged, which reveals the
// new metadata to wallets that follow the DID. It returns both spends and
// the DID after them.
func UpdateMetadata(owner standard.Layer, d DID, metadata chia.Program, extra ...conditions.Condition) ([]chia.CoinSpend, DID, error) {
	if metadata == nil {
		metadata = chia.Nil
	}
	next := d
	next.Metadata = metadata
	first, next, err := recreate(owner, d, next, extra)
	if err != nil {
		return nil, DID{}, err
	}
	second, next, err := Message(owner, next)
	if err != nil {
		return nil, DID{}, err
	}
	return []chia.CoinSpend{first, second}, next, nil
}

// Parse reads a DID's full puzzle, returning the DID's fields (all but
// Coin and Lineage) and the p2 puzzle.
func Parse(puzzle chia.Program) (DID, chia.Program, bool) {
	launcherID, inner, ok := singleton.Parse(puzzle)
	if !ok {
		return DID{}, nil, false
	}
	mod, args, ok := inner.Uncurry()
	if !ok || len(args) != 5 || mod.TreeHash() != puzzles.DIDInnerPuzzleHash || !args[3].Equal(singleton.Struct(launcherID)) {
		return DID{}, nil, false
	}
	d := DID{LauncherID: launcherID, Metadata: args[4], P2PuzzleHash: args[0].TreeHash()}
	if !args[1].IsNil() {
		h, ok := args[1].AsBytes32()
		if !ok {
			return DID{}, nil, false
		}
		d.RecoveryListHash = &h
	}
	if d.NumVerificationsRequired, ok = args[2].AsUint64(); !ok {
		return DID{}, nil, false
	}
	return d, args[0], true
}

// Next is the DID coin that spend, of a DID coin in the mode that runs
// the p2 puzzle, creates. It takes the next owner from the CREATE_COIN's
// first memo and assumes the metadata and recovery list are unchanged; a
// spend that changes them is read from the next coin's own spend, as
// UpdateMetadata provides.
func Next(spend chia.CoinSpend) (DID, error) {
	d, p2, ok := Parse(spend.PuzzleReveal)
	if !ok {
		return DID{}, fmt.Errorf("did: coin %s is not a DID", spend.Coin.ID())
	}
	sol, ok := spend.Solution.ListItems()
	if !ok || len(sol) != 3 {
		return DID{}, errors.New("did: bad singleton solution")
	}
	inner, ok := sol[2].ListItems()
	if !ok || len(inner) < 2 {
		return DID{}, errors.New("did: bad inner solution")
	}
	if inner[0].IsNil() {
		return DID{}, fmt.Errorf("did: coin %s is spent in recovery mode", spend.Coin.ID())
	}
	out, _, err := p2.Run(inner[1], 11_000_000_000)
	if err != nil {
		return DID{}, fmt.Errorf("did: running the p2 puzzle: %w", err)
	}
	conds, err := conditions.Parse(out)
	if err != nil {
		return DID{}, err
	}
	for _, c := range conds {
		cc, ok := c.AsCreateCoin()
		if !ok || cc.Amount%2 == 0 {
			continue
		}
		next := d
		if len(cc.Memos) > 0 && len(cc.Memos[0]) == 32 {
			copy(next.P2PuzzleHash[:], cc.Memos[0])
		}
		if next.InnerPuzzleHash() != cc.PuzzleHash {
			return DID{}, fmt.Errorf("did: coin %s's spend changes more than the owner; the next coin's spend reveals it", spend.Coin.ID())
		}
		parentInner := d.InnerPuzzleHash()
		next.Coin = chia.Coin{ParentCoinInfo: spend.Coin.ID(), PuzzleHash: singleton.PuzzleHash(d.LauncherID, cc.PuzzleHash), Amount: cc.Amount}
		next.Lineage = singleton.LineageProof{ParentParentCoinInfo: spend.Coin.ParentCoinInfo, ParentInnerPuzzleHash: &parentInner, ParentAmount: spend.Coin.Amount}
		return next, nil
	}
	return DID{}, fmt.Errorf("did: coin %s's spend melts the DID", spend.Coin.ID())
}

// FromParentSpend is the DID coin, created by parent's spend, as a wallet
// finds it: by hint, then fetching the parent's spend.
func FromParentSpend(parent chia.CoinSpend, coin chia.Coin) (DID, error) {
	if parent.Coin.PuzzleHash == puzzles.SingletonLauncherHash {
		return DID{}, errors.New("did: the coin is an eve coin, whose launcher reveals only its puzzle hash")
	}
	d, err := Next(parent)
	if err != nil {
		return DID{}, err
	}
	if d.Coin != coin {
		return DID{}, fmt.Errorf("did: coin %s is not the DID that its parent's spend creates", coin.ID())
	}
	return d, nil
}
