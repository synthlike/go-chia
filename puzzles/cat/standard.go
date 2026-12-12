package cat

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// Send spends cats, all owned by the standard puzzle layer, to make the
// payments, sending what is left to the inner puzzle hash change. Payment
// puzzle hashes are inner puzzle hashes: the receiver's standard puzzle
// hash, not the CAT puzzle hash. The first coin outputs the extra
// conditions, such as announcement assertions; CREATE_COINs among them
// are paid for like payments. To pay a fee, spend an XCH coin in the same
// bundle (standard.Layer.Send with no payments).
func Send(layer standard.Layer, cats []Cat, payments []standard.Payment, change chia.Bytes32, extra ...conditions.Condition) ([]chia.CoinSpend, error) {
	if len(cats) == 0 {
		return nil, errors.New("cat: no coins to spend")
	}
	inner := layer.Puzzle()
	innerPH := layer.PuzzleHash()
	var in, out big.Int
	for _, c := range cats {
		if c.InnerPuzzleHash != innerPH {
			return nil, fmt.Errorf("cat: coin %s is not owned by this puzzle", c.Coin.ID())
		}
		in.Add(&in, new(big.Int).SetUint64(c.Coin.Amount))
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
	left := new(big.Int).Sub(&in, &out)
	if left.Sign() < 0 {
		return nil, fmt.Errorf("cat: coins hold %s, payments need %s", &in, &out)
	}
	if left.Sign() > 0 {
		if !left.IsUint64() {
			return nil, fmt.Errorf("cat: change of %s exceeds uint64", left)
		}
		conds = append(conds, conditions.CreateCoin(change, left.Uint64(), change[:]))
	}
	conds = append(conds, extra...)
	spends := make([]Spend, len(cats))
	for i, c := range cats {
		var sol chia.Program
		if i == 0 {
			sol = standard.Solution(conds...)
		} else {
			sol = standard.Solution()
		}
		spends[i] = Spend{Cat: c, InnerPuzzle: inner, InnerSolution: sol}
	}
	return SpendAll(spends)
}

// Issuance is the result of issuing a CAT.
type Issuance struct {
	// Spends spend the XCH coins and the eve CAT coin; they need the
	// layer's signatures, and for TAILs that require one, the TAIL key's.
	Spends  []chia.CoinSpend
	AssetID chia.Bytes32
	// Tail is the TAIL program, which later issuances and melts reveal.
	Tail chia.Program
	// Cat is the new CAT coin, owned by the issuing layer.
	Cat Cat
}

// IssueGenesisByCoinID issues amount mojos of a new CAT with the
// genesis_by_coin_id TAIL, which allows no other issuance: its asset ID
// is fixed by the ID of the first of xchCoins. The coins, all owned by
// layer, pay for the CAT and fee; the rest goes to change. The new CAT is
// owned by layer.
func IssueGenesisByCoinID(layer standard.Layer, xchCoins []chia.Coin, amount, fee uint64, change chia.Bytes32) (Issuance, error) {
	if len(xchCoins) == 0 {
		return Issuance{}, errors.New("cat: no coins to spend")
	}
	id := xchCoins[0].ID()
	tail := puzzles.GenesisByCoinID.Curry(chia.Atom(id[:]))
	return issue(layer, tail, chia.Nil, xchCoins, amount, fee, change)
}

// IssueEverythingWithSignature issues amount mojos of a CAT with the
// everything_with_signature TAIL, which lets tailKey issue more and melt
// at any time. The spends need tailKey's signature as well as layer's.
func IssueEverythingWithSignature(layer standard.Layer, tailKey bls.PublicKey, xchCoins []chia.Coin, amount, fee uint64, change chia.Bytes32) (Issuance, error) {
	b := tailKey.Bytes()
	tail := puzzles.EverythingWithSignature.Curry(chia.Atom(b[:]))
	return issue(layer, tail, chia.Nil, xchCoins, amount, fee, change)
}

// issue makes the first of xchCoins create an eve CAT coin of tail's
// asset, owned by layer, and spends the eve coin to run the TAIL.
func issue(layer standard.Layer, tail, tailSolution chia.Program, xchCoins []chia.Coin, amount, fee uint64, change chia.Bytes32) (Issuance, error) {
	assetID := tail.TreeHash()
	innerPH := layer.PuzzleHash()
	evePH := PuzzleHash(assetID, innerPH)
	spends, err := layer.Send(xchCoins, []standard.Payment{{PuzzleHash: evePH, Amount: amount}}, fee, change)
	if err != nil {
		return Issuance{}, err
	}
	eve := Cat{
		Coin:            chia.Coin{ParentCoinInfo: xchCoins[0].ID(), PuzzleHash: evePH, Amount: amount},
		AssetID:         assetID,
		InnerPuzzleHash: innerPH,
	}
	innerSolution := standard.Solution(
		conditions.CreateCoin(innerPH, amount, innerPH[:]),
		RunTail(tail, tailSolution),
	)
	eveSpends, err := SpendAll([]Spend{{Cat: eve, InnerPuzzle: layer.Puzzle(), InnerSolution: innerSolution}})
	if err != nil {
		return Issuance{}, err
	}
	children, err := Children(eveSpends[0])
	if err != nil || len(children) != 1 {
		return Issuance{}, fmt.Errorf("cat: the eve spend creates %d coins: %v", len(children), err)
	}
	return Issuance{Spends: append(spends, eveSpends...), AssetID: assetID, Tail: tail, Cat: children[0]}, nil
}
