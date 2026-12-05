package nft

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

func load(t *testing.T, file string, v any) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func signed(t *testing.T, spends []chia.CoinSpend, sks ...bls.SecretKey) string {
	t.Helper()
	sb, err := sign.SpendBundle(context.Background(), spends, network.Mainnet, sign.NewKeySigner(sks...))
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sb.Bytes())
}

// testdata/vectors.json holds bundles that tools/gen_vectors.py builds
// with chia-blockchain's NFT layer classes and chia_rs validates: a mint,
// a transfer and a metadata update, for an NFT with royalties and one
// without the ownership layer.
func TestLifecycle(t *testing.T) {
	type nftCase struct {
		XCHCoin     chia.Coin    `json:"xch_coin"`
		LauncherID  chia.Bytes32 `json:"launcher_id"`
		Metadata    chia.Program `json:"metadata"`
		BasisPoints uint16       `json:"royalty_basis_points"`
		Mint        string       `json:"mint"`
		Transfer    string       `json:"transfer"`
		Update      string       `json:"update"`
		Minted      chia.Coin    `json:"minted"`
		Transferred chia.Coin    `json:"transferred"`
		Updated     chia.Coin    `json:"updated"`
	}
	var v struct {
		Keys      []string     `json:"keys"`
		RoyaltyPH chia.Bytes32 `json:"royalty_puzzle_hash"`
		Royalty   nftCase      `json:"royalty"`
		Plain     nftCase      `json:"plain"`
	}
	load(t, "testdata/vectors.json", &v)
	var sks []bls.SecretKey
	for _, k := range v.Keys {
		b, _ := hex.DecodeString(k)
		sk, err := bls.SecretKeyFromBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		sks = append(sks, sk)
	}
	w0, w1 := standard.New(sks[0].PublicKey()), standard.New(sks[1].PublicKey())
	synth0, synth1 := standard.SyntheticSecretKey(sks[0]), standard.SyntheticSecretKey(sks[1])

	for name, c := range map[string]nftCase{"royalty": v.Royalty, "plain": v.Plain} {
		t.Run(name, func(t *testing.T) {
			if c.Mint == "" {
				t.Fatal("no vectors")
			}
			var royalty *Royalty
			if c.BasisPoints > 0 {
				royalty = &Royalty{PuzzleHash: v.RoyaltyPH, BasisPoints: c.BasisPoints}
			}
			m, err := Mint(w0, c.XCHCoin, c.Metadata, royalty, w1.PuzzleHash())
			if err != nil {
				t.Fatal(err)
			}
			if m.NFT.LauncherID != c.LauncherID || m.NFT.Coin != c.Minted {
				t.Fatalf("minted %s %+v, want %s %+v", m.NFT.LauncherID, m.NFT.Coin, c.LauncherID, c.Minted)
			}
			xch, err := w0.Send([]chia.Coin{c.XCHCoin}, nil, 10, w0.PuzzleHash(), m.Conditions...)
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, append(xch, m.Spends...), synth0); got != c.Mint {
				t.Error("mint bundle differs from chia-blockchain's")
			}

			spend, n, err := Transfer(w1, m.NFT, w0.PuzzleHash())
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, []chia.CoinSpend{spend}, synth1); got != c.Transfer {
				t.Error("transfer bundle differs from chia-blockchain's")
			}
			if n.Coin != c.Transferred || n.P2PuzzleHash != w0.PuzzleHash() {
				t.Fatalf("transferred %+v, want %+v", n.Coin, c.Transferred)
			}
			if again, err := FromParentSpend(spend, n.Coin); err != nil || again.Coin != n.Coin {
				t.Fatalf("FromParentSpend: %v", err)
			}

			spend, n, err = UpdateMetadata(w0, n, MetaURI, "https://example.com/1.json")
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, []chia.CoinSpend{spend}, synth0); got != c.Update {
				t.Error("update bundle differs from chia-blockchain's")
			}
			if n.Coin != c.Updated {
				t.Fatalf("updated %+v, want %+v", n.Coin, c.Updated)
			}
			md, ok := ParseMetadata(n.Metadata)
			if !ok || len(md.MetaURIs) != 1 || md.MetaURIs[0] != "https://example.com/1.json" || md.DataURIs[0] != "https://example.com/1.png" {
				t.Fatalf("metadata %+v", md)
			}
		})
	}
}

// testdata/mainnet.json holds mainnet NFTs, each with its eve spend, its
// next spend and the one after, and chia-blockchain's UncurriedNFT
// reading of the coins those spends spend.
func TestMainnet(t *testing.T) {
	type info struct {
		LauncherID  chia.Bytes32  `json:"launcher_id"`
		Metadata    chia.Program  `json:"metadata"`
		UpdaterHash chia.Bytes32  `json:"metadata_updater_hash"`
		Owner       *chia.Bytes32 `json:"owner"`
		SupportsDID bool          `json:"supports_did"`
		RoyaltyPH   *chia.Bytes32 `json:"royalty_puzzle_hash"`
		BasisPoints *uint16       `json:"royalty_basis_points"`
		P2          chia.Bytes32  `json:"p2_puzzle_hash"`
	}
	var chains []struct {
		Kind       string         `json:"kind"`
		Eve        chia.CoinSpend `json:"eve_spend"`
		Child      chia.CoinSpend `json:"child_spend"`
		Grandchild chia.CoinSpend `json:"grandchild_spend"`
		ChildInfo  info           `json:"child"`
		GrandInfo  info           `json:"grandchild"`
	}
	load(t, "testdata/mainnet.json", &chains)
	kinds := map[string]bool{}
	for _, ch := range chains {
		kinds[ch.Kind] = true
		check := func(parent, spend chia.CoinSpend, want info) {
			n, err := FromParentSpend(parent, spend.Coin)
			if err != nil {
				t.Fatalf("%s %s: %v", ch.Kind, want.LauncherID, err)
			}
			if n.LauncherID != want.LauncherID || !n.Metadata.Equal(want.Metadata) || n.MetadataUpdaterHash != want.UpdaterHash ||
				n.P2PuzzleHash != want.P2 || (n.Ownership != nil) != want.SupportsDID {
				t.Errorf("%s %s: %+v, chia reads %+v", ch.Kind, want.LauncherID, n, want)
			}
			if o := n.Ownership; o != nil {
				if (o.Owner == nil) != (want.Owner == nil) || (o.Owner != nil && *o.Owner != *want.Owner) ||
					o.Royalty.PuzzleHash != *want.RoyaltyPH || o.Royalty.BasisPoints != *want.BasisPoints {
					t.Errorf("%s %s: ownership %+v, chia reads %+v", ch.Kind, want.LauncherID, *o, want)
				}
			}
			// the parsed NFT rebuilds the puzzle the coin was spent with
			parsed, p2, ok := Parse(spend.PuzzleReveal)
			if !ok || !n.Puzzle(p2).Equal(spend.PuzzleReveal) || parsed.P2PuzzleHash != n.P2PuzzleHash {
				t.Errorf("%s %s: rebuilt puzzle differs", ch.Kind, want.LauncherID)
			}
		}
		check(ch.Eve, ch.Child, ch.ChildInfo)
		check(ch.Child, ch.Grandchild, ch.GrandInfo)
		if _, err := FromParentSpend(chia.CoinSpend{Coin: chia.Coin{PuzzleHash: puzzles.SingletonLauncherHash}}, ch.Eve.Coin); err == nil {
			t.Error("FromParentSpend accepted a launcher parent")
		}
	}
	if !kinds["did_owner"] || !kinds["no_owner"] {
		t.Errorf("fixture kinds %v", kinds)
	}
}
