package cat_test

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/did"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

// push signs and pushes spends, farming a block if the mempool takes
// them, and returns the rejection code otherwise (0 for success).
func push(t *testing.T, s *sim.Sim, signer *sign.KeySigner, spends []chia.CoinSpend) sim.Code {
	t.Helper()
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), signer)
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.PushTx(sb)
	var e *sim.Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil || status != rpc.StatusSuccess {
		t.Fatalf("push: %s, %v", status, err)
	}
	s.Farm()
	return 0
}

// A CAT whose supply a singleton controls (CHIP-0040): issued from XCH,
// melted and issued again, each with the singleton's approval; and not
// without it, nor with another singleton's or for another amount.
func TestSingletonTailSim(t *testing.T) {
	s := sim.New()
	sk := bls.SecretKeyFromInt(big.NewInt(1))
	alice := standard.New(sk.PublicKey())
	signer := sign.NewKeySigner(standard.SyntheticSecretKey(sk))
	ph := alice.PuzzleHash()

	// launch launches a singleton owned by alice's standard puzzle
	launch := func() singleton.Singleton {
		t.Helper()
		coin := s.Mint(ph, 1001)
		l, err := singleton.Launch(coin, ph, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		spends, err := alice.Send([]chia.Coin{coin}, nil, 0, ph, l.Conditions...)
		if err != nil {
			t.Fatal(err)
		}
		if code := push(t, s, signer, append(spends, l.LauncherSpend)); code != 0 {
			t.Fatalf("launch: %s", code)
		}
		return l.Singleton
	}
	issuer, other := launch(), launch()
	// approve spends a singleton to output the approval, returning the
	// spend and the singleton's next coin
	approve := func(sg singleton.Singleton, approval conditions.Condition) (chia.CoinSpend, singleton.Singleton) {
		t.Helper()
		spend, err := singleton.Spend(sg, alice.Puzzle(), standard.Solution(conditions.CreateCoin(ph, 1, ph[:]), approval))
		if err != nil {
			t.Fatal(err)
		}
		next, err := singleton.Next(spend, ph)
		if err != nil {
			t.Fatal(err)
		}
		return spend, next
	}

	tail := cat.SingletonTail{LauncherID: issuer.LauncherID}
	xch := s.Mint(ph, 10_000)
	s.Farm()
	iss, approval, err := cat.IssueEverythingWithSingleton(alice, tail, ph, []chia.Coin{xch}, 1000, 0, ph)
	if err != nil {
		t.Fatal(err)
	}
	if iss.AssetID != tail.AssetID() {
		t.Fatalf("asset %s, want %s", iss.AssetID, tail.AssetID())
	}
	// without an approval the TAIL's message is never sent
	if code := push(t, s, signer, iss.Spends); code != sim.MessageNotSentOrReceived {
		t.Fatalf("issued without approval: %s", code)
	}
	// another singleton's approval comes from the wrong puzzle hash
	spend, _ := approve(other, approval)
	if code := push(t, s, signer, append(iss.Spends, spend)); code != sim.MessageNotSentOrReceived {
		t.Fatalf("issued with another singleton's approval: %s", code)
	}
	spend, issuer = approve(issuer, approval)
	if code := push(t, s, signer, append(iss.Spends, spend)); code != 0 {
		t.Fatalf("issue: %s", code)
	}
	coin := iss.Cat

	// melt 300; the singleton's approval of 200 does not do
	spends, approval, err := cat.ChangeSupplyWithSingleton(alice, coin, tail, ph, -300)
	if err != nil {
		t.Fatal(err)
	}
	spend, _ = approve(issuer, cat.SingletonApproval(-200, coin.Coin.ID()))
	if code := push(t, s, signer, append(spends, spend)); code != sim.MessageNotSentOrReceived {
		t.Fatalf("melted with an approval of another amount: %s", code)
	}
	spend, issuer = approve(issuer, approval)
	if code := push(t, s, signer, append(spends, spend)); code != 0 {
		t.Fatalf("melt: %s", code)
	}
	children, err := cat.Children(spends[0])
	if err != nil || len(children) != 1 || children[0].Coin.Amount != 700 {
		t.Fatalf("after the melt: %+v, %v", children, err)
	}
	coin = children[0]

	// issue 500 more, paid for by an XCH coin; the issuer singleton has
	// moved on, so the TAIL needs its inner puzzle hash again (here the
	// same)
	spends, approval, err = cat.ChangeSupplyWithSingleton(alice, coin, tail, ph, 500)
	if err != nil {
		t.Fatal(err)
	}
	fund := s.Mint(ph, 2000)
	s.Farm()
	spend, _ = approve(issuer, approval)
	if code := push(t, s, signer, append(spends, spend, alice.Spend(fund, conditions.CreateCoin(ph, 1500)))); code != 0 {
		t.Fatalf("issue more: %s", code)
	}
	children, _ = cat.Children(spends[0])
	if r, ok := s.CoinRecord(children[0].Coin.ID()); !ok || r.Spent || children[0].Coin.Amount != 1200 {
		t.Fatalf("after issuing more: %+v", children)
	}
}

// A DID is a singleton too: it issues a CAT by approving in a message
// spend.
func TestSingletonTailDID(t *testing.T) {
	s := sim.New()
	sk := bls.SecretKeyFromInt(big.NewInt(1))
	alice := standard.New(sk.PublicKey())
	signer := sign.NewKeySigner(standard.SyntheticSecretKey(sk))
	ph := alice.PuzzleHash()

	coin := s.Mint(ph, 1001)
	created, err := did.Create(alice, coin, did.Metadata(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	spends, err := alice.Send([]chia.Coin{coin}, nil, 0, ph, created.Conditions...)
	if err != nil {
		t.Fatal(err)
	}
	if code := push(t, s, signer, append(spends, created.Spends...)); code != 0 {
		t.Fatalf("create DID: %s", code)
	}
	d := created.DID

	tail := cat.SingletonTail{LauncherID: d.LauncherID, Nonce: []byte("first")}
	xch := s.Mint(ph, 5000)
	s.Farm()
	iss, approval, err := cat.IssueEverythingWithSingleton(alice, tail, d.InnerPuzzleHash(), []chia.Coin{xch}, 1000, 0, ph)
	if err != nil {
		t.Fatal(err)
	}
	msg, _, err := did.Message(alice, d, approval)
	if err != nil {
		t.Fatal(err)
	}
	if code := push(t, s, signer, append(iss.Spends, msg)); code != 0 {
		t.Fatalf("issue: %s", code)
	}
	if r, ok := s.CoinRecord(iss.Cat.Coin.ID()); !ok || r.Spent {
		t.Fatal("the CAT was not issued")
	}
	if other := (cat.SingletonTail{LauncherID: d.LauncherID, Nonce: []byte("second")}); other.AssetID() == tail.AssetID() {
		t.Error("two nonces give one asset")
	}
}
