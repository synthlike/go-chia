// Command keys derives a wallet from a mnemonic, as chia's keychain does:
// its fingerprint, its first addresses, and the same addresses from the
// master public key alone, as a watch-only wallet or an indexer would.
//
//	go run ./examples/keys          # a fixed demo mnemonic
//	go run ./examples/keys -new     # a fresh random mnemonic
//
// The demo mnemonic is public: never send funds to its addresses.
package main

import (
	"flag"
	"fmt"
	"log"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/keys"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/wallet"
)

const demoMnemonic = "hungry subway charge exit turkey maid deny message bounce worry sustain wrist"

func main() {
	fresh := flag.Bool("new", false, "generate a new 24-word mnemonic")
	flag.Parse()

	mnemonic := demoMnemonic
	if *fresh {
		var err error
		if mnemonic, err = keys.GenerateMnemonic(); err != nil {
			log.Fatal(err)
		}
	}
	master, err := keys.MasterFromMnemonic(mnemonic)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("mnemonic:   ", mnemonic)
	// chia names keys by the fingerprint of the master public key
	fmt.Println("fingerprint:", master.PublicKey().Fingerprint())

	// the wallet's usual addresses are its unhardened keys' standard
	// puzzles, at indices 0, 1, 2, ...
	k := wallet.FromMaster(master)
	k.Derive(3)
	fmt.Println("\naddresses (mainnet, testnet11):")
	for i := range uint32(3) {
		key := k.Key(i)
		fmt.Printf("  %d  %s\n     %s\n", i,
			address.Encode(key.PuzzleHash, network.Mainnet.AddressPrefix),
			address.Encode(key.PuzzleHash, network.Testnet11.AddressPrefix))
	}

	// a watch-only wallet gets the same addresses from the master public
	// key, but cannot sign
	w := wallet.WatchOnly(master.PublicKey())
	w.Derive(3)
	same := true
	for i := range uint32(3) {
		same = same && w.Key(i).PuzzleHash == k.Key(i).PuzzleHash
	}
	fmt.Printf("\nwatch-only: same addresses %v, can sign %v\n", same, w.CanSign())

	// from an address back to the key that owns it
	_, ph, err := address.Decode(address.Encode(k.Key(2).PuzzleHash, "xch"))
	if err != nil {
		log.Fatal(err)
	}
	if key, ok := k.Lookup(ph); ok {
		fmt.Printf("address 2 belongs to index %d (hardened %v)\n", key.Index, key.Hardened)
	}
}
