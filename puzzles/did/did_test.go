package did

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
	"github.com/synthlike/go-chia/puzzles/nft"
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
// with chia-blockchain's DIDRecoveryPuzzle and chia_rs validates: a
// create, a transfer, a metadata update and an NFT assigned to the DID,
// for a DID without a recovery list and one with two recovery DIDs.
func TestLifecycle(t *testing.T) {
	type didCase struct {
		XCHCoin     chia.Coin      `json:"xch_coin"`
		LauncherID  chia.Bytes32   `json:"launcher_id"`
		Metadata    chia.Program   `json:"metadata"`
		NewMetadata chia.Program   `json:"new_metadata"`
		RecoveryIDs []chia.Bytes32 `json:"recovery_ids"`
		NumRequired uint64         `json:"num_required"`
		Create      string         `json:"create"`
		Transfer    string         `json:"transfer"`
		Update      string         `json:"update"`
		NFTParent   chia.CoinSpend `json:"nft_parent_spend"`
		NFTCoin     chia.Coin      `json:"nft_coin"`
		Assign      string         `json:"assign"`
		Created     chia.Coin      `json:"created"`
		Transferred chia.Coin      `json:"transferred"`
		Updated     chia.Coin      `json:"updated"`
		Approved    chia.Coin      `json:"approved"`
	}
	var v struct {
		Keys     []string `json:"keys"`
		Plain    didCase  `json:"plain"`
		Recovery didCase  `json:"recovery"`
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

	for name, c := range map[string]didCase{"plain": v.Plain, "recovery": v.Recovery} {
		t.Run(name, func(t *testing.T) {
			if c.Create == "" {
				t.Fatal("no vectors")
			}
			cr, err := Create(w0, c.XCHCoin, c.Metadata, c.RecoveryIDs, c.NumRequired)
			if err != nil {
				t.Fatal(err)
			}
			if cr.DID.LauncherID != c.LauncherID || cr.DID.Coin != c.Created {
				t.Fatalf("created %s %+v, want %s %+v", cr.DID.LauncherID, cr.DID.Coin, c.LauncherID, c.Created)
			}
			xch, err := w0.Send([]chia.Coin{c.XCHCoin}, nil, 10, w0.PuzzleHash(), cr.Conditions...)
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, append(xch, cr.Spends...), synth0); got != c.Create {
				t.Error("create bundle differs from chia-blockchain's")
			}
			// a wallet reads the DID from the eve spend
			if d, err := FromParentSpend(cr.Spends[1], cr.DID.Coin); err != nil || d.InnerPuzzleHash() != cr.DID.InnerPuzzleHash() {
				t.Fatalf("FromParentSpend(eve): %v", err)
			}

			spend, d, err := Transfer(w0, cr.DID, w1.PuzzleHash())
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, []chia.CoinSpend{spend}, synth0); got != c.Transfer {
				t.Error("transfer bundle differs from chia-blockchain's")
			}
			if d.Coin != c.Transferred {
				t.Fatalf("transferred %+v, want %+v", d.Coin, c.Transferred)
			}
			// the new owner finds it by hint
			if found, err := FromParentSpend(spend, d.Coin); err != nil || found.P2PuzzleHash != w1.PuzzleHash() {
				t.Fatalf("FromParentSpend(transfer): %+v, %v", found, err)
			}

			spends, d, err := UpdateMetadata(w1, d, c.NewMetadata)
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, spends, synth1); got != c.Update {
				t.Error("update bundle differs from chia-blockchain's")
			}
			if d.Coin != c.Updated {
				t.Fatalf("updated %+v, want %+v", d.Coin, c.Updated)
			}
			// the changing spend alone cannot be followed; the second can
			if _, err := FromParentSpend(spends[0], spends[1].Coin); err == nil {
				t.Error("followed a metadata change from the spend that hides it")
			}
			if found, err := FromParentSpend(spends[1], d.Coin); err != nil || !found.Metadata.Equal(c.NewMetadata) {
				t.Fatalf("FromParentSpend(update): %v", err)
			}

			n, err := nft.FromParentSpend(c.NFTParent, c.NFTCoin)
			if err != nil {
				t.Fatal(err)
			}
			approve, d2, err := ApproveNFTs(w1, d, n.LauncherID)
			if err != nil {
				t.Fatal(err)
			}
			inner := d.InnerPuzzleHash()
			assign, n2, err := nft.SetDID(w1, n, &d.LauncherID, &inner)
			if err != nil {
				t.Fatal(err)
			}
			if got := signed(t, []chia.CoinSpend{approve, assign}, synth1); got != c.Assign {
				t.Error("assign bundle differs from chia-blockchain's")
			}
			if d2.Coin != c.Approved || n2.Ownership.Owner == nil || *n2.Ownership.Owner != d.LauncherID {
				t.Fatalf("approved %+v, NFT owner %v", d2.Coin, n2.Ownership.Owner)
			}

			parsed, p2, ok := Parse(spend.PuzzleReveal)
			if !ok || p2.TreeHash() != w0.PuzzleHash() || parsed.NumVerificationsRequired != c.NumRequired ||
				(parsed.RecoveryListHash == nil) != (len(c.RecoveryIDs) == 0) {
				t.Errorf("Parse: %+v", parsed)
			}
		})
	}
	if _, _, ok := Parse(w0.Puzzle()); ok {
		t.Error("Parse accepted the standard puzzle")
	}
	if _, err := Create(w0, v.Plain.XCHCoin, Metadata(), nil, 1); err == nil {
		t.Error("created a DID that needs more recovery DIDs than it has")
	}
}

func TestMetadata(t *testing.T) {
	m := Metadata(Field{"name", "alice"}, Field{"site", "https://example.com"})
	fields, ok := ParseMetadata(m)
	if !ok || len(fields) != 2 || fields[1] != (Field{"site", "https://example.com"}) {
		t.Fatalf("ParseMetadata = %v, %v", fields, ok)
	}
	dup := Metadata(Field{"a", "1"}, Field{"a", "2"})
	if _, ok := ParseMetadata(dup); ok {
		t.Error("accepted a key twice")
	}
	if RecoveryListHash(nil) != nil {
		t.Error("an empty recovery list has a hash")
	}
}

// testdata/mainnet.json holds mainnet DIDs, each with its eve spend, its
// next spend and the one after, and chia-blockchain's DIDRecoveryPuzzle
// reading of the coins those spends spend.
func TestMainnet(t *testing.T) {
	type info struct {
		LauncherID  chia.Bytes32  `json:"launcher_id"`
		Metadata    chia.Program  `json:"metadata"`
		Recovery    *chia.Bytes32 `json:"recovery_list_hash"`
		NumRequired uint64        `json:"num_required"`
		P2          chia.Bytes32  `json:"p2_puzzle_hash"`
	}
	var chains []struct {
		Eve        chia.CoinSpend `json:"eve_spend"`
		Child      chia.CoinSpend `json:"child_spend"`
		Grandchild chia.CoinSpend `json:"grandchild_spend"`
		ChildInfo  info           `json:"child"`
		GrandInfo  info           `json:"grandchild"`
	}
	load(t, "testdata/mainnet.json", &chains)
	if len(chains) == 0 {
		t.Fatal("no fixtures")
	}
	for _, ch := range chains {
		for _, step := range []struct {
			spend chia.CoinSpend
			want  info
		}{{ch.Child, ch.ChildInfo}, {ch.Grandchild, ch.GrandInfo}} {
			d, p2, ok := Parse(step.spend.PuzzleReveal)
			w := step.want
			if !ok || d.LauncherID != w.LauncherID || !d.Metadata.Equal(w.Metadata) || d.NumVerificationsRequired != w.NumRequired ||
				d.P2PuzzleHash != w.P2 || (d.RecoveryListHash == nil) != (w.Recovery == nil) ||
				(d.RecoveryListHash != nil && *d.RecoveryListHash != *w.Recovery) {
				t.Errorf("%s: %+v, chia reads %+v", w.LauncherID, d, w)
			}
			if !d.Puzzle(p2).Equal(step.spend.PuzzleReveal) {
				t.Errorf("%s: rebuilt puzzle differs", w.LauncherID)
			}
		}
		// the coins follow from their parents' spends
		for _, pair := range [][2]chia.CoinSpend{{ch.Eve, ch.Child}, {ch.Child, ch.Grandchild}} {
			if d, err := FromParentSpend(pair[0], pair[1].Coin); err != nil {
				t.Errorf("FromParentSpend: %v", err)
			} else if d.Coin.PuzzleHash != pair[1].Coin.PuzzleHash {
				t.Errorf("FromParentSpend gives %+v", d.Coin)
			}
		}
		if _, err := FromParentSpend(chia.CoinSpend{Coin: chia.Coin{PuzzleHash: puzzles.SingletonLauncherHash}}, ch.Eve.Coin); err == nil {
			t.Error("followed a launcher")
		}
	}
}
