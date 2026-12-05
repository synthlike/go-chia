# Examples

Small programs that each show one part of go-chia. Run them from the
repository root with `go run ./examples/<name>`.

All but `explore` run offline against the simulator (`sim`), which
checks bundles the way a full node's mempool does, so they need no node
and no funds. `explore` reads mainnet through coinset.org's public RPC
endpoint; it only reads.

| Example | What it shows |
| --- | --- |
| [keys](keys/main.go) | A wallet from a mnemonic: fingerprint, addresses, a watch-only wallet from the master public key, and looking up an address's key |
| [send](send/main.go) | Sending XCH through `rpc.Client`: finding coins, a payment with change and a fee, signing, `push_tx`, and a double spend rejected. The node is the simulator served over HTTP; swap in `rpc.MainnetURL` and `network.Mainnet` for a real one |
| [review](review/main.go) | `wallet.Explain` before signing a bundle someone else built: the real net change, spends the bundle depends on, and time locks checked against the chain |
| [cat](cat/main.go) | Issuing a CAT, sending some with a hint and a fee, and the receiver finding it by hint and spending it |
| [offer](offer/main.go) | Trading XCH for a CAT: making and signing an offer, its `offer1…` text, decoding and checking it, accepting it, and what each side sees |
| [clawback](clawback/main.go) | Payments the sender can claw back until a deadline: clawed back before it, claimed by the receiver after it |
| [explore](explore/main.go) | Reading mainnet: the node's peak, following an NFT from its first coin to where it is now, or listing an address's coins (`-address xch1…`) and what each is |

The examples use public demo mnemonics. Never send funds to their
addresses.
