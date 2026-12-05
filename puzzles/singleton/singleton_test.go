package singleton

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

// testdata/vectors.json holds bundles built with chia-blockchain's
// singleton_top_layer_v1_1 driver and validated by chia_rs, through
// tools/gen_vectors.py, with the keys key_gen(0x11 * 32) and
// key_gen(0x22 * 32).
type vectors struct {
	XCHCoin      chia.Coin    `json:"xch_coin"`
	LauncherID   chia.Bytes32 `json:"launcher_id"`
	Launch       string       `json:"launch"`
	Transfer     string       `json:"transfer"`
	P2Coin       chia.Coin    `json:"p2_coin"`
	P2PuzzleHash chia.Bytes32 `json:"p2_puzzle_hash"`
	Claim        string       `json:"claim"`
}

func load(t *testing.T, file string, v any) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func keys(t *testing.T) (bls.SecretKey, bls.SecretKey) {
	var v struct{ Keys []struct{ SK string } }
	load(t, "../standard/testdata/vectors.json", &v)
	var sks [2]bls.SecretKey
	for i := range sks {
		b, _ := hex.DecodeString(v.Keys[i].SK)
		sk, err := bls.SecretKeyFromBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		sks[i] = sk
	}
	return sks[0], sks[1]
}

func signed(t *testing.T, spends []chia.CoinSpend, sks ...bls.SecretKey) string {
	sb, err := sign.SpendBundle(context.Background(), spends, network.Mainnet, sign.NewKeySigner(sks...))
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sb.Bytes())
}

func TestLifecycle(t *testing.T) {
	var v vectors
	load(t, "testdata/vectors.json", &v)
	sk0, sk1 := keys(t)
	owner0, owner1 := standard.New(sk0.PublicKey()), standard.New(sk1.PublicKey())
	synth0, synth1 := standard.SyntheticSecretKey(sk0), standard.SyntheticSecretKey(sk1)
	ph1 := owner1.PuzzleHash()

	// launch from an XCH coin
	l, err := Launch(v.XCHCoin, owner0.PuzzleHash(), 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if l.Singleton.LauncherID != v.LauncherID {
		t.Errorf("launcher ID %s, want %s", l.Singleton.LauncherID, v.LauncherID)
	}
	xch, err := owner0.Send([]chia.Coin{v.XCHCoin}, nil, 10, owner0.PuzzleHash(), l.Conditions...)
	if err != nil {
		t.Fatal(err)
	}
	if adds, err := (chia.SpendBundle{CoinSpends: xch}).Additions(); err != nil || len(adds) != 2 || adds[0].Amount != 9989 {
		t.Errorf("launch additions %+v, %v", adds, err)
	}
	// chia-blockchain puts Launch's CREATE_COIN before the change, as a
	// payment would
	xch[0] = owner0.Spend(v.XCHCoin, l.Conditions[0], conditions.CreateCoin(owner0.PuzzleHash(), 9989),
		conditions.ReserveFee(10), l.Conditions[1])
	if got := signed(t, append(xch, l.LauncherSpend), synth0); got != v.Launch {
		t.Error("launch bundle differs from chia-blockchain's")
	}
	eve, err := Next(l.LauncherSpend, owner0.PuzzleHash())
	if err != nil || eve != l.Singleton {
		t.Errorf("Next(launcher) = %+v, %v", eve, err)
	}
	if _, err := Next(l.LauncherSpend, owner1.PuzzleHash()); err == nil {
		t.Error("Next(launcher) accepted the wrong inner puzzle hash")
	}
	if _, err := Launch(v.XCHCoin, owner0.PuzzleHash(), 2, nil); err == nil {
		t.Error("launched with an even amount")
	}

	// the eve coin goes to key 1
	eveSpend, err := Spend(eve, owner0.Puzzle(), standard.Solution(conditions.CreateCoin(owner1.PuzzleHash(), 1, ph1[:])))
	if err != nil {
		t.Fatal(err)
	}
	if got := signed(t, []chia.CoinSpend{eveSpend}, synth0); got != v.Transfer {
		t.Error("transfer bundle differs from chia-blockchain's")
	}
	if _, err := Spend(eve, owner1.Puzzle(), standard.Solution()); err == nil {
		t.Error("spent with the wrong inner puzzle")
	}

	// key 1 claims a p2_singleton coin and sends its mojos to key 0
	child, err := Next(eveSpend, chia.Bytes32{})
	if err != nil {
		t.Fatal(err)
	}
	if child.InnerPuzzleHash != owner1.PuzzleHash() || *child.Lineage.ParentInnerPuzzleHash != owner0.PuzzleHash() {
		t.Errorf("Next(eve) = %+v", child)
	}
	if P2PuzzleHash(v.LauncherID) != v.P2PuzzleHash || P2Puzzle(v.LauncherID).TreeHash() != v.P2PuzzleHash {
		t.Error("p2_singleton puzzle hash differs")
	}
	claim, conds := ClaimP2(child, v.P2Coin)
	conds = append([]conditions.Condition{
		conditions.CreateCoin(owner1.PuzzleHash(), 1, ph1[:]),
		conditions.CreateCoin(owner0.PuzzleHash(), 5000),
	}, conds...)
	childSpend, err := Spend(child, owner1.Puzzle(), standard.Solution(conds...))
	if err != nil {
		t.Fatal(err)
	}
	if got := signed(t, []chia.CoinSpend{childSpend, claim}, synth1); got != v.Claim {
		t.Error("claim bundle differs from chia-blockchain's")
	}

	// melting leaves no singleton
	next, _ := Next(childSpend, chia.Bytes32{})
	melt, err := Spend(next, owner1.Puzzle(), standard.Solution(Melt()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Next(melt, chia.Bytes32{}); !errors.Is(err, ErrMelted) {
		t.Errorf("Next(melt) = %v", err)
	}
	prog, _, err := melt.Conditions()
	if err != nil {
		t.Fatal(err)
	}
	out, err := conditions.Parse(prog)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out {
		if c.Opcode == conditions.CreateCoinOp {
			t.Errorf("melt outputs %s", c)
		}
	}

	if id, inner, ok := Parse(childSpend.PuzzleReveal); !ok || id != v.LauncherID || !inner.Equal(owner1.Puzzle()) {
		t.Error("Parse failed on a singleton puzzle")
	}
	if _, _, ok := Parse(owner0.Puzzle()); ok {
		t.Error("Parse accepted the standard puzzle")
	}
}

// TestMainnet follows a mainnet singleton from its launcher through two
// spends, recorded from coinset.org (December 2026): Next must rebuild
// each coin and the lineage proof its spend used.
func TestMainnet(t *testing.T) {
	var c struct {
		Launcher chia.CoinSpend `json:"launcher_spend"`
		Eve      chia.CoinSpend `json:"eve_spend"`
		Spend    chia.CoinSpend `json:"spend"`
	}
	load(t, "testdata/mainnet.json", &c)
	check := func(name string, parent, spend chia.CoinSpend) {
		launcherID, inner, ok := Parse(spend.PuzzleReveal)
		if !ok || launcherID != c.Launcher.Coin.ID() || !Puzzle(launcherID, inner).Equal(spend.PuzzleReveal) {
			t.Fatalf("%s: Parse failed", name)
		}
		got, err := Next(parent, inner.TreeHash())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		items, _ := spend.Solution.ListItems()
		if got.Coin != spend.Coin || got.InnerPuzzleHash != inner.TreeHash() || !got.Lineage.Program().Equal(items[0]) {
			t.Errorf("%s: Next = %+v; the spend used lineage %s", name, got, items[0])
		}
	}
	check("eve", c.Launcher, c.Eve)
	check("child", c.Eve, c.Spend)
}

// TestV1_0 checks that Parse rejects a singleton of the older top layer,
// which pool plot NFTs use, from a mainnet spend.
func TestV1_0(t *testing.T) {
	var c struct {
		Spend chia.CoinSpend `json:"spend"`
	}
	load(t, "testdata/mainnet_v1_0.json", &c)
	if _, _, ok := Parse(c.Spend.PuzzleReveal); ok {
		t.Error("Parse accepted a v1.0 singleton")
	}
}
