package cat

import (
	"errors"
	"fmt"
	"math"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// SingletonTail is an everything_with_singleton TAIL (CHIP-0040), which
// allows any issuance or melt that a singleton approves: a DID, a vault
// or any other singleton can control the CAT's supply. When it runs, the
// TAIL receives a message from the singleton (SingletonApproval) whose
// content is the change in supply.
type SingletonTail struct {
	// LauncherID is the singleton's launcher ID.
	LauncherID chia.Bytes32
	// Nonce tells apart the CATs one singleton controls: each nonce is a
	// different TAIL, so a different asset. Empty is a valid nonce.
	Nonce []byte
}

// Program is the TAIL program.
func (t SingletonTail) Program() chia.Program {
	return puzzles.EverythingWithSingleton.Curry(
		chia.Atom(puzzles.SingletonHash[:]),
		chia.Atom(t.structHash()),
		chia.Atom(t.Nonce),
	)
}

func (t SingletonTail) structHash() []byte {
	h := singleton.Struct(t.LauncherID).TreeHash()
	return h[:]
}

// AssetID is the CAT's asset ID, the TAIL's hash.
func (t SingletonTail) AssetID() chia.Bytes32 {
	return chia.CurryTreeHash(puzzles.EverythingWithSingletonHash,
		chia.TreeHashAtom(puzzles.SingletonHash[:]),
		chia.TreeHashAtom(t.structHash()),
		chia.TreeHashAtom(t.Nonce),
	)
}

// Run is the condition a CAT coin's inner puzzle outputs to run the TAIL,
// for an issuance or melt, given the singleton's current inner puzzle
// hash, from which the TAIL computes the puzzle hash its message must
// come from.
func (t SingletonTail) Run(singletonInnerPuzzleHash chia.Bytes32) conditions.Condition {
	return RunTail(t.Program(), chia.List(chia.Atom(singletonInnerPuzzleHash[:])))
}

// SingletonApprovalMode is the mode of the TAIL's message: from the
// singleton's puzzle hash to the CAT coin's ID.
const SingletonApprovalMode = 0b010_111

// SingletonApproval is the condition the singleton's inner puzzle outputs
// to approve the CAT coin catCoinID's change in supply: delta, its extra
// delta, positive to issue and negative to melt. An issuance from XCH
// into an eve coin, as IssueEverythingWithSingleton makes, has delta 0.
func SingletonApproval(delta int64, catCoinID chia.Bytes32) conditions.Condition {
	msg, _ := chia.Int(delta).AtomBytes()
	return conditions.SendMessage(SingletonApprovalMode, msg, chia.Atom(catCoinID[:]))
}

// IssueEverythingWithSingleton issues amount mojos of tail's CAT, as
// IssueGenesisByCoinID does, from xchCoins owned by layer. The singleton,
// whose current inner puzzle hash is singletonInnerPuzzleHash, must
// approve in the same bundle by outputting the returned condition.
func IssueEverythingWithSingleton(layer standard.Layer, tail SingletonTail, singletonInnerPuzzleHash chia.Bytes32, xchCoins []chia.Coin, amount, fee uint64, change chia.Bytes32) (Issuance, conditions.Condition, error) {
	if len(xchCoins) == 0 {
		return Issuance{}, conditions.Condition{}, errors.New("cat: no coins to spend")
	}
	iss, err := issue(layer, tail.Program(), chia.List(chia.Atom(singletonInnerPuzzleHash[:])), xchCoins, amount, fee, change)
	if err != nil {
		return Issuance{}, conditions.Condition{}, err
	}
	eve := iss.Spends[len(iss.Spends)-1].Coin
	return iss, SingletonApproval(0, eve.ID()), nil
}

// ChangeSupplyWithSingleton spends c, a CAT of tail's asset owned by
// layer, to issue delta more mojos (delta > 0) or melt -delta (delta <
// 0), recreating it with its new amount for the same owner, unless that
// is zero. The singleton, whose current inner puzzle hash is
// singletonInnerPuzzleHash, must approve in the same bundle by outputting
// the returned condition.
//
// The bundle must balance in XCH: an issuance needs delta more mojos of
// input than its other spends create, and a melt leaves -delta mojos to
// pay out (with an XCH spend that creates more than its coins hold) or to
// go to the farmer as fee.
func ChangeSupplyWithSingleton(layer standard.Layer, c Cat, tail SingletonTail, singletonInnerPuzzleHash chia.Bytes32, delta int64) ([]chia.CoinSpend, conditions.Condition, error) {
	if c.AssetID != tail.AssetID() {
		return nil, conditions.Condition{}, fmt.Errorf("cat: coin %s is not of the TAIL's asset", c.Coin.ID())
	}
	if delta == 0 {
		return nil, conditions.Condition{}, errors.New("cat: no change in supply")
	}
	if delta < 0 {
		melt := uint64(-(delta + 1)) + 1
		if melt > c.Coin.Amount {
			return nil, conditions.Condition{}, fmt.Errorf("cat: melting %d mojos of a %d mojo coin", melt, c.Coin.Amount)
		}
	} else if uint64(delta) > math.MaxUint64-c.Coin.Amount {
		return nil, conditions.Condition{}, fmt.Errorf("cat: issuing %d mojos onto a %d mojo coin overflows uint64", delta, c.Coin.Amount)
	}
	conds := []conditions.Condition{tail.Run(singletonInnerPuzzleHash)}
	var amount uint64
	if delta < 0 {
		amount = c.Coin.Amount - (uint64(-(delta+1)) + 1)
	} else {
		amount = c.Coin.Amount + uint64(delta)
	}
	if amount > 0 {
		ph := layer.PuzzleHash()
		conds = append([]conditions.Condition{conditions.CreateCoin(ph, amount, ph[:])}, conds...)
	}
	spends, err := SpendAll([]Spend{{Cat: c, InnerPuzzle: layer.Puzzle(), InnerSolution: standard.Solution(conds...), ExtraDelta: delta}})
	if err != nil {
		return nil, conditions.Condition{}, err
	}
	return spends, SingletonApproval(delta, c.Coin.ID()), nil
}
