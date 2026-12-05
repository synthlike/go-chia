// Package network has the constants that differ between Chia networks:
// what signatures commit to, and the address prefix.
package network

import (
	"crypto/sha256"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
)

// Network is a Chia network.
type Network struct {
	Name string
	// GenesisChallenge identifies the network.
	GenesisChallenge chia.Bytes32
	// AggSigMeAdditionalData is what AGG_SIG_ME messages end with; the other
	// AGG_SIG_* kinds hash it with their opcode.
	AggSigMeAdditionalData chia.Bytes32
	// AddressPrefix is the bech32m prefix of addresses.
	AddressPrefix string
}

var (
	// Mainnet is the Chia main network.
	Mainnet = Network{
		Name:                   "mainnet",
		GenesisChallenge:       chia.MustBytes32("ccd5bb71183532bff220ba46c268991a3ff07eb358e8255a65c30a2dce0e5fbb"),
		AggSigMeAdditionalData: chia.MustBytes32("ccd5bb71183532bff220ba46c268991a3ff07eb358e8255a65c30a2dce0e5fbb"),
		AddressPrefix:          "xch",
	}
	// Testnet11 is the current test network.
	Testnet11 = Network{
		Name:                   "testnet11",
		GenesisChallenge:       chia.MustBytes32("37a90eb5185a9c4439a91ddc98bbadce7b4feba060d50116a067de66bf236615"),
		AggSigMeAdditionalData: chia.MustBytes32("37a90eb5185a9c4439a91ddc98bbadce7b4feba060d50116a067de66bf236615"),
		AddressPrefix:          "txch",
	}
)

// AggSigAdditionalData is what a signature required by an AGG_SIG_*
// condition with opcode op ends with: AggSigMeAdditionalData for
// AGG_SIG_ME, and sha256(AggSigMeAdditionalData || op) for the kinds
// added in CHIP-11. AGG_SIG_UNSAFE has none.
func (n Network) AggSigAdditionalData(op conditions.Opcode) []byte {
	switch {
	case op == conditions.AggSigMeOp:
		return n.AggSigMeAdditionalData[:]
	case op == conditions.AggSigUnsafeOp || !op.IsAggSig():
		return nil
	}
	h := sha256.Sum256(append(n.AggSigMeAdditionalData[:], byte(op)))
	return h[:]
}
