package clawback_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/clawback"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

type party struct {
	standard.Layer
	signer *sign.KeySigner
}

func newParty(n int64) party {
	sk := bls.SecretKeyFromInt(big.NewInt(n))
	return party{standard.New(sk.PublicKey()), sign.NewKeySigner(standard.SyntheticSecretKey(sk))}
}

// push signs the spends with p's keys (none for nil) and pushes them,
// reporting whether the mempool took them.
func push(t *testing.T, s *sim.Sim, p *party, spends []chia.CoinSpend) bool {
	t.Helper()
	signer := sign.NewKeySigner()
	if p != nil {
		signer = p.signer
	}
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), signer)
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.PushTx(sb)
	if err == nil && status == rpc.StatusSuccess {
		s.Farm()
		return true
	}
	return false
}

func unspent(t *testing.T, s *sim.Sim, c chia.Coin) {
	t.Helper()
	if r, ok := s.CoinRecord(c.ID()); !ok || r.Spent {
		t.Fatalf("coin %s is not unspent", c.ID())
	}
}

// found is the clawback coin the receiver finds by hint, and the
// clawback rebuilt from its parent's spend.
func found(t *testing.T, s *sim.Sim, receiver party) (chia.Coin, chia.CoinSpend, clawback.Clawback) {
	t.Helper()
	for _, r := range s.CoinRecordsByHint(receiver.PuzzleHash(), rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if c, err := clawback.FromParentSpend(parent, r.Coin); err == nil {
			return r.Coin, parent, c
		}
	}
	t.Fatal("the receiver finds no clawback")
	return chia.Coin{}, chia.CoinSpend{}, clawback.Clawback{}
}

func TestXCH(t *testing.T) {
	s := sim.New()
	alice, bob, carol := newParty(1), newParty(2), newParty(3)

	// send creates a clawback of 1000 mojos from alice to bob, expiring
	// in an hour
	send := func() (chia.Coin, clawback.Clawback) {
		t.Helper()
		coin := s.Mint(alice.PuzzleHash(), 1000)
		s.Farm()
		c := clawback.Clawback{Sender: alice.PuzzleHash(), Receiver: bob.PuzzleHash(), Seconds: s.Timestamp() + 3600, Amount: 1000}
		spends, err := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash(), c.CreateCoin())
		if err != nil {
			t.Fatal(err)
		}
		if !push(t, s, &alice, spends) {
			t.Fatal("the clawback was not created")
		}
		got, _, gc := found(t, s, bob)
		if gc != c {
			t.Fatalf("bob rebuilds %+v, want %+v", gc, c)
		}
		return got, gc
	}
	t.Run("recover", func(t *testing.T) {
		coin, c := send()
		sp, err := c.Recover(alice.Layer)
		if err != nil {
			t.Fatal(err)
		}
		// bob cannot claim it yet, nor push it through
		fin, _ := c.Finish(bob.Layer)
		if push(t, s, &bob, []chia.CoinSpend{fin.CoinSpend(coin)}) || push(t, s, nil, []chia.CoinSpend{c.PushThrough().CoinSpend(coin)}) {
			t.Fatal("spent to bob before expiry")
		}
		if !push(t, s, &alice, []chia.CoinSpend{sp.CoinSpend(coin)}) {
			t.Fatal("alice could not claw it back")
		}
		unspent(t, s, chia.Coin{ParentCoinInfo: coin.ID(), PuzzleHash: alice.PuzzleHash(), Amount: 1000})
	})

	t.Run("force", func(t *testing.T) {
		coin, c := send()
		sp, err := c.Force(alice.Layer)
		if err != nil {
			t.Fatal(err)
		}
		if !push(t, s, &alice, []chia.CoinSpend{sp.CoinSpend(coin)}) {
			t.Fatal("alice could not send it on early")
		}
		unspent(t, s, chia.Coin{ParentCoinInfo: coin.ID(), PuzzleHash: bob.PuzzleHash(), Amount: 1000})
	})

	t.Run("finish", func(t *testing.T) {
		coin, c := send()
		s.FarmAfter(3700)
		// alice is too late
		rec, _ := c.Recover(alice.Layer)
		if push(t, s, &alice, []chia.CoinSpend{rec.CoinSpend(coin)}) {
			t.Fatal("alice clawed it back after expiry")
		}
		// bob claims it, to carol in the same spend
		sp, err := c.ReceiverSpend(bob.Puzzle(), standard.Solution(
			conditions.CreateCoin(carol.PuzzleHash(), 1000)))
		if err != nil {
			t.Fatal(err)
		}
		if !push(t, s, &bob, []chia.CoinSpend{sp.CoinSpend(coin)}) {
			t.Fatal("bob could not claim it")
		}
		unspent(t, s, chia.Coin{ParentCoinInfo: coin.ID(), PuzzleHash: carol.PuzzleHash(), Amount: 1000})
	})

	t.Run("push through", func(t *testing.T) {
		coin, c := send()
		s.FarmAfter(3700)
		// anyone, with no signature
		if !push(t, s, nil, []chia.CoinSpend{c.PushThrough().CoinSpend(coin)}) {
			t.Fatal("could not push it through")
		}
		unspent(t, s, chia.Coin{ParentCoinInfo: coin.ID(), PuzzleHash: bob.PuzzleHash(), Amount: 1000})
	})
}

func TestCAT(t *testing.T) {
	s := sim.New()
	alice, bob := newParty(1), newParty(2)
	xch := s.Mint(alice.PuzzleHash(), 1_000_000)
	issued, err := cat.IssueGenesisByCoinID(alice.Layer, []chia.Coin{xch}, 1000, 0, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	if !push(t, s, &alice, issued.Spends) {
		t.Fatal("issue failed")
	}

	// alice sends bob 400 mojos of the CAT behind a clawback
	c := clawback.Clawback{Sender: alice.PuzzleHash(), Receiver: bob.PuzzleHash(), Seconds: s.Timestamp() + 3600, Amount: 400, Hinted: true}
	spends, err := cat.Send(alice.Layer, []cat.Cat{issued.Cat}, nil, alice.PuzzleHash(), c.CreateCoin())
	if err != nil {
		t.Fatal(err)
	}
	if !push(t, s, &alice, spends) {
		t.Fatal("the clawback was not created")
	}
	coin, parent, got := found(t, s, bob)
	if got != c {
		t.Fatalf("bob rebuilds %+v, want %+v", got, c)
	}
	locked, err := cat.FromParentSpend(parent, coin)
	if err != nil || locked.InnerPuzzleHash != c.PuzzleHash() {
		t.Fatalf("the CAT: %+v, %v", locked, err)
	}

	// once it expires, anyone pushes it through to bob, hinted, so that
	// bob's wallet finds it as an ordinary CAT
	s.FarmAfter(3700)
	pt := c.PushThrough()
	spends, err = cat.SpendAll([]cat.Spend{{Cat: locked, InnerPuzzle: pt.Puzzle, InnerSolution: pt.Solution}})
	if err != nil {
		t.Fatal(err)
	}
	if !push(t, s, nil, spends) {
		t.Fatal("could not push it through")
	}
	var mine uint64
	for _, r := range s.CoinRecordsByHint(bob.PuzzleHash(), rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if ct, err := cat.FromParentSpend(parent, r.Coin); err == nil && ct.InnerPuzzleHash == bob.PuzzleHash() && !r.Spent {
			mine += ct.Coin.Amount
		}
	}
	if mine != 400 {
		t.Fatalf("bob holds %d of the CAT", mine)
	}
}
