// Command cat issues a CAT (a Chia asset token), sends some of it, and
// shows how the receiver's wallet finds it: by hint, then reading the
// coin from its parent's spend. It runs in the simulator.
//
//	go run ./examples/cat
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
	"github.com/synthlike/go-chia/wallet"
)

func main() {
	s := sim.New()
	alice := mustWallet("hungry subway charge exit turkey maid deny message bounce worry sustain wrist")
	bob := mustWallet("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	a, b := alice.Key(0), bob.Key(0)
	issueCoin := s.Mint(a.PuzzleHash, 1_000_000)
	feeCoin := s.Mint(a.PuzzleHash, 1_000_000)
	s.Farm()

	// alice issues 10,000 mojos of a new CAT (10 tokens at chia's 1000
	// mojos per token); the genesis_by_coin_id TAIL allows no more, and
	// ties the asset ID to the coin she spends
	iss, err := cat.IssueGenesisByCoinID(a.Layer(), []chia.Coin{issueCoin}, 10_000, 0, a.PuzzleHash)
	check(err)
	push(s, iss.Spends, alice)
	fmt.Println("issued asset", iss.AssetID)

	// she sends 3000 to bob, hinted with his puzzle hash so that his
	// wallet finds it, and pays a fee from an XCH coin in the same bundle
	spends, err := cat.Send(a.Layer(), []cat.Cat{iss.Cat}, []standard.Payment{standard.Hinted(b.PuzzleHash, 3000)}, a.PuzzleHash)
	check(err)
	fee, err := a.Layer().Send([]chia.Coin{feeCoin}, nil, 100, a.PuzzleHash)
	check(err)
	push(s, append(spends, fee...), alice)

	// bob's wallet looks up coins hinted to his puzzle hash, and reads
	// each from its parent's spend: what it is, and the lineage proof it
	// needs to be spent
	fmt.Println("\nbob finds, by hint:")
	var bobCats []cat.Cat
	for _, r := range s.CoinRecordsByHint(b.PuzzleHash, rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		info, err := wallet.Classify(parent, r.Coin)
		check(err)
		fmt.Printf("  %s %s… %d mojos, his: %v\n", info.Kind, info.ID.String()[:8], r.Coin.Amount, bob.Owns(info.Owner))
		if info.CAT != nil {
			bobCats = append(bobCats, *info.CAT)
		}
	}

	// he can spend it on: 1000 back to alice
	spends, err = cat.Send(b.Layer(), bobCats, []standard.Payment{standard.Hinted(a.PuzzleHash, 1000)}, b.PuzzleHash)
	check(err)
	push(s, spends, bob)

	fmt.Println("\nbalances:")
	fmt.Println("  alice:", catBalance(s, alice, a.PuzzleHash, iss.AssetID))
	fmt.Println("  bob:  ", catBalance(s, bob, b.PuzzleHash, iss.AssetID))
}

// catBalance is what the wallet holds of the asset at the puzzle hash.
func catBalance(s *sim.Sim, k *wallet.Keys, ph, assetID chia.Bytes32) uint64 {
	var total uint64
	for _, r := range s.CoinRecordsByHint(ph, rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if info, err := wallet.Classify(parent, r.Coin); err == nil && info.Kind == wallet.KindCAT && info.ID == assetID && k.Owns(info.Owner) {
			total += r.Coin.Amount
		}
	}
	return total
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
