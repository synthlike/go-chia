# go-chia

A Go library for building and signing Chia transactions: coins, spend
bundles, BLS signatures, conditions, addresses, and drivers for the
standard wallet puzzle, CATs, singletons, NFTs, DIDs, clawbacks and
offers. It includes a full node RPC client, tools for reviewing spends
before signing, and an in-memory simulator for testing transactions.

It is meant for server applications that talk to a full node, such as a
hosted endpoint like [coinset.org](https://www.coinset.org). It derives
keys from a mnemonic as chia's keychain does, but has no wallet
database: the application decides which coins to spend, and a
`sign.Signer` that it supplies (in-memory keys, an HSM, or a remote
service) signs.

## Installation

Requires Go 1.27 or newer.

```sh
go get github.com/synthlike/go-chia
```

## Packages

| Package | What it does |
| --- | --- |
| `chia` | `Bytes32`, `Coin` and coin IDs, `Program` (serialized CLVM: build, read, tree hash, curry, uncurry, run), `CoinSpend`, `SpendBundle` (streamable bytes, ID, JSON) |
| `bls` | BLS12-381 keys and signatures in Chia's augmented scheme: sign, verify, aggregate, key generation, hardened and unhardened derivation, fingerprints |
| `keys` | BIP-0039 mnemonics, seeds and master keys, and the keys at chia's derivation paths: wallet (hardened, unhardened, and public keys from the master public key), farmer, pool, local, plot NFT |
| `conditions` | Condition opcodes, constructors such as `CreateCoin` and `AggSigMe`, parsing, announcement IDs |
| `network` | Mainnet and testnet11 constants, and the additional data that `AGG_SIG_*` messages need |
| `address` | bech32m `xch1…`/`txch1…` addresses, and bech32m of any length |
| `puzzles` | The compiled puzzles go-chia spends, embedded, with their hashes |
| `puzzles/standard` | The standard puzzle: synthetic keys, puzzle hashes, addresses, solutions, and `Send` for XCH payments |
| `puzzles/cat` | CAT2: puzzle hashes, lineage proofs from the parent spend, ring spends, sending, issuing with the genesis_by_coin_id and everything_with_signature TAILs, and issuing and melting with a singleton (CHIP-0040) |
| `puzzles/singleton` | singleton_top_layer v1.1: launching, spending, following, melting, and p2_singleton claims |
| `puzzles/nft` | NFT1: minting, transfers, metadata updates, royalties, assigning to a DID, and following an NFT from its parent's spend |
| `puzzles/clawback` | Clawback v2 (CHIP-0044): payments the sender can claw back until a deadline, for XCH and CATs |
| `puzzles/did` | DID1 (CHIP-0004): creating, transfers, metadata updates, approving NFTs, and following a DID from its parent's spend |
| `offer` | Offers: making, `offer1…` text, taking, aggregating and completing trades of XCH, CATs and NFTs, with royalties |
| `wallet` | A wallet's derived keys (lookup by puzzle hash, a signer for them, watch-only), discovering the indices in use, classifying coins (XCH, CAT, NFT, DID, singleton, clawback), and explaining what a bundle does to the wallet before signing it |
| `sign` | Finds the signatures a bundle needs, signs through a `Signer`, and verifies |
| `rpc` | Client for the full node RPC API: coin records, spends, fee estimates, `push_tx` |
| `sim` | In-memory coin set, mempool, block farming and an HTTP handler for testing drivers and RPC callers locally |

Runnable programs for the common tasks are in [examples](examples/README.md).

## Sending XCH

```go
ctx := context.Background()
node := rpc.New(rpc.MainnetURL)

master, err := keys.MasterFromMnemonic("abandon ability able …") // 24 words
sk := keys.WalletUnhardened(master, 0) // the wallet's first address
wallet := standard.New(sk.PublicKey())
fmt.Println(wallet.Address(network.Mainnet.AddressPrefix))

records, err := node.CoinRecordsByPuzzleHash(ctx, wallet.PuzzleHash(), rpc.CoinQuery{})
// choose coins; here, all of them
var coins []chia.Coin
for _, r := range records {
	coins = append(coins, r.Coin)
}

_, to, err := address.Decode("xch1…")
spends, err := wallet.Send(coins, []standard.Payment{{PuzzleHash: to, Amount: 1_000_000}}, 50_000, wallet.PuzzleHash())

// the standard puzzle signs with the synthetic key
signer := sign.NewKeySigner(standard.SyntheticSecretKey(sk))
bundle, err := sign.SpendBundle(ctx, spends, network.Mainnet, signer)
status, err := node.PushTx(ctx, bundle) // rpc.StatusSuccess
```

A watch-only wallet or an indexer derives the same addresses from the
master public key alone, with `keys.WalletPublicKey(masterPK, i)`.

## Wallets

`wallet.Keys` holds derived wallet keys and can sign requests for keys it
holds. `wallet.Discover` scans puzzle hashes and hints, including spent
coins, until it reaches the given gap of unused indices. A watch-only
wallet can derive unhardened addresses from the master public key.

```go
k := wallet.FromMaster(master) // or wallet.WatchOnly(masterPK)
used, err := wallet.Discover(ctx, node, k, 100) // one past the highest used index, or 0

// a coin found by puzzle hash or hint: what is it, and whose?
parent, err := node.ParentSpend(ctx, r.Coin)
info, err := wallet.Classify(parent, r.Coin) // info.Kind, info.ID, info.Owner, info.Clawback
mine := k.Owns(info.Owner)

// a bundle someone else built, such as a service's or a counterparty's
e, err := wallet.Explain(bundle.CoinSpends, k, network.Mainnet)
for _, c := range e.Changes {
	fmt.Println(c) // e.g. -301000 XCH, +250 CAT 7108…
}
// e.Fee, e.Supply (CAT issuances and melts), e.Unmatched (announcements,
// messages and the like that need spends outside the bundle),
// e.TimeLocks (heights, times and coin records it depends on; check them
// with e.TimeLocks.Check), e.Signatures (and whether each is the wallet's)
```

For a bundle built by a third party, compare the explanation with the
intended payments and fee before signing. Check input coin records against
the node and resolve any dependencies on other spends. For a complete
bundle, `sim.Validate` checks reveal hashes, cost and conditions under
the selected rules. Pass `sim.DontValidateSignature` to skip signature
verification before signing. Relative time locks and whether coins exist
or are already spent depend on the chain state.

## Sending a CAT

CAT coins are found by hint, the receiver's inner puzzle hash. Spending
one needs its parent's spend for the lineage proof:

```go
records, err := node.CoinRecordsByHint(ctx, wallet.PuzzleHash(), rpc.CoinQuery{})
var cats []cat.Cat
for _, r := range records {
	parent, err := node.ParentSpend(ctx, r.Coin)
	c, err := cat.FromParentSpend(parent, r.Coin)
	if err != nil || c.AssetID != assetID {
		continue // not a CAT, or another asset
	}
	cats = append(cats, c)
}

spends, err := cat.Send(wallet, cats, []standard.Payment{standard.Hinted(to, 1000)}, wallet.PuzzleHash())
// a fee comes from an XCH coin in the same bundle
fee, err := wallet.Send(xchCoins, nil, 50_000, wallet.PuzzleHash())
bundle, err := sign.SpendBundle(ctx, append(spends, fee...), network.Mainnet, signer)
```

`cat.IssueGenesisByCoinID` and `cat.IssueEverythingWithSignature` issue
new CATs; `cat.SpendAll` spends CATs with any inner puzzles.

With the everything_with_singleton TAIL (CHIP-0040) a singleton, such as
a DID, controls the supply: it approves each issuance or melt with a
message, which its spend in the same bundle outputs.

```go
tail := cat.SingletonTail{LauncherID: d.LauncherID} // a nonce tells apart its CATs
iss, approval, err := cat.IssueEverythingWithSingleton(wallet, tail, d.InnerPuzzleHash(), xchCoins, 1000, fee, wallet.PuzzleHash())
didSpend, d, err := did.Message(wallet, d, approval)
bundle, err := sign.SpendBundle(ctx, append(iss.Spends, didSpend), network.Mainnet, signer)

// later, melt 300 mojos of a coin (or issue more, with a positive delta)
spends, approval, err := cat.ChangeSupplyWithSingleton(wallet, c, tail, d.InnerPuzzleHash(), -300)
```

## Singletons

```go
l, err := singleton.Launch(xchCoins[0], wallet.PuzzleHash(), 1, nil)
spends, err := wallet.Send(xchCoins, nil, fee, wallet.PuzzleHash(), l.Conditions...)
spends = append(spends, l.LauncherSpend)
s := l.Singleton

// later: spend it, keeping the same owner
spend, err := singleton.Spend(s, wallet.Puzzle(),
	standard.Solution(conditions.CreateCoin(wallet.PuzzleHash(), 1)))
next, err := singleton.Next(spend, chia.Bytes32{})
```

`singleton.ClaimP2` collects coins paid to `singleton.P2PuzzleHash`, and
`singleton.Melt` destroys a singleton.

## NFTs

```go
meta := nft.Metadata{DataURIs: []string{"https://example.com/a.png"}, DataHash: hash[:]}
m, err := nft.Mint(wallet, xchCoins[0], meta.Program(),
	&nft.Royalty{PuzzleHash: artist, BasisPoints: 500}, wallet.PuzzleHash())
spends, err := wallet.Send(xchCoins, nil, fee, wallet.PuzzleHash(), m.Conditions...)
spends = append(spends, m.Spends...)

// later: send it on, or add a URI to its metadata
spend, next, err := nft.Transfer(wallet, m.NFT, receiver)
// alternatively, update the original NFT's metadata
spend, next, err = nft.UpdateMetadata(wallet, m.NFT, nft.MetaURI, "https://example.com/a.json")
```

A wallet that finds an NFT coin by hint reads it with
`nft.FromParentSpend`, which applies the parent spend's metadata update
and owner change.

## DIDs

```go
c, err := did.Create(wallet, xchCoins[0], did.Metadata(did.Field{Key: "name", Value: "alice"}), nil, 0)
spends, err := wallet.Send(xchCoins, nil, fee, wallet.PuzzleHash(), c.Conditions...)
spends = append(spends, c.Spends...)

// assign an NFT to the DID: the DID approves it in the same bundle
approve, d, err := did.ApproveNFTs(wallet, c.DID, n.LauncherID)
inner := c.DID.InnerPuzzleHash() // before the approving spend
assign, n2, err := nft.SetDID(wallet, n, &c.DID.LauncherID, &inner)
```

`did.Transfer` gives a DID to another puzzle hash, and
`did.UpdateMetadata` changes its metadata with a second spend that
reveals the change, as the reference wallet does, so that
`did.FromParentSpend` can follow it. Recovery lists are kept, but
recovery spends are not driven: the reference wallet no longer makes
them.

## Clawbacks

```go
// alice sends bob 1000 mojos that she can claw back for an hour
c := clawback.Clawback{Sender: alice.PuzzleHash(), Receiver: bob.PuzzleHash(),
	Seconds: uint64(time.Now().Unix()) + 3600, Amount: 1000}
spends, err := alice.Send(xchCoins, nil, fee, alice.PuzzleHash(), c.CreateCoin())

// bob finds the coin by hint and rebuilds the clawback from its parent
c, err = clawback.FromParentSpend(parentSpend, coin)

s, err := c.Recover(alice)   // alice, before it expires
s, err = c.Finish(bob)       // bob, after
s = c.PushThrough()          // anyone, after, with no signature
spend := s.CoinSpend(coin)
```

For a CAT, set `Hinted`, put `c.CreateCoin()` among `cat.Send`'s extra
conditions, and use the `Spend` as the CAT's inner puzzle and solution.
The sender can also call `Force` before expiry to pay the receiver
immediately.

## Offers

```go
// alice offers 300 mojos of a CAT for 0.05 XCH
w := offer.Wallet{Layer: alice, XCH: xchCoins, CATs: catCoins}
u, err := offer.Make(w, []offer.Amount{{Asset: offer.CAT(assetID), Amount: 300}},
	[]offer.Amount{{Asset: offer.XCH, Amount: 50_000_000_000}}, fee)
o, err := u.Sign(ctx, network.Mainnet, signer)
text := o.Encode() // offer1...

// bob decodes the offer, checks its terms, then takes it
o, err = offer.Decode(text)
offered, _, err := o.Offered()
requested, err := o.RequestedAmounts()
// compare offered and requested with the agreed amounts before accepting
sb, err := offer.Accept(ctx, o, bobWallet, fee, network.Mainnet, bobSigner)
```

An NFT with royalties trades as the reference wallet trades it: its
spend states the price, and the buyer pays the royalty through a
settlement coin. `Make` and `Take` spend every coin of the given assets
in the wallet; choosing those coins is up to the application.

`Complete` spends every settlement coin the offer leaves. Whatever is
offered beyond what is requested, including all of an asset that is
offered and not requested, goes to the puzzle hash it is given, without
a memo.

## Testing with the simulator

`sim.Sim` is an in-memory coin set with a mempool. It runs puzzles,
checks conditions, signatures and time locks with chia's rules, and
rejects bundles with the error code a node would report:

```go
s := sim.New() // mainnet rules, at height 10,000,000
coin := s.Mint(wallet.PuzzleHash(), 1_000_000)

spends, err := wallet.Send([]chia.Coin{coin}, payments, 0, wallet.PuzzleHash())
bundle, err := sign.SpendBundle(ctx, spends, s.Network(), signer)
status, err := s.PushTx(bundle) // rpc.StatusSuccess if admitted

block := s.Farm() // the next block, from the mempool
records := s.CoinRecordsByHint(wallet.PuzzleHash(), rpc.CoinQuery{})
```

A bundle waiting for a future height, or blocked by a mempool conflict it
cannot replace, returns `rpc.StatusPending` with the reason as an error.
The simulator retries it after each block.

`Sim.Handler` serves coin queries, transaction submission and other
supported full node RPC calls through `rpc.Client`. It also adds a
`farm_block` endpoint for tests.

```go
srv := httptest.NewServer(s.Handler())
node := rpc.New(srv.URL)
records, err := node.CoinRecordsByHint(ctx, wallet.PuzzleHash(), rpc.CoinQuery{})
err = node.Call(ctx, "farm_block", map[string]any{"blocks": 1}, nil)
```

`sim.Validate` runs the stateless checks. The simulator follows each
network's fork heights (`sim.NetworkForks`), hard fork 2 included: past
it, a bundle's bytes cost what its interned spend list does. It checks
spend bundles; it doesn't build hard fork 2's block generators. Its
unbounded mempool supports replace-by-fee and omits eviction,
identical-spend deduplication and singleton fast-forwarding.

## How it is tested

Run the local suite with `go test ./...`. Puzzle execution uses
[go-clvm](https://github.com/synthlike/go-clvm).

The tests compare go-chia against chia-blockchain and chia_rs rather than
against itself:

- `tools/gen_vectors.py` uses [chia-blockchain](https://github.com/Chia-Network/chia-blockchain) and chia_rs to
  write each package's `testdata`. These cover coin IDs, tree hashes,
  curry, BLS keys and signatures, spend bundle bytes and JSON,
  conditions, addresses, puzzle hashes, synthetic keys, `AGG_SIG_*`
  messages, mnemonics, seeds and the keys at chia's derivation paths. They also include signed bundles for standard sends, CAT
  issuance and transfers, issuances and melts a singleton approves
  (CHIP-0040), singleton launches, transfers and p2_singleton
  claims, NFT mints, transfers and metadata updates, DID creation,
  transfers, metadata updates and NFT assignment, and four trades
  through offers, at every stage from the offer to the completed trade,
  which chia's `Offer` class completes. Each complete bundle passes
  chia_rs's `validate_clvm_and_signature`, and go-chia must build it byte
  for byte.
- Clawback puzzles and the solutions of all four spend paths are
  compared with chia-wallet-sdk's `ClawbackV2`, the reference
  implementation of CHIP-0044, through `tools/clawback-vectors` (Rust,
  pinned to an SDK commit); chia-blockchain has no clawback v2 driver.
- The simulator's validator and time-lock check are compared with
  chia_rs on about 6000 random bundles, valid and broken, under mempool
  and consensus rules: every verdict, error code, cost and condition
  must match. The same bundles, and chia_rs's 92 test bundles of
  mainnet spends, are compared under hard fork 2's rules through
  `tools/hf2-vectors` (Rust, pinned to a chia_rs commit). Its end-to-end
  tests run the drivers' bundles through it.
- Real mainnet spends, recorded from coinset.org, check CAT and
  singleton lineage proofs, NFT parsing (with and without a DID owner)
  against chia's `UncurriedNFT`, DID parsing and following against chia's
  `DIDRecoveryPuzzle`, and the RPC client's decoding.
- `CHIA_RPC_URL=https://api.coinset.org go test -run Live ./rpc` runs the
  client against a live node.

Regenerate the vectors with a Python environment that has chia_rs,
clvm, clvm_tools, chia_puzzles_py and the modules chia-blockchain's
wallet and keychain code imports (chialisp, importlib_resources, filelock,
pyyaml, bitstring, keyring, cryptography, watchdog, colorama):

```sh
python -I tools/gen_vectors.py /path/to/chia-blockchain .
```

and the clawback vectors with a Rust toolchain:

```sh
cargo run --manifest-path tools/clawback-vectors/Cargo.toml > puzzles/clawback/testdata/sdk.json
```

## Not covered

- Keys: mnemonic passphrases, which chia does not use.
- `wallet.Explain` identifies clawbacks created by the bundle. Classify
  an existing clawback using its parent spend and `wallet.Classify`.
- Coin selection, fee choice and tracking pending transactions are up to
  the application; `rpc.Client.FeeEstimate` helps with fees.
- There are no drivers yet for vaults, the original clawback, or the v1.0
  singletons that pool plot NFTs use. `chia.Program` and `conditions`
  are enough to spend them by hand.
- DID recovery spends are not driven.
- Offers do not trade DIDs themselves (an NFT assigned to a DID sells,
  and arrives with no DID), nor two royalties of the same amount to the
  same address in one trade (chia pays those through extra generations
  of settlement coins). Cancelling an offer is spending its coins, which
  has no helper.

## License

Apache License 2.0; see [LICENSE](LICENSE). The compiled puzzles come
from [chia_puzzles](https://github.com/Chia-Network/chia_puzzles); see
[NOTICE](NOTICE).
