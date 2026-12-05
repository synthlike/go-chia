package cat

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// testdata/singleton_tail.json holds bundles that tools/gen_vectors.py
// builds with chia-blockchain's cat_utils and singleton_top_layer_v1_1
// and chia_rs validates: for two nonces, an issuance from XCH, a further
// issuance of 500 mojos and a melt of 300, each approved by a singleton
// owned by key 0's standard puzzle, which recreates itself.
func TestSingletonTail(t *testing.T) {
	var v struct {
		LauncherID chia.Bytes32 `json:"launcher_id"`
		Parent     chia.Coin    `json:"singleton_parent"`
		Cases      []struct {
			Nonce     string       `json:"nonce"`
			AssetID   chia.Bytes32 `json:"asset_id"`
			XCHCoin   chia.Coin    `json:"xch_coin"`
			Issue     string       `json:"issue"`
			CatParent chia.Coin    `json:"cat_parent"`
			MoreXCH   chia.Coin    `json:"more_xch_coin"`
			IssueMore string       `json:"issue_more"`
			Melt      string       `json:"melt"`
		} `json:"cases"`
	}
	b, err := os.ReadFile("testdata/singleton_tail.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	sk0, _ := keys(t)
	layer := standard.New(sk0.PublicKey())
	synth := standard.SyntheticSecretKey(sk0)
	ph := layer.PuzzleHash()
	single := singleton.Singleton{
		Coin:            chia.Coin{ParentCoinInfo: v.Parent.ID(), PuzzleHash: v.Parent.PuzzleHash, Amount: 1},
		LauncherID:      v.LauncherID,
		InnerPuzzleHash: ph,
		Lineage:         singleton.LineageProof{ParentParentCoinInfo: v.Parent.ParentCoinInfo, ParentInnerPuzzleHash: &ph, ParentAmount: 1},
	}
	approve := func(approval conditions.Condition) chia.CoinSpend {
		s, err := singleton.Spend(single, layer.Puzzle(), standard.Solution(conditions.CreateCoin(ph, 1, ph[:]), approval))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if len(v.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range v.Cases {
		nonce, _ := hex.DecodeString(c.Nonce)
		tail := SingletonTail{LauncherID: v.LauncherID, Nonce: nonce}
		if tail.AssetID() != c.AssetID || tail.Program().TreeHash() != c.AssetID {
			t.Fatalf("nonce %q: asset %s, want %s", c.Nonce, tail.AssetID(), c.AssetID)
		}

		iss, approval, err := IssueEverythingWithSingleton(layer, tail, ph, []chia.Coin{c.XCHCoin}, 1000, 10, ph)
		if err != nil {
			t.Fatal(err)
		}
		if got := signed(t, append(iss.Spends, approve(approval)), synth); got != c.Issue {
			t.Errorf("nonce %q: issuance differs from chia-blockchain's", c.Nonce)
		}
		if iss.AssetID != c.AssetID || iss.Cat.Coin.Amount != 1000 {
			t.Errorf("issued %+v", iss.Cat)
		}

		coin := Cat{
			Coin:            chia.Coin{ParentCoinInfo: c.CatParent.ID(), PuzzleHash: c.CatParent.PuzzleHash, Amount: 1000},
			AssetID:         c.AssetID,
			InnerPuzzleHash: ph,
			Lineage:         &LineageProof{ParentParentCoinInfo: c.CatParent.ParentCoinInfo, ParentInnerPuzzleHash: ph, ParentAmount: 1000},
		}
		spends, approval, err := ChangeSupplyWithSingleton(layer, coin, tail, ph, 500)
		if err != nil {
			t.Fatal(err)
		}
		xch := layer.Spend(c.MoreXCH, conditions.CreateCoin(ph, 9500))
		if got := signed(t, append(spends, approve(approval), xch), synth); got != c.IssueMore {
			t.Errorf("nonce %q: further issuance differs from chia-blockchain's", c.Nonce)
		}
		spends, approval, err = ChangeSupplyWithSingleton(layer, coin, tail, ph, -300)
		if err != nil {
			t.Fatal(err)
		}
		if got := signed(t, append(spends, approve(approval)), synth); got != c.Melt {
			t.Errorf("nonce %q: melt differs from chia-blockchain's", c.Nonce)
		}

		if _, _, err := ChangeSupplyWithSingleton(layer, coin, tail, ph, -1001); err == nil {
			t.Error("melted more than the coin holds")
		}
		if _, _, err := ChangeSupplyWithSingleton(layer, coin, SingletonTail{LauncherID: v.LauncherID, Nonce: []byte("other")}, ph, 1); err == nil {
			t.Error("changed the supply with another asset's TAIL")
		}
	}
}
