package wallet

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/sign"
)

// Holder is what Explain asks about the wallet: *Keys answers.
type Holder interface {
	// Owns reports whether ph is one of the wallet's puzzle hashes.
	Owns(ph chia.Bytes32) bool
	// HasKey reports whether a signature by pk is the wallet's.
	HasKey(pk bls.PublicKey) bool
}

// Change is a change in an asset: mojos of XCH or a CAT, or one NFT, DID
// or other singleton (+1 or -1).
type Change struct {
	Asset  Asset
	Amount int64
}

func (c Change) String() string { return fmt.Sprintf("%+d %s", c.Amount, c.Asset) }

// Signature is a signature the bundle needs, and whether it is the
// wallet's to give.
type Signature struct {
	sign.Required
	Mine bool
}

// Explanation is what a spend bundle does, from a wallet's point of view.
type Explanation struct {
	// Spent are the coins the bundle spends, and Created the coins it
	// creates, leaving out ephemeral coins, which it both creates and
	// spends.
	Spent, Created []CoinInfo
	Ephemeral      []chia.Coin
	// Changes are the net changes to what the wallet owns, by asset,
	// XCH first. Coins locked in a clawback count for neither party:
	// look for them in Created (CoinInfo.Clawback).
	Changes []Change
	// Fee is the mojos spent minus the mojos created, which go to the
	// farmer; negative for a bundle that is not valid alone (or that
	// mints mojos, which is never valid).
	Fee int64
	// Supply is the change in each CAT's supply, the mojos of it created
	// minus those spent: issuances and melts.
	Supply []Change
	// Signatures are the signatures the bundle needs.
	Signatures []Signature
	// Unmatched are the assertions of announcements and concurrent spends
	// that no spend in the bundle satisfies: the bundle is valid only
	// with spends outside it, as half an offer is. Messages are not
	// checked.
	Unmatched []conditions.Condition
}

// Mine reports whether every signature the bundle needs is the wallet's.
func (e Explanation) Mine() bool {
	for _, s := range e.Signatures {
		if !s.Mine {
			return false
		}
	}
	return true
}

// Explain runs a bundle's spends and tells what they do to the wallet
// holder: what each coin spent and created is, the net change to the
// wallet's assets, the fee, CAT issuances and melts, the signatures
// needed, and what the bundle depends on outside itself. Use it before
// signing a bundle that someone else built.
//
// A spend of a coin whose parent is zero is an offer's request for
// payment, not a real coin: Explain leaves it, and what it creates, out.
func Explain(spends []chia.CoinSpend, h Holder, net network.Network) (Explanation, error) {
	var e Explanation
	spent := map[chia.Bytes32]bool{}
	spentPH := map[chia.Bytes32]bool{}
	announced := map[chia.Bytes32]bool{}
	var asserted []conditions.Condition
	var created []CoinInfo
	var real []chia.CoinSpend

	for _, cs := range spends {
		if cs.Coin.ParentCoinInfo == (chia.Bytes32{}) {
			continue
		}
		real = append(real, cs)
		id := cs.Coin.ID()
		spent[id] = true
		spentPH[cs.Coin.PuzzleHash] = true
		e.Spent = append(e.Spent, Identify(cs))
		e.Fee += int64(cs.Coin.Amount)

		out, _, err := cs.Conditions()
		if err != nil {
			return Explanation{}, fmt.Errorf("wallet: running the puzzle of coin %s: %w", id, err)
		}
		conds, err := conditions.Parse(out)
		if err != nil {
			return Explanation{}, fmt.Errorf("wallet: coin %s: %w", id, err)
		}
		for _, c := range conds {
			switch c.Opcode {
			case conditions.CreateCoinOp:
				cc, ok := c.AsCreateCoin()
				if !ok {
					continue // the TAIL's magic CREATE_COIN, or malformed
				}
				coin := chia.Coin{ParentCoinInfo: id, PuzzleHash: cc.PuzzleHash, Amount: cc.Amount}
				info, err := Classify(cs, coin)
				if err != nil {
					return Explanation{}, err
				}
				created = append(created, info)
				e.Fee -= int64(cc.Amount)
			case conditions.CreateCoinAnnouncementOp, conditions.CreatePuzzleAnnouncementOp:
				if len(c.Args) == 0 {
					continue
				}
				msg, _ := c.Args[0].AtomBytes()
				if c.Opcode == conditions.CreateCoinAnnouncementOp {
					announced[conditions.CoinAnnouncementID(id, msg)] = true
				} else {
					announced[conditions.PuzzleAnnouncementID(cs.Coin.PuzzleHash, msg)] = true
				}
			case conditions.AssertCoinAnnouncementOp, conditions.AssertPuzzleAnnouncementOp,
				conditions.AssertConcurrentSpendOp, conditions.AssertConcurrentPuzzleOp:
				asserted = append(asserted, c)
			}
		}
	}

	for _, c := range asserted {
		var arg chia.Bytes32
		if len(c.Args) > 0 {
			arg, _ = c.Args[0].AsBytes32()
		}
		var ok bool
		switch c.Opcode {
		case conditions.AssertCoinAnnouncementOp, conditions.AssertPuzzleAnnouncementOp:
			ok = announced[arg]
		case conditions.AssertConcurrentSpendOp:
			ok = spent[arg]
		case conditions.AssertConcurrentPuzzleOp:
			ok = spentPH[arg]
		}
		if !ok {
			e.Unmatched = append(e.Unmatched, c)
		}
	}

	// leave out ephemeral coins
	createdIDs := map[chia.Bytes32]bool{}
	for _, info := range created {
		id := info.Coin.ID()
		createdIDs[id] = true
		if spent[id] {
			e.Ephemeral = append(e.Ephemeral, info.Coin)
		} else {
			e.Created = append(e.Created, info)
		}
	}
	e.Spent = slices.DeleteFunc(e.Spent, func(info CoinInfo) bool { return createdIDs[info.Coin.ID()] })

	changes, supply := map[Asset]int64{}, map[Asset]int64{}
	count := func(info CoinInfo, sign int64) {
		amount := int64(info.Coin.Amount)
		if info.Kind != KindXCH && info.Kind != KindCAT {
			amount = 1
		}
		if info.Kind == KindCAT {
			supply[info.Asset()] += sign * amount
		}
		if h != nil && info.Owner != (chia.Bytes32{}) && h.Owns(info.Owner) {
			changes[info.Asset()] += sign * amount
		}
	}
	for _, info := range e.Spent {
		count(info, -1)
	}
	for _, info := range e.Created {
		count(info, 1)
	}
	e.Changes, e.Supply = sorted(changes), sorted(supply)

	reqs, err := sign.RequiredSignatures(real, net)
	if err != nil {
		return Explanation{}, err
	}
	for _, r := range reqs {
		e.Signatures = append(e.Signatures, Signature{Required: r, Mine: h != nil && h.HasKey(r.PublicKey)})
	}
	return e, nil
}

// sorted is the nonzero changes, XCH first, then by kind and ID.
func sorted(m map[Asset]int64) []Change {
	var r []Change
	for a, n := range m {
		if n != 0 {
			r = append(r, Change{a, n})
		}
	}
	slices.SortFunc(r, func(a, b Change) int {
		if c := cmp.Compare(a.Asset.Kind, b.Asset.Kind); c != 0 {
			return c
		}
		return slices.Compare(a.Asset.ID[:], b.Asset.ID[:])
	})
	return r
}
