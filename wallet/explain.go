package wallet

import (
	"cmp"
	"errors"
	"fmt"
	"math/big"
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
	// Unmatched are the conditions that only spends outside the bundle
	// can satisfy, as in half an offer: assertions of announcements,
	// concurrent spends and ephemeral coins that no spend in the bundle
	// satisfies, then messages sent that no spend receives and messages
	// received that no spend sends.
	Unmatched []conditions.Condition
	// TimeLocks are when the bundle may be included in a block: they
	// depend on the chain's height and time, and for each coin in
	// TimeLocks.Coins on its coin record. Check them against the chain
	// with TimeLocks.Check.
	TimeLocks TimeLocks
}

// ErrOutOfRange is the error, wrapped, when a total Explain reports, a
// change, the fee or a change in supply, does not fit in an int64. A coin
// may hold up to a uint64 of mojos, so two coins of a CAT can hold more
// than an int64.
var ErrOutOfRange = errors.New("wallet: amount out of range")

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
// needed, and what the bundle depends on outside itself: other spends,
// coin records and the chain's height and time. Use it before signing a
// bundle that someone else built.
//
// A spend of a coin whose parent is zero is an offer's request for
// payment, not a real coin: Explain leaves it, and what it creates, out.
//
// Explain fails if a total does not fit in an int64 (ErrOutOfRange), and
// on a bundle that can never be valid because of a malformed message or
// time lock, time locks that contradict each other, or a relative time
// lock on a coin the bundle creates.
func Explain(spends []chia.CoinSpend, h Holder, net network.Network) (Explanation, error) {
	var e Explanation
	spent := map[chia.Bytes32]bool{}
	spentPH := map[chia.Bytes32]bool{}
	announced := map[chia.Bytes32]bool{}
	var asserted []conditions.Condition
	var ephemeralAsserted []chia.Coin // coins that assert they are ephemeral
	var ephemeralConds []conditions.Condition
	var msgs []message
	var locks lockReader
	var created []CoinInfo
	createdIDs := map[chia.Bytes32]bool{}
	fee := new(big.Int)

	for _, cs := range spends {
		id := cs.Coin.ID()
		if cs.PuzzleReveal.TreeHash() != cs.Coin.PuzzleHash {
			return Explanation{}, fmt.Errorf("wallet: coin %s: puzzle reveal does not match puzzle hash", id)
		}
		if cs.Coin.ParentCoinInfo == (chia.Bytes32{}) {
			// Offer request placeholders use a zero parent; their solution is
			// often notarized payments rather than an outer puzzle solution, so
			// running them may fail. If one does run and asks for a signature,
			// reject it so it cannot hide behind Explain before signing.
			if out, _, err := cs.PuzzleReveal.Run(cs.Solution, chia.MaxBlockCost); err == nil {
				if conds, err := conditions.Parse(out); err == nil {
					for _, c := range conds {
						if c.Opcode.IsAggSig() {
							return Explanation{}, fmt.Errorf("wallet: zero-parent spend %s requires a signature", id)
						}
					}
				}
			}
			continue
		}
		if spent[id] {
			return Explanation{}, fmt.Errorf("wallet: duplicate spend of coin %s", id)
		}
		spent[id] = true
		spentPH[cs.Coin.PuzzleHash] = true
		e.Spent = append(e.Spent, Identify(cs))
		fee.Add(fee, new(big.Int).SetUint64(cs.Coin.Amount))

		out, _, err := cs.PuzzleReveal.Run(cs.Solution, chia.MaxBlockCost)
		if err != nil {
			return Explanation{}, fmt.Errorf("wallet: running the puzzle of coin %s: %w", id, err)
		}
		conds, err := conditions.Parse(out)
		if err != nil {
			return Explanation{}, fmt.Errorf("wallet: coin %s: %w", id, err)
		}

		for _, c := range conds {
			if c.Opcode.IsAggSig() {
				pk, msg, ok := c.AsAggSig()
				if !ok {
					return Explanation{}, fmt.Errorf("wallet: coin %s has a malformed %s: %s", id, c.Opcode, c)
				}
				req := sign.Required{
					PublicKey:  pk,
					Message:    sign.FinalMessage(c.Opcode, msg, cs.Coin, net),
					Opcode:     c.Opcode,
					Coin:       cs.Coin,
					RawMessage: msg,
				}
				e.Signatures = append(e.Signatures, Signature{Required: req, Mine: h != nil && h.HasKey(pk)})
				continue
			}
			switch c.Opcode {
			case conditions.CreateCoinOp:
				cc, ok := c.AsCreateCoin()
				if !ok {
					continue // the TAIL's magic CREATE_COIN, or malformed
				}
				coin := chia.Coin{ParentCoinInfo: id, PuzzleHash: cc.PuzzleHash, Amount: cc.Amount}
				cid := coin.ID()
				if createdIDs[cid] {
					return Explanation{}, fmt.Errorf("wallet: duplicate created coin %s", cid)
				}
				createdIDs[cid] = true
				created = append(created, classifyCreated(cs, coin))
				fee.Sub(fee, new(big.Int).SetUint64(cc.Amount))
			case conditions.CreateCoinAnnouncementOp, conditions.CreatePuzzleAnnouncementOp:
				if len(c.Args) == 0 {
					return Explanation{}, fmt.Errorf("wallet: coin %s: malformed %s", id, c.Opcode)
				}
				msg, ok := c.Args[0].AtomBytes()
				if !ok {
					return Explanation{}, fmt.Errorf("wallet: coin %s: malformed %s", id, c.Opcode)
				}
				if c.Opcode == conditions.CreateCoinAnnouncementOp {
					announced[conditions.CoinAnnouncementID(id, msg)] = true
				} else {
					announced[conditions.PuzzleAnnouncementID(cs.Coin.PuzzleHash, msg)] = true
				}
			case conditions.AssertCoinAnnouncementOp, conditions.AssertPuzzleAnnouncementOp,
				conditions.AssertConcurrentSpendOp, conditions.AssertConcurrentPuzzleOp:
				if len(c.Args) == 0 {
					return Explanation{}, fmt.Errorf("wallet: coin %s: malformed %s", id, c.Opcode)
				}
				if _, ok := c.Args[0].AsBytes32(); !ok {
					return Explanation{}, fmt.Errorf("wallet: coin %s: malformed %s", id, c.Opcode)
				}
				asserted = append(asserted, c)
			case conditions.AssertEphemeralOp:
				ephemeralAsserted = append(ephemeralAsserted, cs.Coin)
				ephemeralConds = append(ephemeralConds, c)
			case conditions.SendMessageOp, conditions.ReceiveMessageOp:
				m, err := readMessage(cs.Coin, id, c)
				if err != nil {
					return Explanation{}, fmt.Errorf("wallet: coin %s: %w", id, err)
				}
				msgs = append(msgs, m)
			default:
				if err := locks.read(id, c); err != nil {
					return Explanation{}, fmt.Errorf("wallet: coin %s: %w", id, err)
				}
			}
		}
	}

	for _, c := range asserted {
		arg, _ := c.Args[0].AsBytes32()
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
	for _, info := range created {
		id := info.Coin.ID()
		if spent[id] {
			e.Ephemeral = append(e.Ephemeral, info.Coin)
		} else {
			e.Created = append(e.Created, info)
		}
	}
	e.Spent = slices.DeleteFunc(e.Spent, func(info CoinInfo) bool { return createdIDs[info.Coin.ID()] })

	// a coin is ephemeral if a spend in the bundle creates it, which
	// another spend may yet do
	for i, coin := range ephemeralAsserted {
		if !createdIDs[coin.ID()] {
			e.Unmatched = append(e.Unmatched, ephemeralConds[i])
		}
	}
	e.Unmatched = append(e.Unmatched, unmatchedMessages(msgs)...)
	if err := locks.check(createdIDs); err != nil {
		return Explanation{}, fmt.Errorf("wallet: %w", err)
	}
	e.TimeLocks = locks.locks

	if !fee.IsInt64() {
		return Explanation{}, fmt.Errorf("%w: a fee of %s", ErrOutOfRange, fee)
	}
	e.Fee = fee.Int64()
	changes, supply := map[Asset]*big.Int{}, map[Asset]*big.Int{}
	add := func(m map[Asset]*big.Int, a Asset, v *big.Int) {
		if m[a] == nil {
			m[a] = new(big.Int)
		}
		m[a].Add(m[a], v)
	}
	count := func(info CoinInfo, sign int64) {
		amount := new(big.Int).SetUint64(info.Coin.Amount)
		if info.Kind != KindXCH && info.Kind != KindCAT {
			amount.SetInt64(1)
		}
		amount.Mul(amount, big.NewInt(sign))
		if info.Kind == KindCAT {
			add(supply, info.Asset(), amount)
		}
		if h != nil && info.Owner != (chia.Bytes32{}) && h.Owns(info.Owner) {
			add(changes, info.Asset(), amount)
		}
	}
	for _, info := range e.Spent {
		count(info, -1)
	}
	for _, info := range e.Created {
		count(info, 1)
	}
	var err error
	if e.Changes, err = sorted(changes); err != nil {
		return Explanation{}, err
	}
	if e.Supply, err = sorted(supply); err != nil {
		return Explanation{}, err
	}
	return e, nil
}

// sorted is the nonzero changes, XCH first, then by kind and ID. It fails
// if one does not fit in an int64.
func sorted(m map[Asset]*big.Int) ([]Change, error) {
	var r []Change
	for a, n := range m {
		if !n.IsInt64() {
			return nil, fmt.Errorf("%w: a change of %s %s", ErrOutOfRange, n, a)
		}
		if n.Sign() != 0 {
			r = append(r, Change{a, n.Int64()})
		}
	}
	slices.SortFunc(r, func(a, b Change) int {
		if c := cmp.Compare(a.Asset.Kind, b.Asset.Kind); c != 0 {
			return c
		}
		return slices.Compare(a.Asset.ID[:], b.Asset.ID[:])
	})
	return r, nil
}
