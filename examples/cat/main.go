// Command cat builds and validates CAT issuance and transfer bundles offline.
package main

import (
	"context"
	"fmt"
	"log"
	"math/big"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles/cat"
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
	aliceKey := bls.SecretKeyFromInt(big.NewInt(1)) // Public demo key.
	bobKey := bls.SecretKeyFromInt(big.NewInt(2))
	alice := standard.New(aliceKey.PublicKey())
	bob := standard.New(bobKey.PublicKey())
	aliceHash, bobHash := alice.PuzzleHash(), bob.PuzzleHash()
	issueCoin := chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: aliceHash, Amount: 1_000_000}
	feeCoin := chia.Coin{ParentCoinInfo: chia.Bytes32{2}, PuzzleHash: aliceHash, Amount: 1_000_000}
	signer := sign.NewKeySigner(standard.SyntheticSecretKey(aliceKey))

	// The genesis_by_coin_id TAIL ties the asset to the issuance input.
	issued, err := cat.IssueGenesisByCoinID(alice, []chia.Coin{issueCoin}, 10_000, 0, aliceHash)
	if err != nil {
		return err
	}
	if _, err := validate(issued.Spends, signer); err != nil {
		return fmt.Errorf("issuance: %w", err)
	}
	fmt.Println("issued CAT:", issued.AssetID)

	// Hint the recipient's inner puzzle hash so a node can find the coin.
	spends, err := cat.Send(alice, []cat.Cat{issued.Cat}, []standard.Payment{standard.Hinted(bobHash, 3_000)}, aliceHash)
	if err != nil {
		return err
	}
	fee, err := alice.Send([]chia.Coin{feeCoin}, nil, 100, aliceHash)
	if err != nil {
		return err
	}
	result, err := validate(append(spends, fee...), signer)
	if err != nil {
		return fmt.Errorf("transfer: %w", err)
	}

	// A recipient can look up the hinted coin and its parent spend by RPC.
	// Here both are available from the bundle we just built.
	recipientHash := cat.PuzzleHash(issued.AssetID, bobHash)
	for _, coin := range result.Additions() {
		if coin.PuzzleHash != recipientHash {
			continue
		}
		for _, parent := range spends {
			if parent.Coin.ID() != coin.ParentCoinInfo {
				continue
			}
			received, err := cat.FromParentSpend(parent, coin)
			if err != nil {
				return err
			}
			fmt.Printf("received %d CAT mojos in %s\n", received.Coin.Amount, received.Coin.ID())
			fmt.Println("lineage parent amount:", received.Lineage.ParentAmount)
			fmt.Println("XCH fee in mojos:", result.Fee())
			return nil
		}
	}
	return fmt.Errorf("recipient's CAT output is missing")
}

func validate(spends []chia.CoinSpend, signer sign.Signer) (*sim.BundleConditions, error) {
	net := network.Testnet11
	bundle, err := sign.SpendBundle(context.Background(), spends, net, signer)
	if err != nil {
		return nil, err
	}
	return sim.Validate(bundle, sim.MaxBlockCost/2, sim.MempoolMode, net)
}
