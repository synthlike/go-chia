// Package nft drives NFT1 coins: singletons whose inner puzzle is the NFT
// state layer, which holds the metadata, usually around the ownership
// layer, which holds the owner and the royalty transfer program, around
// the owner's p2 puzzle.
//
// An NFT's owner is its p2 puzzle, such as a standard wallet puzzle. The
// ownership layer's owner field names a DID, which SetDID changes with
// the DID's approval (see the did package). Mint mints NFTs without one.
package nft

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// The NFT layers' magic conditions, which the layers consume.
const (
	// TransferOp changes the owner and states the trade prices for
	// royalties: (-10 new_owner trade_prices new_owner_inner_puzzle_hash).
	TransferOp conditions.Opcode = -10
	// UpdateMetadataOp runs the metadata updater:
	// (-24 updater_puzzle updater_solution).
	UpdateMetadataOp conditions.Opcode = -24
)

// MaxRoyaltyBasisPoints is 100%.
const MaxRoyaltyBasisPoints = 10000

// Royalty is where the royalty transfer program sends royalties, and how
// much of each trade price, in basis points (hundredths of a percent).
type Royalty struct {
	PuzzleHash  chia.Bytes32
	BasisPoints uint16
}

// Amount is the royalty on a trade price, as the transfer program
// computes it.
func (r Royalty) Amount(price uint64) uint64 {
	v := new(big.Int).Mul(new(big.Int).SetUint64(price), big.NewInt(int64(r.BasisPoints)))
	return v.Div(v, big.NewInt(10000)).Uint64()
}

// Ownership is an NFT's ownership layer with the royalty transfer program.
type Ownership struct {
	// Owner is the DID that owns the NFT, or nil.
	Owner   *chia.Bytes32
	Royalty Royalty
}

// NFT is an NFT coin with what spending it needs.
type NFT struct {
	Coin       chia.Coin
	LauncherID chia.Bytes32
	Metadata   chia.Program
	// MetadataUpdaterHash is the hash of the puzzle that may change the
	// metadata: usually puzzles.NFTMetadataUpdaterHash.
	MetadataUpdaterHash chia.Bytes32
	// Ownership is nil for an NFT without the ownership layer, which has
	// no royalties.
	Ownership *Ownership
	// P2PuzzleHash is the hash of the owner's puzzle.
	P2PuzzleHash chia.Bytes32
	Lineage      singleton.LineageProof
}

func ownerHash(owner *chia.Bytes32) chia.Bytes32 {
	if owner == nil {
		return chia.TreeHashAtom(nil)
	}
	return chia.TreeHashAtom(owner[:])
}

func ownerProgram(owner *chia.Bytes32) chia.Program {
	if owner == nil {
		return chia.Nil
	}
	return chia.Atom(owner[:])
}

// TransferProgram is the royalty transfer program for an NFT.
func TransferProgram(launcherID chia.Bytes32, r Royalty) chia.Program {
	return puzzles.NFTRoyaltyTransferProgram.Curry(singleton.Struct(launcherID), chia.Atom(r.PuzzleHash[:]), chia.Uint(uint64(r.BasisPoints)))
}

func transferProgramHash(launcherID chia.Bytes32, r Royalty) chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.NFTRoyaltyTransferProgramHash, singleton.Struct(launcherID).TreeHash(),
		chia.TreeHashAtom(r.PuzzleHash[:]), chia.Uint(uint64(r.BasisPoints)).TreeHash())
}

// innerPuzzleHash is the hash of the singleton's inner puzzle, the state
// layer, for the p2 puzzle hash p2.
func (n NFT) innerPuzzleHash(p2 chia.Bytes32) chia.Bytes32 {
	inner := p2
	if o := n.Ownership; o != nil {
		inner = chia.CurryTreeHash(puzzles.NFTOwnershipLayerHash, chia.TreeHashAtom(puzzles.NFTOwnershipLayerHash[:]),
			ownerHash(o.Owner), transferProgramHash(n.LauncherID, o.Royalty), p2)
	}
	return chia.CurryTreeHash(puzzles.NFTStateLayerHash, chia.TreeHashAtom(puzzles.NFTStateLayerHash[:]),
		n.Metadata.TreeHash(), chia.TreeHashAtom(n.MetadataUpdaterHash[:]), inner)
}

// InnerPuzzleHash is the hash of the singleton's inner puzzle: the state
// layer and what it wraps.
func (n NFT) InnerPuzzleHash() chia.Bytes32 { return n.innerPuzzleHash(n.P2PuzzleHash) }

// PuzzleHash is the NFT's full puzzle hash for the p2 puzzle hash p2: the
// puzzle hash of the coin the NFT would be if p2 owned it.
func (n NFT) PuzzleHash(p2 chia.Bytes32) chia.Bytes32 {
	return singleton.PuzzleHash(n.LauncherID, n.innerPuzzleHash(p2))
}

// innerPuzzle is the singleton's inner puzzle around p2.
func (n NFT) innerPuzzle(p2 chia.Program) chia.Program {
	inner := p2
	if o := n.Ownership; o != nil {
		inner = puzzles.NFTOwnershipLayer.Curry(chia.Atom(puzzles.NFTOwnershipLayerHash[:]), ownerProgram(o.Owner),
			TransferProgram(n.LauncherID, o.Royalty), p2)
	}
	return puzzles.NFTStateLayer.Curry(chia.Atom(puzzles.NFTStateLayerHash[:]), n.Metadata,
		chia.Atom(n.MetadataUpdaterHash[:]), inner)
}

// Puzzle is the NFT's full puzzle around the p2 puzzle.
func (n NFT) Puzzle(p2 chia.Program) chia.Program {
	return singleton.Puzzle(n.LauncherID, n.innerPuzzle(p2))
}

func (n NFT) singleton() singleton.Singleton {
	return singleton.Singleton{Coin: n.Coin, LauncherID: n.LauncherID, InnerPuzzleHash: n.InnerPuzzleHash(), Lineage: n.Lineage}
}

// Spend spends the NFT with its owner's p2 puzzle and solution. The p2
// puzzle must output one CREATE_COIN with an odd amount, for the next
// owner, whose puzzle hash the layers wrap.
func Spend(n NFT, p2, p2Solution chia.Program) (chia.CoinSpend, error) {
	if p2.TreeHash() != n.P2PuzzleHash {
		return chia.CoinSpend{}, fmt.Errorf("nft: coin %s: p2 puzzle does not match its hash", n.Coin.ID())
	}
	sol := chia.List(p2Solution) // the ownership layer's
	if n.Ownership != nil {
		sol = chia.List(sol) // the state layer's
	}
	return singleton.Spend(n.singleton(), n.innerPuzzle(p2), sol)
}

// TradePrice is a price an NFT trades at, paid to a settlement puzzle hash
// (the offer's, for XCH, or a CAT's wrapping of it).
type TradePrice struct {
	Amount     uint64
	PuzzleHash chia.Bytes32
}

// TransferCondition is the ownership layer's magic condition. It sets the
// new owner (a DID, or nil) and lists the trade prices the NFT is sold
// at, each of which the royalty transfer program requires a royalty for.
// A new DID owner also needs that DID's inner puzzle hash.
func TransferCondition(newOwner *chia.Bytes32, prices []TradePrice, newOwnerInnerPuzzleHash *chia.Bytes32) conditions.Condition {
	tp := make([]chia.Program, len(prices))
	for i, p := range prices {
		tp[i] = chia.List(chia.Uint(p.Amount), chia.Atom(p.PuzzleHash[:]))
	}
	return conditions.New(TransferOp, ownerProgram(newOwner), chia.List(tp...), ownerProgram(newOwnerInnerPuzzleHash))
}

// Metadata keys the default updater can add URIs to.
const (
	DataURI    = "u"
	MetaURI    = "mu"
	LicenseURI = "lu"
)

// UpdateMetadataCondition is the state layer's magic condition with the
// default updater: it puts uri first in the list under key (DataURI,
// MetaURI or LicenseURI).
func UpdateMetadataCondition(key, uri string) conditions.Condition {
	return conditions.New(UpdateMetadataOp, puzzles.NFTMetadataUpdater, chia.Cons(chia.String(key), chia.String(uri)))
}

// Minted is what Mint returns.
type Minted struct {
	// Conditions are for the spend of the parent coin: they create the
	// launcher and assert its announcement.
	Conditions []conditions.Condition
	// Spends spend the launcher and the eve coin, which sends the NFT to
	// its first owner. They need the minter's signature.
	Spends []chia.CoinSpend
	// NFT is the new NFT, owned by the target.
	NFT NFT
}

// Mint creates an NFT, launched from parent, with the default metadata
// updater and owned at first by target. With a royalty it has the
// ownership layer, with no DID owner, and the royalty transfer program;
// without one it has no ownership layer. The minter's standard puzzle owns
// the eve coin, whose spend sends the NFT to target; the bundle must also
// spend parent with the returned conditions.
func Mint(minter standard.Layer, parent chia.Coin, metadata chia.Program, royalty *Royalty, target chia.Bytes32) (Minted, error) {
	if royalty != nil && royalty.BasisPoints > MaxRoyaltyBasisPoints {
		return Minted{}, fmt.Errorf("nft: royalty of %d basis points is over 100%%", royalty.BasisPoints)
	}
	if metadata == nil {
		metadata = chia.Nil
	}
	launcherID := chia.Coin{ParentCoinInfo: parent.ID(), PuzzleHash: puzzles.SingletonLauncherHash, Amount: 1}.ID()
	eve := NFT{LauncherID: launcherID, Metadata: metadata, MetadataUpdaterHash: puzzles.NFTMetadataUpdaterHash, P2PuzzleHash: minter.PuzzleHash()}
	if royalty != nil {
		eve.Ownership = &Ownership{Royalty: *royalty}
	}
	l, err := singleton.Launch(parent, eve.InnerPuzzleHash(), 1, nil)
	if err != nil {
		return Minted{}, err
	}
	eve.Coin, eve.Lineage = l.Singleton.Coin, l.Singleton.Lineage
	spend, next, err := Transfer(minter, eve, target)
	if err != nil {
		return Minted{}, err
	}
	return Minted{Conditions: l.Conditions, Spends: []chia.CoinSpend{l.LauncherSpend, spend}, NFT: next}, nil
}

// Transfer sends the NFT, owned by the standard puzzle layer, to the
// puzzle hash to, hinted to it. The new owner has no DID. Extra
// conditions go in the spend, such as an announcement for a fee coin. It
// returns the spend, which needs the layer's signature, and the NFT it
// creates.
func Transfer(owner standard.Layer, n NFT, to chia.Bytes32, extra ...conditions.Condition) (chia.CoinSpend, NFT, error) {
	conds := []conditions.Condition{conditions.CreateCoin(to, n.Coin.Amount, to[:])}
	if n.Ownership != nil {
		conds = append(conds, TransferCondition(nil, nil, nil))
	}
	spend, err := Spend(n, owner.Puzzle(), standard.Solution(append(conds, extra...)...))
	if err != nil {
		return chia.CoinSpend{}, NFT{}, err
	}
	next, err := Next(spend)
	return spend, next, err
}

// SetDID assigns the NFT, which the standard puzzle layer owns and keeps,
// to the DID with launcher ID didID, or removes its DID with didID nil.
// The NFT must have the ownership layer. Assigning needs the DID's
// approval in the same bundle (did.ApproveNFTs), and didInnerPuzzleHash
// is the inner puzzle hash of the DID coin that approves, before its
// spend. It returns the spend, which needs the layer's signature, and
// the NFT it creates.
func SetDID(owner standard.Layer, n NFT, didID, didInnerPuzzleHash *chia.Bytes32, extra ...conditions.Condition) (chia.CoinSpend, NFT, error) {
	if n.Ownership == nil {
		return chia.CoinSpend{}, NFT{}, errors.New("nft: the NFT has no ownership layer")
	}
	if didID != nil && didInnerPuzzleHash == nil {
		return chia.CoinSpend{}, NFT{}, errors.New("nft: assigning a DID needs its inner puzzle hash")
	}
	if didID == nil {
		didInnerPuzzleHash = nil
	}
	ph := owner.PuzzleHash()
	conds := append([]conditions.Condition{conditions.CreateCoin(ph, n.Coin.Amount, ph[:]), TransferCondition(didID, nil, didInnerPuzzleHash)}, extra...)
	spend, err := Spend(n, owner.Puzzle(), standard.Solution(conds...))
	if err != nil {
		return chia.CoinSpend{}, NFT{}, err
	}
	next, err := Next(spend)
	return spend, next, err
}

// UpdateMetadata adds uri under key (DataURI, MetaURI or LicenseURI) to
// the metadata of the NFT, which the standard puzzle layer owns and keeps.
// It returns the spend, which needs the layer's signature, and the NFT
// it creates.
func UpdateMetadata(owner standard.Layer, n NFT, key, uri string, extra ...conditions.Condition) (chia.CoinSpend, NFT, error) {
	if n.MetadataUpdaterHash != puzzles.NFTMetadataUpdaterHash {
		return chia.CoinSpend{}, NFT{}, errors.New("nft: the NFT does not use the default metadata updater")
	}
	ph := owner.PuzzleHash()
	conds := append([]conditions.Condition{conditions.CreateCoin(ph, n.Coin.Amount, ph[:]), UpdateMetadataCondition(key, uri)}, extra...)
	spend, err := Spend(n, owner.Puzzle(), standard.Solution(conds...))
	if err != nil {
		return chia.CoinSpend{}, NFT{}, err
	}
	next, err := Next(spend)
	return spend, next, err
}

// Parse reads an NFT's full puzzle. It recognizes the state layer, with
// or without the ownership layer and the royalty transfer program, and
// returns the NFT's fields (all but Coin and Lineage) and the p2 puzzle.
func Parse(puzzle chia.Program) (NFT, chia.Program, bool) {
	launcherID, inner, ok := singleton.Parse(puzzle)
	if !ok {
		return NFT{}, nil, false
	}
	mod, args, ok := inner.Uncurry()
	if !ok || len(args) != 4 || mod.TreeHash() != puzzles.NFTStateLayerHash {
		return NFT{}, nil, false
	}
	if modHash, ok := args[0].AsBytes32(); !ok || modHash != puzzles.NFTStateLayerHash {
		return NFT{}, nil, false
	}
	n := NFT{LauncherID: launcherID, Metadata: args[1]}
	if n.MetadataUpdaterHash, ok = args[2].AsBytes32(); !ok {
		return NFT{}, nil, false
	}
	p2 := args[3]
	if mod, args, ok := p2.Uncurry(); ok && len(args) == 4 && mod.TreeHash() == puzzles.NFTOwnershipLayerHash {
		if ownModHash, ok := args[0].AsBytes32(); !ok || ownModHash != puzzles.NFTOwnershipLayerHash {
			return NFT{}, nil, false
		}
		o := &Ownership{}
		if !args[1].IsNil() {
			owner, ok := args[1].AsBytes32()
			if !ok {
				return NFT{}, nil, false
			}
			o.Owner = &owner
		}
		tmod, targs, ok := args[2].Uncurry()
		if !ok || len(targs) != 3 || tmod.TreeHash() != puzzles.NFTRoyaltyTransferProgramHash || !targs[0].Equal(singleton.Struct(launcherID)) {
			return NFT{}, nil, false
		}
		ph, ok1 := targs[1].AsBytes32()
		bps, ok2 := targs[2].AsUint64()
		if !ok1 || !ok2 || bps > MaxRoyaltyBasisPoints {
			return NFT{}, nil, false
		}
		o.Royalty = Royalty{PuzzleHash: ph, BasisPoints: uint16(bps)}
		n.Ownership = o
		p2 = args[3]
	}
	n.P2PuzzleHash = p2.TreeHash()
	return n, p2, true
}

// Next is the NFT coin that spend, of an NFT coin, creates: with the next
// owner's p2 puzzle hash, the metadata after any update, and the owner
// after any transfer condition.
func Next(spend chia.CoinSpend) (NFT, error) {
	n, p2, ok := Parse(spend.PuzzleReveal)
	if !ok {
		return NFT{}, fmt.Errorf("nft: coin %s is not an NFT", spend.Coin.ID())
	}
	// the singleton's solution is (lineage amount inner_solution); the
	// state layer's is (solution), and the ownership layer's is too
	sol, ok := spend.Solution.ListItems()
	if !ok || len(sol) != 3 {
		return NFT{}, errors.New("nft: bad singleton solution")
	}
	p2Sol, ok := only(sol[2])
	if ok && n.Ownership != nil {
		p2Sol, ok = only(p2Sol)
	}
	if !ok {
		return NFT{}, errors.New("nft: bad layer solution")
	}
	out, _, err := p2.Run(p2Sol, 11_000_000_000)
	if err != nil {
		return NFT{}, fmt.Errorf("nft: running the p2 puzzle: %w", err)
	}
	conds, ok := out.ListItems()
	if !ok {
		return NFT{}, errors.New("nft: the p2 puzzle's output is not a list")
	}
	next := n
	found := false
	for _, c := range conds {
		parts, ok := c.ListItems()
		if !ok || len(parts) < 2 {
			continue
		}
		op, ok := parts[0].AsBigInt()
		if !ok || !op.IsInt64() {
			continue
		}
		switch conditions.Opcode(op.Int64()) {
		case conditions.CreateCoinOp:
			if len(parts) < 3 || found {
				continue
			}
			amount, ok := parts[2].AsUint64()
			if !ok || amount%2 == 0 {
				continue
			}
			if next.P2PuzzleHash, ok = parts[1].AsBytes32(); !ok {
				return NFT{}, errors.New("nft: bad CREATE_COIN")
			}
			next.Coin = chia.Coin{ParentCoinInfo: spend.Coin.ID(), Amount: amount}
			found = true
		case UpdateMetadataOp:
			if len(parts) < 3 || parts[1].TreeHash() != next.MetadataUpdaterHash {
				continue // the state layer would fail
			}
			r, _, err := parts[1].Run(chia.List(next.Metadata, chia.Atom(next.MetadataUpdaterHash[:]), parts[2]), 11_000_000_000)
			if err != nil {
				return NFT{}, fmt.Errorf("nft: running the metadata updater: %w", err)
			}
			info := r.First()
			if next.MetadataUpdaterHash, ok = info.Rest().First().AsBytes32(); !ok {
				return NFT{}, errors.New("nft: bad metadata updater output")
			}
			next.Metadata = info.First()
		case TransferOp:
			if n.Ownership == nil {
				continue
			}
			o := *next.Ownership
			o.Owner = nil
			if !parts[1].IsNil() {
				owner, ok := parts[1].AsBytes32()
				if !ok {
					return NFT{}, errors.New("nft: bad new owner")
				}
				o.Owner = &owner
			}
			next.Ownership = &o
		}
	}
	if !found {
		return NFT{}, fmt.Errorf("nft: coin %s's spend melts or loses the NFT", spend.Coin.ID())
	}
	next.Coin.PuzzleHash = next.PuzzleHash(next.P2PuzzleHash)
	parentInner := n.innerPuzzleHash(n.P2PuzzleHash)
	next.Lineage = singleton.LineageProof{ParentParentCoinInfo: spend.Coin.ParentCoinInfo, ParentInnerPuzzleHash: &parentInner, ParentAmount: spend.Coin.Amount}
	return next, nil
}

// FromParentSpend is the NFT coin, created by parent's spend, as a wallet
// finds it: by hint, then fetching the parent's spend.
func FromParentSpend(parent chia.CoinSpend, coin chia.Coin) (NFT, error) {
	if parent.Coin.PuzzleHash == puzzles.SingletonLauncherHash {
		return NFT{}, errors.New("nft: the coin is an eve coin, whose launcher reveals only its puzzle hash")
	}
	n, err := Next(parent)
	if err != nil {
		return NFT{}, err
	}
	if n.Coin != coin {
		return NFT{}, fmt.Errorf("nft: coin %s is not the NFT that its parent's spend creates", coin.ID())
	}
	return n, nil
}

// only is the single item of a one-item list.
func only(p chia.Program) (chia.Program, bool) {
	items, ok := p.ListItems()
	if !ok || len(items) != 1 {
		return nil, false
	}
	return items[0], true
}
