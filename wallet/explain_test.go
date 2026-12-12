package wallet

import (
	"context"
	"slices"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/offer"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/clawback"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

func explain(t *testing.T, spends []chia.CoinSpend, h Holder) Explanation {
	t.Helper()
	e, err := Explain(spends, h, sim.New().Network())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func wantChanges(t *testing.T, name string, e Explanation, want ...Change) {
	t.Helper()
	if !slices.Equal(e.Changes, want) {
		t.Errorf("%s: changes %v, want %v", name, e.Changes, want)
	}
}

func xchChange(n int64) Change { return Change{Asset{Kind: KindXCH}, n} }

func push(t *testing.T, s *sim.Sim, spends []chia.CoinSpend, signer sign.Signer) {
	t.Helper()
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), signer)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("push: %s, %v", status, err)
	}
	s.Farm()
}

func TestExplainSends(t *testing.T) {
	k := FromMaster(master(t))
	k.Derive(3)
	w := WatchOnly(master(t).PublicKey())
	w.Derive(3)
	me := k.Key(0).Layer()
	stranger := standard.New(bls.SecretKeyFromInt(bigOne()).PublicKey()).PuzzleHash()
	s := sim.New()
	coin := s.Mint(k.Key(0).PuzzleHash, 10_000)
	other := s.Mint(k.Key(2).PuzzleHash, 500)
	s.Farm()

	// a payment with change and a fee
	spends, err := me.Send([]chia.Coin{coin}, []standard.Payment{{PuzzleHash: stranger, Amount: 3000}}, 100, k.Key(1).PuzzleHash)
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]Holder{"keys": k, "watch-only": w} {
		e := explain(t, spends, h)
		wantChanges(t, name+" payment", e, xchChange(-3100))
		if e.Fee != 100 || len(e.Spent) != 1 || len(e.Created) != 2 || len(e.Unmatched) != 0 || len(e.Supply) != 0 {
			t.Errorf("%s payment: %+v", name, e)
		}
		if !e.Mine() || len(e.Signatures) != 1 {
			t.Errorf("%s payment: signatures %+v", name, e.Signatures)
		}
	}
	if e := explain(t, spends, nil); len(e.Changes) != 0 || e.Mine() {
		t.Errorf("no holder: %+v", e)
	}

	// what a careless or hostile service might ask the wallet to sign: its
	// coins, all to someone else; the wallet's own signer would sign it
	drain := []chia.CoinSpend{
		me.Spend(coin, conditions.CreateCoin(stranger, 10_000)),
		k.Key(2).Layer().Spend(other, conditions.CreateCoin(stranger, 500)),
	}
	e := explain(t, drain, k)
	wantChanges(t, "drain", e, xchChange(-10_500))
	if !e.Mine() || e.Fee != 0 {
		t.Errorf("drain: %+v", e)
	}

	// issuing a CAT: the eve coin is ephemeral, the supply grows
	iss, err := cat.IssueGenesisByCoinID(me, []chia.Coin{coin}, 1000, 10, k.Key(0).PuzzleHash)
	if err != nil {
		t.Fatal(err)
	}
	e = explain(t, iss.Spends, k)
	asset := Asset{Kind: KindCAT, ID: iss.AssetID}
	wantChanges(t, "issue", e, xchChange(-1010), Change{asset, 1000})
	if len(e.Ephemeral) != 1 || e.Fee != 10 || !slices.Equal(e.Supply, []Change{{asset, 1000}}) {
		t.Errorf("issue: %+v", e)
	}
	push(t, s, iss.Spends, k)

	// sending 400 of it behind a clawback to the stranger, the fee from
	// the other coin: the clawback is no one's yet
	cb := clawback.Clawback{Sender: k.Key(0).PuzzleHash, Receiver: stranger, Seconds: s.Timestamp() + 3600, Amount: 400, Hinted: true}
	catSpends, err := cat.Send(me, []cat.Cat{iss.Cat}, nil, k.Key(0).PuzzleHash, cb.CreateCoin())
	if err != nil {
		t.Fatal(err)
	}
	fee, err := k.Key(2).Layer().Send([]chia.Coin{other}, nil, 50, k.Key(2).PuzzleHash)
	if err != nil {
		t.Fatal(err)
	}
	e = explain(t, append(catSpends, fee...), k)
	wantChanges(t, "cat clawback", e, xchChange(-50), Change{asset, -400})
	var locked *CoinInfo
	for i, c := range e.Created {
		if c.Clawback != nil {
			locked = &e.Created[i]
		}
	}
	if locked == nil || *locked.Clawback != cb || locked.Kind != KindCAT || len(e.Supply) != 0 || e.Fee != 50 {
		t.Errorf("cat clawback: %+v", e)
	}
	push(t, s, append(catSpends, fee...), k)
}

func TestExplainOffer(t *testing.T) {
	s := sim.New()
	alice := FromMaster(master(t))
	bob := FromMaster(bls.SecretKeyFromInt(bigOne()))
	a, b := alice.Key(0), bob.Key(0)
	s.Mint(a.PuzzleHash, 1_000_000)
	bx := s.Mint(b.PuzzleHash, 1_000_000)
	s.Farm()
	iss, err := cat.IssueGenesisByCoinID(b.Layer(), []chia.Coin{bx}, 1000, 0, b.PuzzleHash)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, iss.Spends, bob)
	asset := Asset{Kind: KindCAT, ID: iss.AssetID}

	wallet := func(k Key) offer.Wallet {
		w := offer.Wallet{Layer: k.Layer()}
		for _, r := range s.CoinRecordsByPuzzleHash(k.PuzzleHash, rpc.CoinQuery{}) {
			w.XCH = append(w.XCH, r.Coin)
		}
		for _, r := range s.CoinRecordsByHint(k.PuzzleHash, rpc.CoinQuery{}) {
			parent, _ := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
			if info, err := Classify(parent, r.Coin); err == nil && info.Kind == KindCAT && info.Owner == k.PuzzleHash {
				w.CATs = append(w.CATs, *info.CAT)
			}
		}
		return w
	}

	// alice offers 300,000 mojos for 250 of bob's CAT, with a fee of 1000
	u, err := offer.Make(wallet(a), []offer.Amount{{Asset: offer.XCH, Amount: 300_000}},
		[]offer.Amount{{Asset: offer.CAT(iss.AssetID), Amount: 250}}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	o, err := u.Sign(context.Background(), s.Network(), alice)
	if err != nil {
		t.Fatal(err)
	}
	// alone, as its text decodes, with its requests for payment, it shows
	// what alice gives, and that it needs other spends
	if !slices.ContainsFunc(o.SpendBundle().CoinSpends, func(cs chia.CoinSpend) bool { return cs.Coin.ParentCoinInfo == chia.Bytes32{} }) {
		t.Fatal("the offer has no requests for payment")
	}
	e := explain(t, o.SpendBundle().CoinSpends, alice)
	wantChanges(t, "offer", e, xchChange(-301_000))
	if len(e.Unmatched) == 0 || e.Fee != 1000 || !e.Mine() {
		t.Errorf("offer: %d unmatched, fee %d", len(e.Unmatched), e.Fee)
	}

	// bob takes it with a fee of 500; each sees their side of the trade
	sb, err := offer.Accept(context.Background(), o, wallet(b), 500, s.Network(), bob)
	if err != nil {
		t.Fatal(err)
	}
	e = explain(t, sb.CoinSpends, bob)
	wantChanges(t, "taker", e, xchChange(300_000-500), Change{asset, -250})
	if len(e.Unmatched) != 0 || e.Fee != 1500 || e.Mine() || len(e.Supply) != 0 {
		t.Errorf("taker: %d unmatched, fee %d, all mine %v", len(e.Unmatched), e.Fee, e.Mine())
	}
	wantChanges(t, "maker", explain(t, sb.CoinSpends, alice), xchChange(-301_000), Change{asset, 250})
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("the trade: %s, %v", status, err)
	}
}

func TestExplainSecurity(t *testing.T) {
	master, err := bls.KeyGen(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	alice := FromMaster(master)
	net := sim.New().Network()
	puz := chia.Int(1) // identity puzzle: returns its solution as conditions
	ph := puz.TreeHash()

	// 1. Mismatched PuzzleReveal.TreeHash() != Coin.PuzzleHash.
	badReveal := chia.CoinSpend{
		Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: chia.Bytes32{2}, Amount: 100},
		PuzzleReveal: puz,
		Solution:     chia.Nil,
	}
	if _, err := Explain([]chia.CoinSpend{badReveal}, alice, net); err == nil {
		t.Error("Explain accepted mismatched puzzle reveal")
	}

	// 2. Zero-parent spend asking for AGG_SIG_UNSAFE.
	zeroParentSig := chia.CoinSpend{
		Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{}, PuzzleHash: ph, Amount: 0},
		PuzzleReveal: puz,
		Solution:     chia.List(conditions.AggSigUnsafe(alice.Key(0).PublicKey, []byte("drain")).Program()),
	}
	if _, err := Explain([]chia.CoinSpend{zeroParentSig}, alice, net); err == nil {
		t.Error("Explain accepted zero-parent spend requiring a signature")
	}

	// 3. Duplicate spent coin.
	cs := chia.CoinSpend{
		Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: ph, Amount: 100},
		PuzzleReveal: puz,
		Solution:     chia.List(conditions.CreateCoin(alice.Key(0).PuzzleHash, 100).Program()),
	}
	if _, err := Explain([]chia.CoinSpend{cs, cs}, alice, net); err == nil {
		t.Error("Explain accepted duplicate spent coin")
	}

	// 4. Duplicate created coin.
	cc := conditions.CreateCoin(alice.Key(0).PuzzleHash, 50).Program()
	dupCreate := chia.CoinSpend{
		Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: ph, Amount: 100},
		PuzzleReveal: puz,
		Solution:     chia.List(cc, cc),
	}
	if _, err := Explain([]chia.CoinSpend{dupCreate}, alice, net); err == nil {
		t.Error("Explain accepted duplicate created coin")
	}
}
