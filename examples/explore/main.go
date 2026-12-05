// Command explore reads the real chain through a full node's RPC API,
// coinset.org's public mainnet endpoint by default. It only reads: it
// signs and pushes nothing.
//
// It prints the node's peak, then follows a coin through the chain: what
// it is (wallet.Classify, from its parent's spend), who owns it, and, if
// it is spent, the coin that continues it. The default coin is an NFT
// from go-chia's mainnet test fixtures, which it follows from its first
// coin to where the NFT is now.
//
// With -address it lists an address's unspent coins instead, found by
// puzzle hash (XCH) and by hint (CATs, NFTs, DIDs), and what each is.
//
//	go run ./examples/explore
//	go run ./examples/explore -coin 0x… -hops 5
//	go run ./examples/explore -address xch1…
//	go run ./examples/explore -node https://testnet11.api.coinset.org -address txch1…
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/synthlike/go-chia/address"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/wallet"
)

// an NFT's eve coin, from puzzles/nft/testdata/mainnet.json
const defaultCoin = "5d57c62c6dd2c81c5c61582097fd39d0d23af29856be1aacbf32ab2c422230e7"

// prefix is the address prefix owners are shown with.
var prefix = "xch"

func main() {
	url := flag.String("node", rpc.MainnetURL, "full node RPC endpoint")
	coin := flag.String("coin", defaultCoin, "coin ID to follow")
	hops := flag.Int("hops", 10, "how many spends to follow")
	addr := flag.String("address", "", "list this address's coins instead")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	node := rpc.New(*url)
	if *url == rpc.Testnet11URL {
		prefix = "txch"
	}

	st, err := node.BlockchainState(ctx)
	check(err)
	fmt.Printf("%s: peak %d, synced %v, mempool %d bundles\n\n", *url, st.Peak.Height, st.Sync.Synced, st.MempoolSize)

	if *addr != "" {
		list(ctx, node, *addr)
		return
	}
	follow(ctx, node, chia.MustBytes32(*coin), *hops)
}

// follow prints what the coin is, then the coins that continue it: for
// a singleton, its next coin; otherwise the first coin its spend creates.
func follow(ctx context.Context, node *rpc.Client, id chia.Bytes32, hops int) {
	rec, err := node.CoinRecord(ctx, id)
	check(err)
	parent, err := node.ParentSpend(ctx, rec.Coin)
	check(err)
	for i := 0; ; i++ {
		info, err := wallet.Classify(parent, rec.Coin)
		check(err)
		describe(rec, info)
		if !rec.Spent {
			fmt.Println("   unspent: this is where it is now")
			return
		}
		if i == hops {
			fmt.Printf("   … stopping after %d spends (-hops)\n", hops)
			return
		}

		// the coin's own spend, and the coin that continues it
		spend, err := node.PuzzleAndSolution(ctx, id, rec.SpentBlockIndex)
		check(err)
		children, err := node.CoinRecordsByParentIDs(ctx, []chia.Bytes32{id}, rpc.CoinQuery{IncludeSpent: true})
		check(err)
		next, ok := successor(spend, info, children)
		if !ok {
			fmt.Println("   spent, and nothing continues it")
			return
		}
		rec, parent, id = next, spend, next.Coin.ID()
	}
}

// successor picks the child that continues the coin: for a singleton the
// child with the same launcher, otherwise the first child.
func successor(spend chia.CoinSpend, info wallet.CoinInfo, children []rpc.CoinRecord) (rpc.CoinRecord, bool) {
	for _, c := range children {
		if info.Kind == wallet.KindXCH || info.Kind == wallet.KindCAT {
			return c, true
		}
		if ci, err := wallet.Classify(spend, c.Coin); err == nil && c.Coin.Amount%2 == 1 && ci.Kind != wallet.KindXCH {
			return c, true
		}
	}
	return rpc.CoinRecord{}, false
}

func describe(rec rpc.CoinRecord, info wallet.CoinInfo) {
	fmt.Printf("%s  height %d\n", rec.Coin.ID(), rec.ConfirmedBlockIndex)
	switch info.Kind {
	case wallet.KindXCH:
		fmt.Printf("   XCH, %d mojos\n", rec.Coin.Amount)
	case wallet.KindCAT:
		fmt.Printf("   CAT %s, %d mojos\n", info.ID, rec.Coin.Amount)
	default:
		fmt.Printf("   %s, launcher %s\n", info.Kind, info.ID)
	}
	if info.Owner != (chia.Bytes32{}) {
		fmt.Println("   owner:", address.Encode(info.Owner, prefix))
	}
	if n := info.NFT; n != nil {
		if md, ok := nft.ParseMetadata(n.Metadata); ok && len(md.DataURIs) > 0 {
			fmt.Println("   data:", md.DataURIs[0])
		}
		if n.Ownership != nil && n.Ownership.Owner != nil {
			fmt.Println("   assigned to DID", *n.Ownership.Owner)
		}
	}
}

// list prints the address's unspent coins and what each is.
func list(ctx context.Context, node *rpc.Client, addr string) {
	p, ph, err := address.Decode(addr)
	check(err)
	prefix = p
	byPH, err := node.CoinRecordsByPuzzleHash(ctx, ph, rpc.CoinQuery{})
	check(err)
	byHint, err := node.CoinRecordsByHint(ctx, ph, rpc.CoinQuery{})
	check(err)

	var xch uint64
	for _, r := range byPH {
		xch += r.Coin.Amount
	}
	fmt.Printf("%s: %d XCH coins, %d mojos\n", addr, len(byPH), xch)

	const max = 20
	fmt.Printf("%d coins hinted to it", len(byHint))
	if len(byHint) > max {
		fmt.Printf(", the first %d", max)
		byHint = byHint[:max]
	}
	fmt.Println(":")
	for _, r := range byHint {
		parent, err := node.ParentSpend(ctx, r.Coin)
		if err != nil {
			fmt.Printf("%s: %v\n", r.Coin.ID(), err)
			continue
		}
		info, err := wallet.Classify(parent, r.Coin)
		if err != nil {
			fmt.Printf("%s: %v\n", r.Coin.ID(), err)
			continue
		}
		describe(r, info)
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
