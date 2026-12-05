// Command clawback sends XCH that the sender can take back until a
// deadline (clawback v2, CHIP-0044), in the simulator. Alice sends Bob
// two payments with a one-hour clawback: she claws back the first before
// the deadline, and Bob claims the second after it. The simulator
// enforces the deadline as a node would.
//
//	go run ./examples/clawback
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/puzzles/clawback"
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

	// 1. alice sends, then claws back before the deadline
	coin, c := send(s, alice, bob, 1000)
	fmt.Printf("alice sent bob %d mojos, claw-backable until timestamp %d (now %d)\n", c.Amount, c.Seconds, s.Timestamp())

	finish, err := c.Finish(b.Layer())
	check(err)
	fmt.Println("  bob claims it now:   ", try(s, bob, finish.CoinSpend(coin)))
	claw, err := c.Recover(a.Layer())
	check(err)
	fmt.Println("  alice claws it back: ", try(s, alice, claw.CoinSpend(coin)))

	// 2. alice sends again; an hour later, the coin is bob's to claim
	coin, c = send(s, alice, bob, 2000)
	fmt.Printf("\nalice sent bob %d mojos, claw-backable until timestamp %d\n", c.Amount, c.Seconds)
	s.FarmAfter(3600)
	fmt.Println("  an hour later, at", s.Timestamp())
	claw, err = c.Recover(a.Layer())
	check(err)
	fmt.Println("  alice claws it back: ", try(s, alice, claw.CoinSpend(coin)))
	finish, err = c.Finish(b.Layer())
	check(err)
	fmt.Println("  bob claims it:       ", try(s, bob, finish.CoinSpend(coin)))

	fmt.Println("\nbob's balance:", balance(s, b.PuzzleHash))
}

// send creates a clawback of amount mojos from one wallet to the other,
// expiring in an hour, and returns the coin and clawback the receiver's
// wallet finds.
func send(s *sim.Sim, from, to *wallet.Keys, amount uint64) (chia.Coin, clawback.Clawback) {
	sender, receiver := from.Key(0), to.Key(0)
	coin := s.Mint(sender.PuzzleHash, amount)
	s.Farm()
	c := clawback.Clawback{Sender: sender.PuzzleHash, Receiver: receiver.PuzzleHash, Seconds: s.Timestamp() + 3600, Amount: amount}
	spends, err := sender.Layer().Send([]chia.Coin{coin}, nil, 0, sender.PuzzleHash, c.CreateCoin())
	check(err)
	if r := try(s, from, spends...); r != "ok" {
		log.Fatal("sending the clawback: ", r)
	}

	// the receiver finds the coin by hint, and rebuilds the clawback's
	// terms from the parent spend's memos
	for _, r := range s.CoinRecordsByHint(receiver.PuzzleHash, rpc.CoinQuery{}) {
		parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if found, err := clawback.FromParentSpend(parent, r.Coin); err == nil && found == c {
			return r.Coin, found
		}
	}
	log.Fatal("the receiver did not find the clawback")
	return chia.Coin{}, clawback.Clawback{}
}

// try signs the spends with the wallet's keys and pushes them, farming a
// block if the mempool takes them. It returns "ok" or the reason a node
// would give for rejecting them.
func try(s *sim.Sim, k *wallet.Keys, spends ...chia.CoinSpend) string {
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), k)
	check(err)
	status, err := s.PushTx(sb)
	if err != nil || status != rpc.StatusSuccess {
		return "rejected, " + sim.ErrorCode(err).String()
	}
	s.Farm()
	return "ok"
}

func balance(s *sim.Sim, ph chia.Bytes32) uint64 {
	var total uint64
	for _, r := range s.CoinRecordsByPuzzleHash(ph, rpc.CoinQuery{}) {
		total += r.Coin.Amount
	}
	return total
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
