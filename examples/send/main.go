// Command send builds, signs, and validates an XCH payment offline.
package main

import (
	"context"
	"fmt"
	"log"
	"math/big"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	net := network.Testnet11
	aliceKey := bls.SecretKeyFromInt(big.NewInt(1)) // Public demo key.
	bobKey := bls.SecretKeyFromInt(big.NewInt(2))
	alice := standard.New(aliceKey.PublicKey())
	bob := standard.New(bobKey.PublicKey())
	bobAddress := bob.Address(net.AddressPrefix)
	_, recipient, err := address.Decode(bobAddress)
	if err != nil {
		return err
	}

	// With a node, select input coins from its coin records.
	coins := []chia.Coin{
		{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: alice.PuzzleHash(), Amount: 2_000_000_000_000},
		{ParentCoinInfo: chia.Bytes32{2}, PuzzleHash: alice.PuzzleHash(), Amount: 500_000_000_000},
	}
	const amount, fee = 1_200_000_000_000, 50_000_000
	spends, err := alice.Send(coins, []standard.Payment{{PuzzleHash: recipient, Amount: amount}}, fee, alice.PuzzleHash())
	if err != nil {
		return err
	}
	signer := sign.NewKeySigner(standard.SyntheticSecretKey(aliceKey))
	bundle, err := sign.SpendBundle(context.Background(), spends, net, signer)
	if err != nil {
		return err
	}
	result, err := sim.Validate(bundle, sim.MaxBlockCost/2, sim.MempoolMode, net)
	if err != nil {
		return err
	}

	fmt.Println("recipient:", bobAddress)
	fmt.Println("bundle:", bundle.ID())
	fmt.Println("fee in mojos:", result.Fee())
	fmt.Println("cost:", result.Cost)
	for _, coin := range result.Additions() {
		fmt.Printf("output: %d mojos to %s\n", coin.Amount, address.Encode(coin.PuzzleHash, net.AddressPrefix))
	}
	return nil
}
