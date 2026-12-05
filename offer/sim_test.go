package offer_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/offer"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

type party struct {
	standard.Layer
	signer *sign.KeySigner
}

func newParty(n int64) party {
	sk := bls.SecretKeyFromInt(big.NewInt(n))
	return party{standard.New(sk.PublicKey()), sign.NewKeySigner(standard.SyntheticSecretKey(sk))}
}

func push(t *testing.T, s *sim.Sim, sb chia.SpendBundle) {
	t.Helper()
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("PushTx: %q, %v", status, err)
	}
	s.Farm()
}

func (p party) sign(t *testing.T, s *sim.Sim, spends []chia.CoinSpend) chia.SpendBundle {
	t.Helper()
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), p.signer)
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

// wallet is what the party holds in the simulator, found as a wallet
// finds coins: XCH by puzzle hash, CATs and NFTs by hint.
func (p party) wallet(t *testing.T, s *sim.Sim) offer.Wallet {
	t.Helper()
	w := offer.Wallet{Layer: p.Layer}
	for _, r := range s.CoinRecordsByPuzzleHash(p.PuzzleHash(), rpc.CoinQuery{}) {
		w.XCH = append(w.XCH, r.Coin)
	}
	for _, r := range s.CoinRecordsByHint(p.PuzzleHash(), rpc.CoinQuery{}) {
		parent, ok := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
		if !ok {
			continue
		}
		if c, err := cat.FromParentSpend(parent, r.Coin); err == nil && c.InnerPuzzleHash == p.PuzzleHash() {
			w.CATs = append(w.CATs, c)
		} else if n, err := nft.FromParentSpend(parent, r.Coin); err == nil && n.P2PuzzleHash == p.PuzzleHash() {
			w.NFTs = append(w.NFTs, n)
		}
	}
	return w
}

func xch(w offer.Wallet) (total uint64) {
	for _, c := range w.XCH {
		total += c.Amount
	}
	return total
}

func cats(w offer.Wallet, id chia.Bytes32) (total uint64) {
	for _, c := range w.CATs {
		if c.AssetID == id {
			total += c.Coin.Amount
		}
	}
	return total
}

func owns(w offer.Wallet, launcherID chia.Bytes32) bool {
	for _, n := range w.NFTs {
		if n.LauncherID == launcherID {
			return true
		}
	}
	return false
}

// trade makes the offer, sends it through its text form, and takes it.
func trade(t *testing.T, s *sim.Sim, maker, taker party, gives, wants []offer.Amount, makerFee, takerFee uint64) offer.Offer {
	t.Helper()
	u, err := offer.Make(maker.wallet(t, s), gives, wants, makerFee)
	if err != nil {
		t.Fatal(err)
	}
	o, err := u.Sign(context.Background(), s.Network(), maker.signer)
	if err != nil {
		t.Fatal(err)
	}
	text := o.Encode()
	got, err := offer.Decode(text)
	if err != nil || got.ID() != o.ID() {
		t.Fatalf("Decode: %v", err)
	}
	// the maker's spends alone are not valid: the payments are missing
	if _, err := s.PushTx(o.Bundle); err == nil {
		t.Fatal("the bare offer was accepted")
	}
	sb, err := offer.Accept(context.Background(), got, taker.wallet(t, s), takerFee, s.Network(), taker.signer)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, sb)
	return o
}

// asserts reports whether one of the offer's spends asserts c.
func asserts(t *testing.T, o offer.Offer, c conditions.Condition) bool {
	t.Helper()
	want := c.Program()
	for _, cs := range o.Bundle.CoinSpends {
		out, _, err := cs.Conditions()
		if err != nil {
			t.Fatal(err)
		}
		items, _ := out.ListItems()
		for _, it := range items {
			if it.Equal(want) {
				return true
			}
		}
	}
	return false
}

func TestTrades(t *testing.T) {
	s := sim.New()
	alice, bob, carol := newParty(1), newParty(2), newParty(3)
	s.Mint(alice.PuzzleHash(), 10_000_000)
	s.Mint(bob.PuzzleHash(), 10_000_000)
	s.Farm()

	// alice issues a CAT and mints an NFT with a 5% royalty to carol
	issued, err := cat.IssueGenesisByCoinID(alice.Layer, alice.wallet(t, s).XCH, 1000, 0, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.sign(t, s, issued.Spends))
	coin := alice.wallet(t, s).XCH[0]
	meta := nft.Metadata{DataURIs: []string{"https://example.com/a.png"}, DataHash: make([]byte, 32)}
	m, err := nft.Mint(alice.Layer, coin, meta.Program(), &nft.Royalty{PuzzleHash: carol.PuzzleHash(), BasisPoints: 500}, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	spends, err := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash(), m.Conditions...)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.sign(t, s, append(spends, m.Spends...)))
	id, launcher := issued.AssetID, m.NFT.LauncherID
	theNFT := offer.NFT(m.NFT)

	t.Run("CAT for XCH", func(t *testing.T) {
		a, b := xch(alice.wallet(t, s)), xch(bob.wallet(t, s))
		// alice gives a CAT and pays her fee in XCH
		trade(t, s, alice, bob, []offer.Amount{{offer.CAT(id), 300}}, []offer.Amount{{offer.XCH, 50_000}}, 7, 3)
		aw, bw := alice.wallet(t, s), bob.wallet(t, s)
		if cats(aw, id) != 700 || cats(bw, id) != 300 || xch(aw) != a+50_000-7 || xch(bw) != b-50_000-3 {
			t.Fatalf("alice %d CAT %d XCH, bob %d CAT %d XCH", cats(aw, id), xch(aw), cats(bw, id), xch(bw))
		}
	})

	t.Run("NFT for XCH, the buyer pays the royalty", func(t *testing.T) {
		a, b := xch(alice.wallet(t, s)), xch(bob.wallet(t, s))
		o := trade(t, s, alice, bob, []offer.Amount{{theNFT, 1}}, []offer.Amount{{offer.XCH, 100_000}}, 0, 0)
		// the NFT's spend requires the royalty on the price it states
		royalty := offer.Payment{Nonce: launcher, Payment: standard.Hinted(carol.PuzzleHash(), 5_000)}
		if !asserts(t, o, offer.Announcement(offer.XCH, []offer.Payment{royalty})) {
			t.Error("the NFT's spend does not require the royalty")
		}
		aw, bw, cw := alice.wallet(t, s), bob.wallet(t, s), carol.wallet(t, s)
		if !owns(bw, launcher) || owns(aw, launcher) || xch(aw) != a+100_000 || xch(bw) != b-105_000 || xch(cw) != 5_000 {
			t.Fatalf("alice %d, bob %d, carol %d", xch(aw), xch(bw), xch(cw))
		}
	})

	t.Run("XCH for an NFT, the maker pays the royalty", func(t *testing.T) {
		a, b := xch(alice.wallet(t, s)), xch(bob.wallet(t, s))
		trade(t, s, alice, bob, []offer.Amount{{offer.XCH, 200_000}}, []offer.Amount{{theNFT, 1}}, 0, 0)
		aw, bw, cw := alice.wallet(t, s), bob.wallet(t, s), carol.wallet(t, s)
		if !owns(aw, launcher) || owns(bw, launcher) || xch(aw) != a-210_000 || xch(bw) != b+200_000 || xch(cw) != 15_000 {
			t.Fatalf("alice %d, bob %d, carol %d", xch(aw), xch(bw), xch(cw))
		}
	})

	t.Run("NFT for a CAT, the royalty in the CAT", func(t *testing.T) {
		trade(t, s, alice, bob, []offer.Amount{{theNFT, 1}}, []offer.Amount{{offer.CAT(id), 100}}, 0, 0)
		aw, bw, cw := alice.wallet(t, s), bob.wallet(t, s), carol.wallet(t, s)
		if !owns(bw, launcher) || cats(aw, id) != 800 || cats(bw, id) != 195 || cats(cw, id) != 5 {
			t.Fatalf("alice %d, bob %d, carol %d", cats(aw, id), cats(bw, id), cats(cw, id))
		}
	})

	t.Run("two CAT offers taken together", func(t *testing.T) {
		aw := alice.wallet(t, s)
		if len(aw.CATs) != 2 {
			t.Fatalf("alice's CAT coins: %+v", aw.CATs)
		}
		a, b := xch(aw), xch(bob.wallet(t, s))
		// one offer per CAT coin, so the aggregate has two settlement
		// coins of the CAT, which complete as a ring, and two nonces
		var offers []offer.Offer
		for i, c := range aw.CATs {
			w := offer.Wallet{Layer: alice.Layer, CATs: []cat.Cat{c}}
			u, err := offer.Make(w, []offer.Amount{{offer.CAT(id), uint64(50 + 10*i)}}, []offer.Amount{{offer.XCH, uint64(1000 * (i + 1))}}, 0)
			if err != nil {
				t.Fatal(err)
			}
			o, err := u.Sign(context.Background(), s.Network(), alice.signer)
			if err != nil {
				t.Fatal(err)
			}
			offers = append(offers, o)
		}
		both, err := offer.Aggregate(offers...)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := offer.Accept(context.Background(), both, bob.wallet(t, s), 0, s.Network(), bob.signer)
		if err != nil {
			t.Fatal(err)
		}
		push(t, s, sb)
		aw, bw := alice.wallet(t, s), bob.wallet(t, s)
		if cats(aw, id) != 800-110 || cats(bw, id) != 195+110 || xch(aw) != a+3000 || xch(bw) != b-3000 {
			t.Fatalf("alice %d CAT %d XCH, bob %d CAT %d XCH", cats(aw, id), xch(aw), cats(bw, id), xch(bw))
		}
	})
}
