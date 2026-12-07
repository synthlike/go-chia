package sim

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
)

type wallet struct {
	standard.Layer
	signer *sign.KeySigner
}

func newWallet(n int64) wallet {
	sk := bls.SecretKeyFromInt(big.NewInt(n))
	return wallet{standard.New(sk.PublicKey()), sign.NewKeySigner(standard.SyntheticSecretKey(sk))}
}

func (w wallet) bundle(t *testing.T, s *Sim, spends []chia.CoinSpend) chia.SpendBundle {
	t.Helper()
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), w.signer)
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

func push(t *testing.T, s *Sim, sb chia.SpendBundle) {
	t.Helper()
	if status, err := s.PushTx(sb); err != nil || status != rpc.StatusSuccess {
		t.Fatalf("PushTx: %q, %v", status, err)
	}
}

func wantCode(t *testing.T, err error, c Code) {
	t.Helper()
	if !errors.Is(err, &Error{Code: c}) {
		t.Fatalf("got %v, want %s", err, c)
	}
}

func unspent(t *testing.T, s *Sim, c chia.Coin) rpc.CoinRecord {
	t.Helper()
	r, ok := s.CoinRecord(c.ID())
	if !ok || r.Spent || r.Coin != c {
		t.Fatalf("coin %s: %+v, %v; want it unspent", c.ID(), r, ok)
	}
	return r
}

func TestSendXCH(t *testing.T) {
	s := New()
	alice, bob := newWallet(1), newWallet(2)
	coin := s.Mint(alice.PuzzleHash(), 10_000)
	spends, err := alice.Send([]chia.Coin{coin}, []standard.Payment{{PuzzleHash: bob.PuzzleHash(), Amount: 3000}}, 100, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	sb := alice.bundle(t, s, spends)
	push(t, s, sb)
	push(t, s, sb) // again: already in the mempool
	if n := len(s.Mempool()); n != 1 {
		t.Fatalf("%d mempool items", n)
	}
	if got := s.CoinRecordsByPuzzleHash(bob.PuzzleHash(), rpc.CoinQuery{}); len(got) != 0 {
		t.Fatalf("bob has coins before a block: %v", got)
	}

	b := s.Farm()
	if b.Height != 10_000_001 || b.Timestamp != 1_800_000_052 || len(b.Bundles) != 1 || len(b.Removals) != 1 || len(b.Additions) != 2 {
		t.Fatalf("block %+v", b)
	}
	if len(s.Mempool()) != 0 {
		t.Fatal("the mempool kept the farmed bundle")
	}
	got := s.CoinRecordsByPuzzleHash(bob.PuzzleHash(), rpc.CoinQuery{})
	if len(got) != 1 || got[0].Coin.Amount != 3000 || got[0].ConfirmedBlockIndex != b.Height || got[0].Timestamp != b.Timestamp {
		t.Fatalf("bob's coins: %+v", got)
	}
	change := s.CoinRecordsByPuzzleHash(alice.PuzzleHash(), rpc.CoinQuery{})
	if len(change) != 1 || change[0].Coin.Amount != 10_000-3000-100 {
		t.Fatalf("alice's coins: %+v", change)
	}
	r, _ := s.CoinRecord(coin.ID())
	if !r.Spent || r.SpentBlockIndex != b.Height {
		t.Fatalf("spent coin: %+v", r)
	}
	if n := len(s.CoinRecordsByPuzzleHash(alice.PuzzleHash(), rpc.CoinQuery{IncludeSpent: true})); n != 2 {
		t.Fatalf("%d of alice's coins including spent ones", n)
	}
	if spend, ok := s.PuzzleAndSolution(coin.ID()); !ok || spend.Coin != coin {
		t.Fatalf("puzzle and solution: %v", ok)
	}

	_, err = s.PushTx(sb)
	wantCode(t, err, DoubleSpend)
}

func TestRejections(t *testing.T) {
	s := New()
	alice := newWallet(1)
	coin := s.Mint(alice.PuzzleHash(), 1000)

	_, err := s.PushTx(chia.SpendBundle{})
	wantCode(t, err, InvalidSpendBundle)

	ghost := chia.Coin{PuzzleHash: alice.PuzzleHash(), Amount: 5}
	_, err = s.PushTx(alice.bundle(t, s, []chia.CoinSpend{alice.Spend(ghost)}))
	wantCode(t, err, UnknownUnspent)

	spends, _ := alice.Send([]chia.Coin{coin}, nil, 0, alice.PuzzleHash())
	unsigned := chia.SpendBundle{CoinSpends: spends}
	_, err = s.PushTx(unsigned)
	wantCode(t, err, BadAggregateSignature)

	spends = []chia.CoinSpend{alice.Spend(coin, conditions.CreateCoin(alice.PuzzleHash(), 2000))}
	_, err = s.PushTx(alice.bundle(t, s, spends))
	wantCode(t, err, MintingCoin)

	spends = []chia.CoinSpend{alice.Spend(coin, conditions.AssertSecondsRelative(60))}
	_, err = s.PushTx(alice.bundle(t, s, spends))
	wantCode(t, err, AssertSecondsRelativeFailed)
}

func TestReplaceByFee(t *testing.T) {
	s := New()
	alice := newWallet(1)
	coin := s.Mint(alice.PuzzleHash(), 1_000_000_000)
	withFee := func(fee uint64) chia.SpendBundle {
		spends, err := alice.Send([]chia.Coin{coin}, nil, fee, alice.PuzzleHash())
		if err != nil {
			t.Fatal(err)
		}
		return alice.bundle(t, s, spends)
	}
	push(t, s, withFee(0))
	// the same coin, without paying MinFeeIncrease more: kept aside
	status, err := s.PushTx(withFee(MinFeeIncrease - 1))
	wantCode(t, err, MempoolConflict)
	if status != rpc.StatusPending || len(s.Pending()) != 1 {
		t.Fatalf("status %q, %d pending", status, len(s.Pending()))
	}
	// enough more: replaces the first
	bump := withFee(MinFeeIncrease)
	push(t, s, bump)
	if m := s.Mempool(); len(m) != 1 || m[0].ID() != bump.ID() {
		t.Fatal("the bump did not replace the first bundle")
	}
	b := s.Farm()
	if len(b.Bundles) != 1 || b.Bundles[0].ID() != bump.ID() {
		t.Fatal("the block does not hold the bump")
	}
	// the pending conflict is retried and dropped: its coin is spent
	if len(s.Pending()) != 0 || len(s.Mempool()) != 0 {
		t.Fatalf("%d pending, %d in the mempool", len(s.Pending()), len(s.Mempool()))
	}
}

func TestHeightLock(t *testing.T) {
	s := New()
	alice, bob := newWallet(1), newWallet(2)
	coin := s.Mint(alice.PuzzleHash(), 1000)
	spends, _ := alice.Send([]chia.Coin{coin}, []standard.Payment{{PuzzleHash: bob.PuzzleHash(), Amount: 1000}}, 0,
		alice.PuzzleHash(), conditions.AssertHeightRelative(3))
	status, err := s.PushTx(alice.bundle(t, s, spends))
	wantCode(t, err, AssertHeightRelativeFailed)
	if status != rpc.StatusPending {
		t.Fatalf("status %q", status)
	}
	s.FarmBlocks(2)
	if len(s.Mempool()) != 0 {
		t.Fatal("the bundle joined the mempool two blocks after its coin")
	}
	s.Farm() // the peak is now three blocks after the coin's
	if len(s.Mempool()) != 1 || len(s.Pending()) != 0 {
		t.Fatal("the bundle did not move to the mempool")
	}
	b := s.Farm()
	if len(b.Bundles) != 1 || len(s.CoinRecordsByPuzzleHash(bob.PuzzleHash(), rpc.CoinQuery{})) != 1 {
		t.Fatal("the bundle was not farmed")
	}
}

// TestEphemeral spends a coin in the bundle that creates it, with the
// anyone-can-spend puzzle 1.
func TestEphemeral(t *testing.T) {
	s := New()
	acs := chia.Uint(1)
	ph := acs.TreeHash()
	a := s.Mint(ph, 10)
	b := chia.Coin{ParentCoinInfo: a.ID(), PuzzleHash: ph, Amount: 10}
	dest := chia.Bytes32{1}
	sb := chia.SpendBundle{CoinSpends: []chia.CoinSpend{
		chia.NewCoinSpend(a, acs, conditions.Program(conditions.CreateCoin(ph, 10))),
		chia.NewCoinSpend(b, acs, conditions.Program(conditions.CreateCoin(dest, 10), conditions.New(conditions.AssertEphemeralOp))),
	}}
	push(t, s, sb)
	blk := s.Farm()
	r, ok := s.CoinRecord(b.ID())
	if !ok || !r.Spent || r.ConfirmedBlockIndex != blk.Height || r.SpentBlockIndex != blk.Height {
		t.Fatalf("ephemeral coin: %+v", r)
	}
	unspent(t, s, chia.Coin{ParentCoinInfo: b.ID(), PuzzleHash: dest, Amount: 10})

	// a relative time lock on an ephemeral coin
	c := s.Mint(ph, 10)
	d := chia.Coin{ParentCoinInfo: c.ID(), PuzzleHash: ph, Amount: 10}
	_, err := s.PushTx(chia.SpendBundle{CoinSpends: []chia.CoinSpend{
		chia.NewCoinSpend(c, acs, conditions.Program(conditions.CreateCoin(ph, 10))),
		chia.NewCoinSpend(d, acs, conditions.Program(conditions.AssertHeightRelative(0))),
	}})
	wantCode(t, err, EphemeralRelativeCondition)
}

func TestCAT(t *testing.T) {
	s := New()
	alice, bob := newWallet(1), newWallet(2)
	xch := s.Mint(alice.PuzzleHash(), 1_000_000)
	issued, err := cat.IssueGenesisByCoinID(alice.Layer, []chia.Coin{xch}, 1000, 0, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.bundle(t, s, issued.Spends))
	s.Farm()

	// find the CAT as a wallet would: by hint, then the parent's spend
	cats := func(w wallet) []cat.Cat {
		var out []cat.Cat
		for _, r := range s.CoinRecordsByHint(w.PuzzleHash(), rpc.CoinQuery{}) {
			parent, ok := s.PuzzleAndSolution(r.Coin.ParentCoinInfo)
			if !ok {
				t.Fatalf("no spend for the parent of %s", r.Coin.ID())
			}
			c, err := cat.FromParentSpend(parent, r.Coin)
			if err != nil || c.AssetID != issued.AssetID {
				continue
			}
			out = append(out, c)
		}
		return out
	}
	mine := cats(alice)
	if len(mine) != 1 || mine[0].Coin.Amount != 1000 {
		t.Fatalf("alice's CATs: %+v", mine)
	}
	spends, err := cat.Send(alice.Layer, mine, []standard.Payment{standard.Hinted(bob.PuzzleHash(), 300)}, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.bundle(t, s, spends))
	s.Farm()
	if got := cats(bob); len(got) != 1 || got[0].Coin.Amount != 300 {
		t.Fatalf("bob's CATs: %+v", got)
	}
	if got := cats(alice); len(got) != 1 || got[0].Coin.Amount != 700 {
		t.Fatalf("alice's CATs: %+v", got)
	}
}

func TestSingleton(t *testing.T) {
	s := New()
	alice := newWallet(1)
	xch := s.Mint(alice.PuzzleHash(), 1_000_000)
	l, err := singleton.Launch(xch, alice.PuzzleHash(), 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	spends, err := alice.Send([]chia.Coin{xch}, nil, 0, alice.PuzzleHash(), l.Conditions...)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.bundle(t, s, append(spends, l.LauncherSpend)))
	s.Farm()
	unspent(t, s, l.Singleton.Coin)

	// collect a payment to the singleton while spending it to its owner
	p2 := s.Mint(singleton.P2PuzzleHash(l.Singleton.LauncherID), 5000)
	claim, conds := singleton.ClaimP2(l.Singleton, p2)
	inner := standard.Solution(append([]conditions.Condition{
		conditions.CreateCoin(alice.PuzzleHash(), 1),
		conditions.CreateCoin(alice.PuzzleHash(), 5000),
	}, conds...)...)
	spend, err := singleton.Spend(l.Singleton, alice.Puzzle(), inner)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.bundle(t, s, []chia.CoinSpend{spend, claim}))
	s.Farm()
	next, err := singleton.Next(spend, chia.Bytes32{})
	if err != nil {
		t.Fatal(err)
	}
	unspent(t, s, next.Coin)
	if r, _ := s.CoinRecord(p2.ID()); !r.Spent {
		t.Fatal("the payment to the singleton is unspent")
	}
}

func TestNFT(t *testing.T) {
	s := New()
	alice, bob := newWallet(1), newWallet(2)
	xch := s.Mint(alice.PuzzleHash(), 1_000_000)
	meta := nft.Metadata{DataURIs: []string{"https://example.com/a.png"}, DataHash: make([]byte, 32), EditionNumber: 1, EditionTotal: 1}
	m, err := nft.Mint(alice.Layer, xch, meta.Program(), &nft.Royalty{PuzzleHash: alice.PuzzleHash(), BasisPoints: 500}, bob.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	spends, err := alice.Send([]chia.Coin{xch}, nil, 0, alice.PuzzleHash(), m.Conditions...)
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, alice.bundle(t, s, append(spends, m.Spends...)))
	s.Farm()

	// bob finds it by hint, as a wallet would
	recs := s.CoinRecordsByHint(bob.PuzzleHash(), rpc.CoinQuery{})
	if len(recs) != 1 {
		t.Fatalf("bob's hinted coins: %v", recs)
	}
	parent, _ := s.PuzzleAndSolution(recs[0].Coin.ParentCoinInfo)
	n, err := nft.FromParentSpend(parent, recs[0].Coin)
	if err != nil || n.LauncherID != m.NFT.LauncherID {
		t.Fatalf("bob's NFT: %+v, %v", n, err)
	}

	// bob adds a URI, then sends it to alice
	spend, n, err := nft.UpdateMetadata(bob.Layer, n, nft.MetaURI, "https://example.com/a.json")
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, bob.bundle(t, s, []chia.CoinSpend{spend}))
	s.Farm()
	spend, n, err = nft.Transfer(bob.Layer, n, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	push(t, s, bob.bundle(t, s, []chia.CoinSpend{spend}))
	s.Farm()
	unspent(t, s, n.Coin)
	if md, _ := nft.ParseMetadata(n.Metadata); len(md.MetaURIs) != 1 {
		t.Fatalf("metadata %+v", md)
	}

	// alice cannot spend it as bob
	if _, _, err := nft.Transfer(bob.Layer, n, bob.PuzzleHash()); err == nil {
		t.Fatal("spent alice's NFT with bob's puzzle")
	}
}

// TestCopies changes the bundles the simulator takes and returns, and
// checks that its own stay as they were.
func TestCopies(t *testing.T) {
	s := New()
	alice := newWallet(1)
	coin := s.Mint(alice.PuzzleHash(), 10_000)
	spends, err := alice.Send([]chia.Coin{coin}, nil, 100, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	sb := alice.bundle(t, s, spends)
	want, wantSolution := sb.ID(), sb.CoinSpends[0].Solution.TreeHash()
	push(t, s, sb)
	sb.CoinSpends[0].Solution[0] ^= 1
	sb.CoinSpends[0] = chia.CoinSpend{}

	got := s.Mempool()
	got[0].CoinSpends[0].PuzzleReveal[0] ^= 1
	got[0].CoinSpends[0] = chia.CoinSpend{}
	if id := s.Mempool()[0].ID(); id != want {
		t.Fatalf("the mempool's bundle changed: %s, want %s", id, want)
	}

	b := s.Farm()
	b.Bundles[0].CoinSpends[0].Solution[0] ^= 1
	spend, ok := s.PuzzleAndSolution(coin.ID())
	if !ok {
		t.Fatal("no puzzle and solution")
	}
	spend.Solution[0] ^= 1
	if again, _ := s.PuzzleAndSolution(coin.ID()); again.Solution.TreeHash() != wantSolution {
		t.Fatal("the recorded spend changed")
	}
}

// TestHardFork2 spends across a hard fork 2: the sim keeps accepting
// spends, and prices their bytes by the interned spend list after it.
func TestHardFork2(t *testing.T) {
	forks := Forks{HardFork2: 10_000_001, SoftFork8: 0, SoftFork9: 0}
	s := New(WithForks(forks))
	alice, bob := newWallet(1), newWallet(2)
	send := func(coin chia.Coin) chia.SpendBundle {
		spends, err := alice.Send([]chia.Coin{coin}, []standard.Payment{{PuzzleHash: bob.PuzzleHash(), Amount: 1000}}, 0, alice.PuzzleHash())
		if err != nil {
			t.Fatal(err)
		}
		return alice.bundle(t, s, spends)
	}
	c1, c2 := s.Mint(alice.PuzzleHash(), 5000), s.Mint(alice.PuzzleHash(), 6000)
	before, after := forks.Flags(s.Height())|MempoolMode, forks.Flags(forks.HardFork2)|MempoolMode
	if before&InternedSpendList != 0 || after&InternedSpendList == 0 {
		t.Fatalf("flags before %#x, after %#x", before, after)
	}

	push(t, s, send(c1))
	s.Farm()
	if s.Height() < forks.HardFork2 {
		t.Fatalf("height %d, before the fork", s.Height())
	}
	sb := send(c2)
	push(t, s, sb)
	s.Farm()
	if got := s.CoinRecordsByPuzzleHash(bob.PuzzleHash(), rpc.CoinQuery{}); len(got) != 2 {
		t.Fatalf("bob has %d coins, not 2", len(got))
	}

	old, err := Validate(sb, MaxTxCost, before|DontValidateSignature, s.Network())
	if err != nil {
		t.Fatal(err)
	}
	conds, err := Validate(sb, MaxTxCost, after|DontValidateSignature, s.Network())
	if err != nil {
		t.Fatal(err)
	}
	interned, err := internedCost(sb.CoinSpends)
	if err != nil {
		t.Fatal(err)
	}
	// two spends of one puzzle share it: it counts once
	two, err := alice.Send([]chia.Coin{c1, c2}, []standard.Payment{{PuzzleHash: bob.PuzzleHash(), Amount: 1000}}, 0, alice.PuzzleHash())
	if err != nil {
		t.Fatal(err)
	}
	both, err := internedCost(two)
	if err != nil {
		t.Fatal(err)
	}
	if puzzle := uint64(len(two[0].PuzzleReveal)) * CostPerByte; both > 2*interned-puzzle {
		t.Errorf("two spends of one puzzle cost %d; one costs %d", both, interned)
	}
	if conds.Cost != interned+conds.ExecutionCost+conds.ConditionCost || conds.Cost == old.Cost {
		t.Errorf("cost after the fork %d (interned %d, exec %d, cond %d); before %d",
			conds.Cost, interned, conds.ExecutionCost, conds.ConditionCost, old.Cost)
	}
}

func TestNetworkForks(t *testing.T) {
	if f := New(WithNetwork(network.Testnet11)).forks; *f != Testnet11Forks {
		t.Errorf("a testnet11 sim has forks %+v", *f)
	}
	if f := New().forks; *f != MainnetForks {
		t.Errorf("a mainnet sim has forks %+v", *f)
	}
	mine := Forks{HardFork2: 7}
	if f := New(WithForks(mine), WithNetwork(network.Testnet11)).forks; *f != mine {
		t.Errorf("WithForks gave forks %+v", *f)
	}
}
