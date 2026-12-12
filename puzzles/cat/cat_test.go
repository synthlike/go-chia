package cat

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

// testdata/vectors.json holds spend bundles built with chia-blockchain's
// cat_utils and validated by chia_rs, through tools/gen_vectors.py. They
// use the keys bls.key_gen(0x11 * 32) (the owner) and key_gen(0x22 * 32).
type issuanceVector struct {
	XCHCoin chia.Coin    `json:"xch_coin"`
	AssetID chia.Bytes32 `json:"asset_id"`
	Bundle  string       `json:"bundle"`
	TailPK  string       `json:"tail_pk"`
}

type vectors struct {
	GenesisByCoinID         issuanceVector `json:"genesis_by_coin_id"`
	EverythingWithSignature issuanceVector `json:"everything_with_signature"`
	Transfer                struct {
		AssetID chia.Bytes32 `json:"asset_id"`
		Parents []chia.Coin  `json:"parents"`
		Coins   []chia.Coin  `json:"coins"`
		Bundle  string       `json:"bundle"`
	} `json:"transfer"`
}

func load(t *testing.T) vectors {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// keys are the owner's and the other key's secret keys.
func keys(t *testing.T) (bls.SecretKey, bls.SecretKey) {
	// AugSchemeMPL.key_gen of 0x11 * 32 and 0x22 * 32, from the standard
	// package's vectors
	b0, _ := hex.DecodeString(readKey(t, 0))
	b1, _ := hex.DecodeString(readKey(t, 1))
	sk0, err0 := bls.SecretKeyFromBytes(b0)
	sk1, err1 := bls.SecretKeyFromBytes(b1)
	if err0 != nil || err1 != nil {
		t.Fatal(err0, err1)
	}
	return sk0, sk1
}

func readKey(t *testing.T, i int) string {
	b, err := os.ReadFile("../standard/testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Keys []struct{ SK string } }
	json.Unmarshal(b, &v)
	return v.Keys[i].SK
}

func signed(t *testing.T, spends []chia.CoinSpend, sks ...bls.SecretKey) string {
	sb, err := sign.SpendBundle(context.Background(), spends, network.Mainnet, sign.NewKeySigner(sks...))
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sb.Bytes())
}

func TestIssue(t *testing.T) {
	v := load(t)
	sk0, sk1 := keys(t)
	layer := standard.New(sk0.PublicKey())
	synth := standard.SyntheticSecretKey(sk0)

	iss, err := IssueGenesisByCoinID(layer, []chia.Coin{v.GenesisByCoinID.XCHCoin}, 1000, 10, layer.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	if iss.AssetID != v.GenesisByCoinID.AssetID {
		t.Errorf("genesis_by_coin_id asset %s, want %s", iss.AssetID, v.GenesisByCoinID.AssetID)
	}
	if got := signed(t, iss.Spends, synth); got != v.GenesisByCoinID.Bundle {
		t.Errorf("genesis_by_coin_id bundle differs from chia-blockchain's")
	}
	if iss.Cat.Coin.Amount != 1000 || iss.Cat.InnerPuzzleHash != layer.PuzzleHash() || iss.Cat.Lineage == nil {
		t.Errorf("issued CAT = %+v", iss.Cat)
	}

	iss, err = IssueEverythingWithSignature(layer, sk1.PublicKey(), []chia.Coin{v.EverythingWithSignature.XCHCoin}, 1000, 10, layer.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	if iss.AssetID != v.EverythingWithSignature.AssetID {
		t.Errorf("everything_with_signature asset %s, want %s", iss.AssetID, v.EverythingWithSignature.AssetID)
	}
	if got := signed(t, iss.Spends, synth, sk1); got != v.EverythingWithSignature.Bundle {
		t.Errorf("everything_with_signature bundle differs from chia-blockchain's")
	}
	// without the TAIL key the bundle cannot be signed
	if _, err := sign.SpendBundle(context.Background(), iss.Spends, network.Mainnet, sign.NewKeySigner(synth)); err == nil {
		t.Error("signed without the TAIL key")
	}
}

func TestTransfer(t *testing.T) {
	v := load(t)
	sk0, sk1 := keys(t)
	owner := standard.New(sk0.PublicKey())
	receiver := standard.New(sk1.PublicKey())
	var cats []Cat
	for i, c := range v.Transfer.Coins {
		p := v.Transfer.Parents[i]
		cats = append(cats, Cat{
			Coin: c, AssetID: v.Transfer.AssetID, InnerPuzzleHash: owner.PuzzleHash(),
			Lineage: &LineageProof{p.ParentCoinInfo, owner.PuzzleHash(), p.Amount},
		})
	}
	spends, err := Send(owner, cats, []standard.Payment{standard.Hinted(receiver.PuzzleHash(), 700)}, owner.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	if got := signed(t, spends, standard.SyntheticSecretKey(sk0)); got != v.Transfer.Bundle {
		t.Errorf("transfer bundle differs from chia-blockchain's")
	}

	// the receiver finds its coin from the spend that created it
	children, err := Children(spends[0])
	if err != nil || len(children) != 2 {
		t.Fatalf("Children = %v, %v", children, err)
	}
	got, err := FromParentSpend(spends[0], children[0].Coin)
	if err != nil {
		t.Fatal(err)
	}
	if got.InnerPuzzleHash != receiver.PuzzleHash() || got.Coin.Amount != 700 || got.AssetID != v.Transfer.AssetID ||
		*got.Lineage != (LineageProof{cats[0].Coin.ParentCoinInfo, owner.PuzzleHash(), 600}) {
		t.Errorf("FromParentSpend = %+v %+v", got, got.Lineage)
	}
	if _, err := FromParentSpend(spends[1], children[0].Coin); err == nil {
		t.Error("FromParentSpend accepted the wrong parent")
	}
	asset, inner, ok := Parse(spends[0].PuzzleReveal)
	if !ok || asset != v.Transfer.AssetID || inner.TreeHash() != owner.PuzzleHash() {
		t.Error("Parse failed on a CAT puzzle")
	}
	if _, _, ok := Parse(owner.Puzzle()); ok {
		t.Error("Parse accepted the standard puzzle")
	}

	// outputs must balance
	if _, err := Send(owner, cats, []standard.Payment{standard.Hinted(receiver.PuzzleHash(), 1001)}, owner.PuzzleHash()); err == nil {
		t.Error("overspending accepted")
	}
	// extra conditions follow the change, and CREATE_COINs among them are
	// paid for
	extra := conditions.CreateCoin(receiver.PuzzleHash(), 7)
	spends, err = Send(owner, cats, []standard.Payment{standard.Hinted(receiver.PuzzleHash(), 700)}, owner.PuzzleHash(), extra)
	if err != nil {
		t.Fatal(err)
	}
	children, err = Children(spends[0])
	if err != nil || len(children) != 3 || children[1].Coin.Amount != 293 || children[2].Coin.Amount != 7 {
		t.Fatalf("with an extra CREATE_COIN: %v, %v", children, err)
	}
	bad := cats[1]
	bad.AssetID[0] ^= 1
	if _, err := SpendAll([]Spend{{Cat: bad, InnerPuzzle: owner.Puzzle(), InnerSolution: standard.Solution()}}); err == nil {
		t.Error("a coin that is not of the asset accepted")
	}
}

// TestMainnet checks lineage proofs against real spends:
// testdata/mainnet.json holds three mainnet CAT spends and the spends of
// their parents, from coinset.org (December 2026).
func TestMainnet(t *testing.T) {
	b, err := os.ReadFile("testdata/mainnet.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Spend  chia.CoinSpend `json:"spend"`
		Parent chia.CoinSpend `json:"parent_spend"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		asset, inner, ok := Parse(c.Spend.PuzzleReveal)
		if !ok {
			t.Fatalf("case %d: not a CAT", i)
		}
		if !Puzzle(asset, inner).Equal(c.Spend.PuzzleReveal) {
			t.Errorf("case %d: rebuilt puzzle differs", i)
		}
		got, err := FromParentSpend(c.Parent, c.Spend.Coin)
		if err != nil {
			t.Errorf("case %d: %v", i, err)
			continue
		}
		items, _ := c.Spend.Solution.ListItems()
		if !got.Lineage.program().Equal(items[1]) {
			t.Errorf("case %d: lineage proof %s, the spend used %s", i, got.Lineage.program(), items[1])
		}
		if got.AssetID != asset || got.InnerPuzzleHash != inner.TreeHash() {
			t.Errorf("case %d: asset or inner puzzle hash differs", i)
		}
	}
}

func TestParseRejectsWrongModHash(t *testing.T) {
	bogus := puzzles.CAT.Curry(chia.Atom(make([]byte, 32)), chia.Atom(make([]byte, 32)), chia.Int(1))
	if _, _, ok := Parse(bogus); ok {
		t.Error("Parse accepted CAT puzzle with wrong MOD_HASH")
	}
}
