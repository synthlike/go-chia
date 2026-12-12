package offer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

type walletJSON struct {
	XCH  []chia.Coin `json:"xch"`
	CATs []struct {
		Coin    chia.Coin    `json:"coin"`
		AssetID chia.Bytes32 `json:"asset_id"`
		Lineage struct {
			ParentParent chia.Bytes32 `json:"parent_parent_coin_info"`
			ParentInner  chia.Bytes32 `json:"parent_inner_puzzle_hash"`
			ParentAmount uint64       `json:"parent_amount"`
		} `json:"lineage"`
	} `json:"cats"`
	NFTs []struct {
		ParentSpend chia.CoinSpend `json:"parent_spend"`
		Coin        chia.Coin      `json:"coin"`
	} `json:"nfts"`
}

func (wj walletJSON) wallet(t *testing.T, layer standard.Layer) Wallet {
	t.Helper()
	w := Wallet{Layer: layer, XCH: wj.XCH}
	for _, c := range wj.CATs {
		w.CATs = append(w.CATs, cat.Cat{Coin: c.Coin, AssetID: c.AssetID, InnerPuzzleHash: layer.PuzzleHash(),
			Lineage: &cat.LineageProof{ParentParentCoinInfo: c.Lineage.ParentParent, ParentInnerPuzzleHash: c.Lineage.ParentInner, ParentAmount: c.Lineage.ParentAmount}})
	}
	for _, n := range wj.NFTs {
		got, err := nft.FromParentSpend(n.ParentSpend, n.Coin)
		if err != nil {
			t.Fatal(err)
		}
		w.NFTs = append(w.NFTs, got)
	}
	return w
}

type amountJSON struct {
	Kind   string        `json:"kind"`
	ID     *chia.Bytes32 `json:"id"`
	Amount uint64        `json:"amount"`
}

// testdata/vectors.json holds trades that tools/gen_vectors.py builds:
// the maker's and taker's spends from chia-blockchain's primitives, in
// this package's order, and the offers, their text, the offered coins and
// the completion from chia's Offer class. chia_rs validates each
// completed trade.
func TestVectors(t *testing.T) {
	var v struct {
		Keys   []string     `json:"keys"`
		Alice  walletJSON   `json:"alice"`
		Bob    walletJSON   `json:"bob"`
		ZDict  string       `json:"zdict_sha256"`
		Coins  []chia.Coin  `json:"nonce_coins"`
		Nonce  chia.Bytes32 `json:"nonce"`
		Trades []struct {
			Name     string       `json:"name"`
			Gives    []amountJSON `json:"gives"`
			Wants    []amountJSON `json:"wants"`
			MakerFee uint64       `json:"maker_fee"`
			TakerFee uint64       `json:"taker_fee"`
			Offer    string       `json:"offer"`
			Bech32   string       `json:"offer_bech32"`
			Counter  string       `json:"counter"`
			Complete string       `json:"complete"`
		} `json:"trades"`
	}
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(zdict(CompressionVersion)); hex.EncodeToString(sum[:]) != v.ZDict {
		t.Fatalf("compression dictionary differs from chia's")
	}
	reversed := slices.Clone(v.Coins)
	slices.Reverse(reversed)
	if len(v.Coins) < 2 || Nonce(v.Coins) != v.Nonce || Nonce(reversed) != v.Nonce {
		t.Fatalf("Nonce differs from chia's")
	}
	var layers [2]standard.Layer
	var signers [2]*sign.KeySigner
	for i, k := range v.Keys {
		kb, _ := hex.DecodeString(k)
		sk, err := bls.SecretKeyFromBytes(kb)
		if err != nil {
			t.Fatal(err)
		}
		layers[i] = standard.New(sk.PublicKey())
		signers[i] = sign.NewKeySigner(standard.SyntheticSecretKey(sk))
	}
	alice, bob := v.Alice.wallet(t, layers[0]), v.Bob.wallet(t, layers[1])
	assets := func(as []amountJSON) []Amount {
		var r []Amount
		for _, a := range as {
			switch a.Kind {
			case "xch":
				r = append(r, Amount{XCH, a.Amount})
			case "cat":
				r = append(r, Amount{CAT(*a.ID), a.Amount})
			case "nft":
				for _, n := range slicesConcat(alice.NFTs, bob.NFTs) {
					if n.LauncherID == *a.ID {
						r = append(r, Amount{NFT(n), a.Amount})
					}
				}
			}
		}
		return r
	}
	if len(v.Trades) == 0 {
		t.Fatal("no trades")
	}
	ctx := context.Background()
	for _, tr := range v.Trades {
		t.Run(tr.Name, func(t *testing.T) {
			u, err := Make(alice, assets(tr.Gives), assets(tr.Wants), tr.MakerFee)
			if err != nil {
				t.Fatal(err)
			}
			o, err := u.Sign(ctx, network.Mainnet, signers[0])
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(o.Bytes()); got != tr.Offer {
				t.Fatal("offer differs from chia-blockchain's")
			}

			// what it gives, asks for and pays the farmer
			offered, _, err := o.Offered()
			if err != nil {
				t.Fatal(err)
			}
			for _, g := range assets(tr.Gives) {
				if offered[g.Asset.ID] != g.Amount {
					t.Errorf("offers %d of %s, want %d", offered[g.Asset.ID], g.Asset, g.Amount)
				}
			}
			requested, err := o.RequestedAmounts()
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range assets(tr.Wants) {
				if requested[w.Asset.ID] != w.Amount {
					t.Errorf("asks for %d of %s, want %d", requested[w.Asset.ID], w.Asset, w.Amount)
				}
			}
			if len(offered) != len(tr.Gives) || len(requested) != len(tr.Wants) {
				t.Errorf("offers %v, asks for %v", offered, requested)
			}
			if fee, err := o.Fee(); err != nil || fee != tr.MakerFee {
				t.Errorf("Fee = %d, %v; want %d", fee, err, tr.MakerFee)
			}

			// chia's text decodes to the same offer, and ours round-trips
			decoded, err := Decode(tr.Bech32)
			if err != nil || !bytes.Equal(decoded.Bytes(), o.Bytes()) {
				t.Fatalf("Decode(chia's text): %v", err)
			}
			text := o.Encode()
			if !strings.HasPrefix(text, "offer1") {
				t.Fatalf("text %.20s...", text)
			}
			if again, err := Decode(text); err != nil || again.ID() != o.ID() {
				t.Fatalf("Decode(Encode): %v", err)
			}

			u, err = Take(decoded, bob, tr.TakerFee)
			if err != nil {
				t.Fatal(err)
			}
			counter, err := u.Sign(ctx, network.Mainnet, signers[1])
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(counter.Bytes()); got != tr.Counter {
				t.Fatal("counter-offer differs from chia-blockchain's")
			}
			both, err := Aggregate(decoded, counter)
			if err != nil {
				t.Fatal(err)
			}
			ph := layers[1].PuzzleHash()
			sb, err := both.Complete(&ph)
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(sb.Bytes()); got != tr.Complete {
				t.Fatal("completed trade differs from chia-blockchain's")
			}
			// the offer alone cannot be completed
			if _, err := decoded.Complete(&ph); err == nil {
				t.Error("completed an offer without its counter-offer")
			}
		})
	}
}

func slicesConcat(a, b []nft.NFT) []nft.NFT { return append(append([]nft.NFT{}, a...), b...) }

func TestCompression(t *testing.T) {
	data := bytes.Repeat([]byte("settlement payments "), 1000)
	c := Compress(data)
	if c[0] != 0 || c[1] != CompressionVersion || len(c) > len(data)/10 {
		t.Fatalf("compressed to %d bytes, version %x", len(c), c[:2])
	}
	got, err := Decompress(c)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Decompress: %v", err)
	}
	if _, err := Decompress([]byte{0, 7, 1, 2}); err == nil {
		t.Error("a future version decompressed")
	}
	// a bomb: more than 6 MiB of zeros
	if _, err := Decompress(Compress(make([]byte, maxDecompressed+1))); err == nil {
		t.Error("decompressed past the limit")
	}
}

func TestOfferValidation(t *testing.T) {
	// Announcement must not panic on empty payments slice.
	_ = Announcement(XCH, nil)

	// FromSpendBundle must reject mismatched PuzzleReveal.TreeHash() != Coin.PuzzleHash.
	puz := chia.Int(1)
	bad := chia.SpendBundle{
		CoinSpends: []chia.CoinSpend{{
			Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: chia.Bytes32{2}, Amount: 1},
			PuzzleReveal: puz,
			Solution:     chia.Nil,
		}},
	}
	if _, err := FromSpendBundle(bad); err == nil {
		t.Error("FromSpendBundle accepted mismatched puzzle reveal")
	}
}
