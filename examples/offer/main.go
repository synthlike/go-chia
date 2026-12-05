// Command offer trades XCH for a CAT through an offer, in the simulator.
// Alice makes and signs an offer, which travels as offer1… text; Bob
// decodes it, checks what it gives and asks for, and accepts it, which
// completes the trade in one bundle. wallet.Explain shows each side what
// the trade does to them before they sign.
//
//	go run ./examples/offer
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/offer"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
	"github.com/synthlike/go-chia/wallet"
)

func main() {
	ctx := context.Background()
	s := sim.New()
	alice := mustWallet("hungry subway charge exit turkey maid deny message bounce worry sustain wrist")
	bob := mustWallet("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	s.Mint(alice.Key(0).PuzzleHash, 1_000_000)
	bobXCH := s.Mint(bob.Key(0).PuzzleHash, 1_000_000)
	s.Farm()

	// bob has 1000 mojos of a CAT
	iss, err := cat.IssueGenesisByCoinID(bob.Key(0).Layer(), []chia.Coin{bobXCH}, 1000, 0, bob.Key(0).PuzzleHash)
	check(err)
	push(s, iss.Spends, bob)
	asset := offer.CAT(iss.AssetID)

	// alice offers 300,000 mojos for 250 of the CAT, with a fee of 1000
	u, err := offer.Make(walletOf(s, alice), []offer.Amount{{Asset: offer.XCH, Amount: 300_000}},
		[]offer.Amount{{Asset: asset, Amount: 250}}, 1000)
	check(err)
	o, err := u.Sign(ctx, s.Network(), alice)
	check(err)
	text := o.Encode()
	fmt.Printf("alice's offer: %s… (%d characters)\n", text[:24], len(text))

	// her offer alone: what she gives, and that it needs a taker
	e, err := wallet.Explain(o.SpendBundle().CoinSpends, alice, s.Network())
	check(err)
	fmt.Println("  for alice, alone:", e.Changes, "fee", e.Fee, "needs a taker:", len(e.Unmatched) > 0)
	// pushed alone, it fails: no one has paid her
	_, err = s.PushTx(o.Bundle)
	fmt.Println("  pushed alone:", sim.ErrorCode(err))

	// bob decodes the text and reads what it gives and asks for
	decoded, err := offer.Decode(text)
	check(err)
	gives, _, err := decoded.Offered()
	check(err)
	wants, err := decoded.RequestedAmounts()
	check(err)
	fmt.Printf("\nbob reads: it gives %d XCH mojos, asks for %d of CAT %s…\n",
		gives[offer.XCH.ID], wants[asset.ID], asset.ID.String()[:8])

	// he accepts, with a fee of 500: the counter-offer, aggregated with
	// the offer and completed
	trade, err := offer.Accept(ctx, decoded, walletOf(s, bob), 500, s.Network(), bob)
	check(err)
	for _, p := range []struct {
		name string
		k    *wallet.Keys
	}{{"alice", alice}, {"bob", bob}} {
		e, err := wallet.Explain(trade.CoinSpends, p.k, s.Network())
		check(err)
		fmt.Printf("  for %s, the trade: %v, total fee %d\n", p.name, e.Changes, e.Fee)
	}
	status, err := s.PushTx(trade)
	check(err)
	s.Farm()
	fmt.Println("\nthe trade:", status)
}

// walletOf is what the wallet holds at its first address, found as a
// wallet finds coins: XCH by puzzle hash, CATs by hint.
func walletOf(s *sim.Sim, k *wallet.Keys) offer.Wallet {
	key := k.Key(0)
	w := offer.Wallet{Layer: key.Layer()}
	for _, r := range s.CoinRecordsByPuzzleHash(key.PuzzleHash, rpc.CoinQuery{}) {
		w.XCH = append(w.XCH, r.Coin)
	}
	for _, r := range s.CoinRecordsByHint(key.PuzzleHash, rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if info, err := wallet.Classify(parent, r.Coin); err == nil && info.CAT != nil && info.Owner == key.PuzzleHash {
			w.CATs = append(w.CATs, *info.CAT)
		}
	}
	return w
}

// push signs the spends with the wallet's keys, pushes them and farms a
// block.
func push(s *sim.Sim, spends []chia.CoinSpend, k *wallet.Keys) {
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), k)
	check(err)
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		log.Fatalf("push: %s %v", status, err)
	}
	s.Farm()
}

func mustWallet(mnemonic string) *wallet.Keys {
	master, err := keys.MasterFromMnemonic(mnemonic)
	check(err)
	k := wallet.FromMaster(master)
	k.Derive(2)
	return k
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
