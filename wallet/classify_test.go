package wallet

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/clawback"
	"github.com/synthlike/go-chia/puzzles/did"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// childOf is the coin spend creates with puzzle hash ph.
func childOf(t *testing.T, spend chia.CoinSpend, ph chia.Bytes32) chia.Coin {
	t.Helper()
	out, _, err := spend.Conditions()
	if err != nil {
		t.Fatal(err)
	}
	conds, _ := conditions.Parse(out)
	for _, c := range conds {
		if cc, ok := c.AsCreateCoin(); ok && cc.PuzzleHash == ph {
			return chia.Coin{ParentCoinInfo: spend.Coin.ID(), PuzzleHash: ph, Amount: cc.Amount}
		}
	}
	t.Fatalf("the spend creates no coin with puzzle hash %s", ph)
	return chia.Coin{}
}

func TestClassify(t *testing.T) {
	k := FromMaster(master(t))
	alice, bob := k.Key(0).Layer(), k.Key(1).Layer()
	aph, bph := alice.PuzzleHash(), bob.PuzzleHash()
	xch := func(n byte, amount uint64) chia.Coin {
		return chia.Coin{ParentCoinInfo: chia.Bytes32{n}, PuzzleHash: aph, Amount: amount}
	}

	check := func(name string, parent chia.CoinSpend, coin chia.Coin, kind Kind, id, owner chia.Bytes32) CoinInfo {
		t.Helper()
		info, err := Classify(parent, coin)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Kind != kind || info.ID != id || info.Owner != owner || info.Coin != coin {
			t.Fatalf("%s: %s %s owned by %s, want %s %s owned by %s", name, info.Kind, info.ID, info.Owner, kind, id, owner)
		}
		return info
	}

	// XCH
	pay := alice.Spend(xch(1, 100), conditions.CreateCoin(bph, 100))
	info := check("xch", pay, childOf(t, pay, bph), KindXCH, chia.Bytes32{}, bph)
	if info.Clawback != nil || !k.Owns(info.Owner) {
		t.Errorf("xch: %+v", info)
	}
	if got := Identify(pay); got.Kind != KindXCH || got.Owner != aph {
		t.Errorf("Identify(xch) = %+v", got)
	}

	// a CAT, and Identify on the spend that issues it
	iss, err := cat.IssueGenesisByCoinID(alice, []chia.Coin{xch(2, 1000)}, 1000, 0, aph)
	if err != nil {
		t.Fatal(err)
	}
	eve := iss.Spends[len(iss.Spends)-1]
	info = check("cat", eve, iss.Cat.Coin, KindCAT, iss.AssetID, aph)
	if info.CAT == nil || info.CAT.Lineage == nil {
		t.Errorf("cat: %+v", info.CAT)
	}
	if got := Identify(eve); got.Kind != KindCAT || got.ID != iss.AssetID || got.Owner != aph {
		t.Errorf("Identify(cat) = %+v", got)
	}

	// clawbacks of XCH and of the CAT
	cb := clawback.Clawback{Sender: aph, Receiver: bph, Seconds: 1_900_000_000, Amount: 100}
	send := alice.Spend(xch(3, 100), cb.CreateCoin())
	info = check("xch clawback", send, childOf(t, send, cb.PuzzleHash()), KindXCH, chia.Bytes32{}, cb.PuzzleHash())
	if info.Clawback == nil || *info.Clawback != cb {
		t.Errorf("xch clawback: %+v", info.Clawback)
	}
	ccb := clawback.Clawback{Sender: aph, Receiver: bph, Seconds: 1_900_000_000, Amount: 400, Hinted: true}
	spends, err := cat.Send(alice, []cat.Cat{iss.Cat}, nil, aph, ccb.CreateCoin())
	if err != nil {
		t.Fatal(err)
	}
	locked := childOf(t, spends[0], cat.PuzzleHash(iss.AssetID, ccb.PuzzleHash()))
	info = check("cat clawback", spends[0], locked, KindCAT, iss.AssetID, ccb.PuzzleHash())
	if info.Clawback == nil || *info.Clawback != ccb {
		t.Errorf("cat clawback: %+v", info.Clawback)
	}

	// an NFT: the eve coin is a bare singleton, its child the NFT
	m, err := nft.Mint(alice, xch(4, 1), nft.Metadata{DataURIs: []string{"https://example.com/a.png"}}.Program(), nil, bph)
	if err != nil {
		t.Fatal(err)
	}
	launcher, eveNFT := m.Spends[0], m.Spends[1]
	check("eve nft", launcher, eveNFT.Coin, KindSingleton, m.NFT.LauncherID, chia.Bytes32{})
	info = check("nft", eveNFT, m.NFT.Coin, KindNFT, m.NFT.LauncherID, bph)
	if info.NFT == nil || info.NFT.Coin != m.NFT.Coin {
		t.Errorf("nft: %+v", info.NFT)
	}
	if got := Identify(eveNFT); got.Kind != KindNFT || got.ID != m.NFT.LauncherID || got.Owner != aph {
		t.Errorf("Identify(nft) = %+v", got)
	}

	// a DID
	created, err := did.Create(alice, xch(5, 1), did.Metadata(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	info = check("did", created.Spends[1], created.DID.Coin, KindDID, created.DID.LauncherID, aph)
	if got := Identify(created.Spends[1]); got.Kind != KindDID || got.Owner != aph {
		t.Errorf("Identify(did) = %+v", got)
	}

	// another singleton, owned by bob's standard puzzle
	l, err := singleton.Launch(xch(6, 1), aph, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := singleton.Spend(l.Singleton, alice.Puzzle(), standard.Solution(conditions.CreateCoin(bph, 1)))
	if err != nil {
		t.Fatal(err)
	}
	next, _ := singleton.Next(sp, chia.Bytes32{})
	check("singleton", sp, next.Coin, KindSingleton, l.Singleton.LauncherID, bph)
	if got := Identify(sp); got.Kind != KindSingleton || got.Owner != aph {
		t.Errorf("Identify(singleton) = %+v", got)
	}

	// a coin the spend does not create
	if _, err := Classify(pay, xch(1, 100)); err == nil {
		t.Error("classified a coin with another parent")
	}
	if _, err := Classify(pay, chia.Coin{ParentCoinInfo: pay.Coin.ID(), PuzzleHash: bph, Amount: 99}); err == nil {
		t.Error("classified a coin its parent does not create")
	}
}

// The drivers' mainnet fixtures, classified: each NFT's and DID's child
// and grandchild from their parents' spends, and each CAT coin from its
// parent's spend.
func TestClassifyMainnet(t *testing.T) {
	type chain struct {
		Eve        chia.CoinSpend `json:"eve_spend"`
		Child      chia.CoinSpend `json:"child_spend"`
		Grandchild chia.CoinSpend `json:"grandchild_spend"`
		Info       struct {
			LauncherID chia.Bytes32 `json:"launcher_id"`
			P2         chia.Bytes32 `json:"p2_puzzle_hash"`
		} `json:"grandchild"`
	}
	for file, kind := range map[string]Kind{"../puzzles/nft/testdata/mainnet.json": KindNFT, "../puzzles/did/testdata/mainnet.json": KindDID} {
		var chains []chain
		load(t, file, &chains)
		if len(chains) == 0 {
			t.Fatalf("%s: no fixtures", file)
		}
		for _, ch := range chains {
			for _, pair := range [][2]chia.CoinSpend{{ch.Eve, ch.Child}, {ch.Child, ch.Grandchild}} {
				info, err := Classify(pair[0], pair[1].Coin)
				if err != nil || info.Kind != kind || info.ID != ch.Info.LauncherID {
					t.Errorf("%s %s: %s %s, %v", kind, ch.Info.LauncherID, info.Kind, info.ID, err)
				}
			}
			if got := Identify(ch.Grandchild); got.Kind != kind || got.Owner != ch.Info.P2 {
				t.Errorf("Identify(%s %s) = %s owned by %s", kind, ch.Info.LauncherID, got.Kind, got.Owner)
			}
		}
	}
	var cats []struct {
		Spend  chia.CoinSpend `json:"spend"`
		Parent chia.CoinSpend `json:"parent_spend"`
	}
	load(t, "../puzzles/cat/testdata/mainnet.json", &cats)
	for _, c := range cats {
		info, err := Classify(c.Parent, c.Spend.Coin)
		id := Identify(c.Spend)
		if err != nil || info.Kind != KindCAT || id.Kind != KindCAT || info.ID != id.ID || info.Owner != id.Owner {
			t.Errorf("cat %s: %+v, %+v, %v", c.Spend.Coin.ID(), info, id, err)
		}
	}
}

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
