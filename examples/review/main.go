// Command review checks bundles that someone else built before the
// wallet signs them. A signer signs whatever its keys are asked for;
// wallet.Explain runs the bundle first and says what it really does: the
// net change to the wallet, the fee, the signatures it needs, the other
// spends it depends on, and its time locks.
//
//	go run ./examples/review
package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
	"github.com/synthlike/go-chia/wallet"
)

func main() {
	ctx := context.Background()
	s := sim.New()
	master, err := keys.MasterFromMnemonic("hungry subway charge exit turkey maid deny message bounce worry sustain wrist")
	check(err)
	k := wallet.FromMaster(master)
	k.Derive(3)
	c0 := s.Mint(k.Key(0).PuzzleHash, 1000)
	c1 := s.Mint(k.Key(1).PuzzleHash, 5000)
	s.Farm()
	merchant := chia.Bytes32{0x4d} // someone else's puzzle hash

	// 1. a service says: "this pays the merchant 100 mojos"
	honest := []chia.CoinSpend{
		k.Key(0).Layer().Spend(c0, conditions.CreateCoin(merchant, 100), conditions.CreateCoin(k.Key(0).PuzzleHash, 890)),
	}
	show("1. the bundle as described", honest, k, s)

	// 2. the same claim, but the bundle also sends a second coin away;
	// every signature is still the wallet's, so the signer would sign
	sneaky := append(honest, k.Key(1).Layer().Spend(c1, conditions.CreateCoin(merchant, 5000)))
	show("2. the same claim, another bundle", sneaky, k, s)

	// 3. a bundle that only works with spends the wallet does not see: it
	// asserts a message from a coin outside it
	other := chia.Bytes32{0x99}
	needs := []chia.CoinSpend{k.Key(0).Layer().Spend(c0,
		conditions.CreateCoin(k.Key(0).PuzzleHash, 1000),
		conditions.ReceiveMessage(0b111_111, []byte("approved"), chia.Atom(other[:])))}
	show("3. a bundle that needs another spend", needs, k, s)

	// 4. a time-locked bundle: valid 3 blocks after the coin was created,
	// and for the next hour
	expiry := s.Timestamp() + 3600
	locked := []chia.CoinSpend{k.Key(1).Layer().Spend(c1,
		conditions.CreateCoin(k.Key(2).PuzzleHash, 5000),
		conditions.AssertHeightRelative(3),
		conditions.AssertBeforeSecondsAbsolute(expiry))}
	e := show("4. a time-locked bundle", locked, k, s)

	// check the locks against the chain: the coin records they depend on,
	// and the current height and time
	records := map[chia.Bytes32]rpc.CoinRecord{}
	for _, c := range e.TimeLocks.Coins {
		r, ok := s.CoinRecord(c.CoinID)
		if !ok {
			log.Fatalf("no record of coin %s", c.CoinID)
		}
		records[c.CoinID] = r
	}
	for range 3 {
		err := e.TimeLocks.Check(records, s.Height(), s.Timestamp(), false)
		fmt.Printf("   at height %d: %s\n", s.Height(), verdict(err))
		if err == nil {
			break
		}
		s.Farm()
	}
	fmt.Printf("   an hour later: %s\n", verdict(e.TimeLocks.Check(records, s.Height(), expiry, false)))

	// the wallet signs it once it has looked, and the simulator agrees
	bundle, err := sign.SpendBundle(ctx, locked, s.Network(), k)
	check(err)
	status, err := s.PushTx(bundle)
	fmt.Println("   pushed:", status, err)
}

// show explains the spends from the wallet's point of view.
func show(title string, spends []chia.CoinSpend, k *wallet.Keys, s *sim.Sim) wallet.Explanation {
	e, err := wallet.Explain(spends, k, s.Network())
	check(err)
	fmt.Println(title)
	changes := []string{"none"}
	if len(e.Changes) > 0 {
		changes = changes[:0]
	}
	for _, c := range e.Changes {
		changes = append(changes, c.String())
	}
	fmt.Printf("   changes: %s   fee: %d   signatures: %d, all the wallet's: %v\n",
		strings.Join(changes, ", "), e.Fee, len(e.Signatures), e.Mine())
	for _, c := range e.Created {
		fmt.Printf("   creates %d mojos for %s\n", c.Coin.Amount, owner(k, c.Owner))
	}
	for _, c := range e.Unmatched {
		fmt.Println("   needs a spend outside the bundle:", c.Opcode)
	}
	if t := e.TimeLocks; !t.IsZero() {
		if t.BeforeSecondsAbsolute != nil {
			fmt.Printf("   valid only before timestamp %d\n", *t.BeforeSecondsAbsolute)
		}
		for _, c := range t.Coins {
			if c.HeightRelative != nil {
				fmt.Printf("   valid only %d blocks after coin %s… was created\n", *c.HeightRelative, c.CoinID.String()[:8])
			}
		}
	}
	fmt.Println()
	return e
}

func owner(k *wallet.Keys, ph chia.Bytes32) string {
	if key, ok := k.Lookup(ph); ok {
		return fmt.Sprintf("the wallet (address %d)", key.Index)
	}
	return "someone else"
}

func verdict(err error) string {
	if err != nil {
		return "not yet valid or expired: " + sim.ErrorCode(err).String()
	}
	return "valid"
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
