// Command send sends XCH the way an application talks to a full node:
// it finds the wallet's coins over RPC, builds a payment with change and
// a fee, signs it, and pushes it.
//
// The node here is the simulator, served over HTTP with the full node's
// RPC API, so the program runs offline. Against a real node, use
// rpc.New(rpc.MainnetURL) (or another endpoint) and network.Mainnet, and
// skip the minting and farming.
//
//	go run ./examples/send
package main

import (
	"context"
	"fmt"
	"log"
	"net/http/httptest"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
	"github.com/synthlike/go-chia/wallet"
)

const mojosPerXCH = 1_000_000_000_000

func main() {
	ctx := context.Background()

	// a simulated node, and a client for it
	s := sim.New()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	node := rpc.New(srv.URL)
	net := s.Network() // network.Mainnet against mainnet

	alice := mustWallet("hungry subway charge exit turkey maid deny message bounce worry sustain wrist")
	bob := mustWallet("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	aliceAddr := alice.Key(0).PuzzleHash
	bobAddr := address.Encode(bob.Key(0).PuzzleHash, net.AddressPrefix)

	// alice's coins, which a faucet would have sent her
	s.Mint(aliceAddr, 2*mojosPerXCH)
	s.Mint(aliceAddr, mojosPerXCH/2)
	farm(ctx, node)
	fmt.Println("alice:", xch(balance(ctx, node, aliceAddr)))

	// pay bob 1.2 XCH from alice's coins, with a fee; the change goes to
	// her next address
	records, err := node.CoinRecordsByPuzzleHash(ctx, aliceAddr, rpc.CoinQuery{})
	check(err)
	var coins []chia.Coin
	for _, r := range records {
		coins = append(coins, r.Coin)
	}
	_, to, err := address.Decode(bobAddr)
	check(err)
	const amount, fee = 1_200_000_000_000, 50_000_000
	spends, err := alice.Key(0).Layer().Send(coins, []standard.Payment{{PuzzleHash: to, Amount: amount}}, fee, alice.Key(1).PuzzleHash)
	check(err)

	// wallet.Keys finds and signs with the keys the spends need
	bundle, err := sign.SpendBundle(ctx, spends, net, alice)
	check(err)
	fmt.Printf("\nsending %s to %s, fee %s: bundle %s\n", xch(amount), bobAddr, xch(fee), bundle.ID())
	status, err := node.PushTx(ctx, bundle)
	check(err)
	fmt.Println("push_tx:", status)
	farm(ctx, node)

	fmt.Println("\nafter the block:")
	fmt.Println("  alice, address 0:", xch(balance(ctx, node, aliceAddr)))
	fmt.Println("  alice, address 1:", xch(balance(ctx, node, alice.Key(1).PuzzleHash)))
	fmt.Println("  bob:             ", xch(balance(ctx, node, bob.Key(0).PuzzleHash)))

	// pushing the same coins again is a double spend
	_, err = node.PushTx(ctx, bundle)
	fmt.Println("\npushing it again:", err)
}

func mustWallet(mnemonic string) *wallet.Keys {
	master, err := keys.MasterFromMnemonic(mnemonic)
	check(err)
	k := wallet.FromMaster(master)
	k.Derive(2)
	return k
}

// farm asks the simulator for a block, through its farm_block route.
func farm(ctx context.Context, node *rpc.Client) {
	check(node.Call(ctx, "farm_block", map[string]any{"blocks": 1}, nil))
}

func balance(ctx context.Context, node *rpc.Client, ph chia.Bytes32) uint64 {
	records, err := node.CoinRecordsByPuzzleHash(ctx, ph, rpc.CoinQuery{})
	check(err)
	var total uint64
	for _, r := range records {
		total += r.Coin.Amount
	}
	return total
}

func xch(mojos uint64) string {
	return fmt.Sprintf("%d.%012d XCH", mojos/mojosPerXCH, mojos%mojosPerXCH)
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
