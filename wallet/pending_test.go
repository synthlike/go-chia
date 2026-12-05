package wallet

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sign"
	"github.com/synthlike/go-chia/sim"
)

func TestExplainRange(t *testing.T) {
	k := FromMaster(master(t))
	k.Derive(2)
	me := k.Key(0).Layer()
	stranger := chia.Bytes32{0x55}
	coin := func(n byte, amount uint64) chia.Coin {
		return chia.Coin{ParentCoinInfo: chia.Bytes32{n}, PuzzleHash: k.Key(0).PuzzleHash, Amount: amount}
	}
	run := func(spends ...chia.CoinSpend) (Explanation, error) {
		return Explain(spends, k, sim.New().Network())
	}

	// the boundary: losing 2^63 mojos is math.MinInt64
	c := coin(1, 1<<63)
	e, err := run(me.Spend(c, conditions.CreateCoin(stranger, c.Amount)))
	if err != nil || !slices.Equal(e.Changes, []Change{xchChange(math.MinInt64)}) {
		t.Errorf("losing 2^63: %v, %v", e.Changes, err)
	}
	// one mojo more; int64 conversion made it look like a gain
	c = coin(2, 1<<63+1)
	if _, err := run(me.Spend(c, conditions.CreateCoin(stranger, c.Amount))); !errors.Is(err, ErrOutOfRange) {
		t.Errorf("losing 2^63+1: %v, want ErrOutOfRange", err)
	}
	// a fee beyond an int64, with no holder, so that only the fee is
	// out of range
	c = coin(3, math.MaxUint64)
	if _, err := Explain([]chia.CoinSpend{me.Spend(c)}, nil, sim.New().Network()); !errors.Is(err, ErrOutOfRange) {
		t.Errorf("fee of MaxUint64: %v, want ErrOutOfRange", err)
	}
	// totals beyond an int64 that net out fit: two such coins back to the
	// wallet, a CAT supply change of 0 alike
	a, b := coin(4, math.MaxUint64), coin(5, math.MaxUint64)
	e, err = run(
		me.Spend(a, conditions.CreateCoin(k.Key(1).PuzzleHash, a.Amount)),
		me.Spend(b, conditions.CreateCoin(k.Key(1).PuzzleHash, b.Amount-1)),
	)
	if err != nil || e.Fee != 1 || !slices.Equal(e.Changes, []Change{xchChange(-1)}) {
		t.Errorf("large coins back to the wallet: %+v, %v", e, err)
	}
}

func TestExplainMessages(t *testing.T) {
	k := FromMaster(master(t))
	k.Derive(2)
	s := sim.New()
	ca := s.Mint(k.Key(0).PuzzleHash, 1000)
	cb := s.Mint(k.Key(1).PuzzleHash, 2000)
	s.Farm()
	la, lb := k.Key(0).Layer(), k.Key(1).Layer()
	msg := []byte("hello")
	id := func(c chia.Coin) chia.Program { i := c.ID(); return chia.Atom(i[:]) }
	atom := func(b chia.Bytes32) chia.Program { return chia.Atom(b[:]) }

	unmatched := func(name string, want int, spends ...chia.CoinSpend) {
		t.Helper()
		e := explain(t, spends, k)
		if len(e.Unmatched) != want {
			t.Errorf("%s: unmatched %v, want %d", name, e.Unmatched, want)
		}
	}

	// coin ID to coin ID (mode 0b111_111)
	send := la.Spend(ca, conditions.SendMessage(0b111_111, msg, id(cb)))
	recv := lb.Spend(cb, conditions.ReceiveMessage(0b111_111, msg, id(ca)))
	unmatched("sent alone", 1, send)
	unmatched("received alone", 1, recv)
	unmatched("both", 0, send, recv)

	// the simulator agrees
	for _, tc := range []struct {
		name   string
		spends []chia.CoinSpend
		want   sim.Code
	}{
		{"sent alone", []chia.CoinSpend{send}, sim.MessageNotSentOrReceived},
		{"both", []chia.CoinSpend{send, recv}, 0},
	} {
		sb, err := sign.SpendBundle(context.Background(), tc.spends, s.Network(), k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sim.Validate(sb, sim.MaxBlockCost/2, sim.MempoolMode, s.Network()); sim.ErrorCode(err) != tc.want {
			t.Errorf("sim, %s: %v, want %v", tc.name, err, tc.want)
		}
	}

	// the sender commits to its parent and amount (0b101), the receiver
	// to its puzzle hash (0b010)
	send = la.Spend(ca, conditions.SendMessage(0b101_010, msg, atom(cb.PuzzleHash)))
	recv = lb.Spend(cb, conditions.ReceiveMessage(0b101_010, msg, atom(ca.ParentCoinInfo), chia.Uint(ca.Amount)))
	unmatched("mixed modes", 0, send, recv)
	wrong := lb.Spend(cb, conditions.ReceiveMessage(0b101_010, msg, atom(ca.ParentCoinInfo), chia.Uint(ca.Amount+1)))
	unmatched("the wrong amount", 2, send, wrong)

	// two sent, one received: one is left over
	twice := la.Spend(ca, conditions.SendMessage(0b111_111, msg, id(cb)), conditions.SendMessage(0b111_111, msg, id(cb)))
	once := lb.Spend(cb, conditions.ReceiveMessage(0b111_111, msg, id(ca)))
	unmatched("sent twice, received once", 1, twice, once)

	// a mode beyond six bits can never be received
	bad := la.Spend(ca, conditions.SendMessage(0b100_0000, msg))
	if _, err := Explain([]chia.CoinSpend{bad}, k, s.Network()); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Errorf("mode 64: %v", err)
	}
}

func TestExplainEphemeral(t *testing.T) {
	k := FromMaster(master(t))
	k.Derive(2)
	me := k.Key(0).Layer()
	parent := chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: k.Key(0).PuzzleHash, Amount: 100}
	child := chia.Coin{ParentCoinInfo: parent.ID(), PuzzleHash: k.Key(0).PuzzleHash, Amount: 100}
	spendChild := me.Spend(child, conditions.AssertEphemeral())
	if e := explain(t, []chia.CoinSpend{spendChild}, k); len(e.Unmatched) != 1 {
		t.Errorf("alone: unmatched %v", e.Unmatched)
	}
	both := []chia.CoinSpend{me.Spend(parent, conditions.CreateCoin(child.PuzzleHash, child.Amount)), spendChild}
	if e := explain(t, both, k); len(e.Unmatched) != 0 {
		t.Errorf("with its parent: unmatched %v", e.Unmatched)
	}
}

func TestExplainTimeLocks(t *testing.T) {
	k := FromMaster(master(t))
	k.Derive(2)
	s := sim.New()
	coin := s.Mint(k.Key(0).PuzzleHash, 1000)
	s.Farm()
	me := k.Key(0).Layer()
	records := func(e Explanation) map[chia.Bytes32]rpc.CoinRecord {
		r := map[chia.Bytes32]rpc.CoinRecord{}
		for _, c := range e.TimeLocks.Coins {
			if rec, ok := s.CoinRecord(c.CoinID); ok {
				r[c.CoinID] = rec
			}
		}
		return r
	}
	check := func(e Explanation) sim.Code {
		return sim.ErrorCode(e.TimeLocks.Check(records(e), s.Height(), s.Timestamp(), false))
	}

	// spendable 3 blocks after the coin, and until an expiry, as an offer
	// may be
	expiry := s.Timestamp() + 3600
	spends := []chia.CoinSpend{me.Spend(coin,
		conditions.CreateCoin(k.Key(1).PuzzleHash, 1000),
		conditions.AssertHeightRelative(3),
		conditions.AssertBeforeSecondsAbsolute(expiry),
		conditions.AssertBeforeSecondsAbsolute(expiry+100), // the earlier holds
	)}
	e := explain(t, spends, k)
	tl := e.TimeLocks
	if tl.IsZero() || tl.BeforeSecondsAbsolute == nil || *tl.BeforeSecondsAbsolute != expiry || len(tl.Coins) != 1 ||
		tl.Coins[0].CoinID != coin.ID() || tl.Coins[0].HeightRelative == nil || *tl.Coins[0].HeightRelative != 3 {
		t.Fatalf("time locks %+v", tl)
	}

	// too early: Check and the simulator give the same reason
	if got := check(e); got != sim.AssertHeightRelativeFailed {
		t.Errorf("too early: Check %v", got)
	}
	sb, err := sign.SpendBundle(context.Background(), spends, s.Network(), k)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.PushTx(sb); status != rpc.StatusPending || sim.ErrorCode(err) != sim.AssertHeightRelativeFailed {
		t.Errorf("too early: PushTx %s, %v", status, err)
	}
	// at the boundary the lock is satisfied, and the simulator, which
	// kept the bundle pending, includes it in the next block
	for confirmed := mustRecord(t, s, coin).ConfirmedBlockIndex; s.Height() < confirmed+3; {
		s.Farm()
	}
	if got := check(e); got != 0 {
		t.Errorf("at height relative 3: Check %v", got)
	}
	s.Farm()
	if r := mustRecord(t, s, coin); !r.Spent {
		t.Error("the simulator did not include the bundle once its lock was satisfied")
	}

	// past the expiry
	if err := tl.Check(records(e), s.Height(), expiry, false); sim.ErrorCode(err) != sim.AssertBeforeSecondsAbsoluteFailed {
		t.Errorf("at the expiry: %v", err)
	}
	if err := tl.Check(records(e), s.Height(), expiry-1, false); err != nil {
		t.Errorf("a second before the expiry: %v", err)
	}
	// the coin record is needed
	if err := tl.Check(nil, s.Height(), s.Timestamp(), false); sim.ErrorCode(err) != sim.InvalidCoinId {
		t.Errorf("without the coin record: %v", err)
	}

	if e := explain(t, []chia.CoinSpend{me.Spend(coin)}, k); !e.TimeLocks.IsZero() {
		t.Errorf("no locks: %+v", e.TimeLocks)
	}
}

func mustRecord(t *testing.T, s *sim.Sim, c chia.Coin) rpc.CoinRecord {
	t.Helper()
	r, ok := s.CoinRecord(c.ID())
	if !ok {
		t.Fatalf("no record of coin %s", c.ID())
	}
	return r
}

func TestExplainTimeLockArguments(t *testing.T) {
	k := FromMaster(master(t))
	me := k.Key(0).Layer()
	coin := chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: k.Key(0).PuzzleHash, Amount: 100}
	raw := func(op conditions.Opcode, b ...byte) conditions.Condition { return conditions.New(op, chia.Atom(b)) }
	for _, tc := range []struct {
		name  string
		conds []conditions.Condition
		err   string // "" for none
		check func(TimeLocks) bool
	}{
		{"height absolute in 4 bytes", []conditions.Condition{raw(conditions.AssertHeightAbsoluteOp, 0x7f, 0xff, 0xff, 0xff)}, "",
			func(l TimeLocks) bool { return l.HeightAbsolute == 0x7fffffff }},
		{"height absolute with a sign byte", []conditions.Condition{raw(conditions.AssertHeightAbsoluteOp, 0, 0xff, 0xff, 0xff, 0xff)}, "",
			func(l TimeLocks) bool { return l.HeightAbsolute == math.MaxUint32 }},
		{"height absolute beyond 4 bytes", []conditions.Condition{raw(conditions.AssertHeightAbsoluteOp, 1, 0, 0, 0, 0)}, "never", nil},
		{"negative height absolute: always satisfied", []conditions.Condition{raw(conditions.AssertHeightAbsoluteOp, 0xff)}, "",
			func(l TimeLocks) bool { return l.IsZero() }},
		{"negative before seconds", []conditions.Condition{raw(conditions.AssertBeforeSecondsAbsoluteOp, 0xff)}, "never", nil},
		{"before height beyond 4 bytes: always satisfied", []conditions.Condition{raw(conditions.AssertBeforeHeightAbsoluteOp, 1, 0, 0, 0, 0)}, "",
			func(l TimeLocks) bool { return l.IsZero() }},
		{"negative relative height: needs the coin record", []conditions.Condition{raw(conditions.AssertHeightRelativeOp, 0xff)}, "",
			func(l TimeLocks) bool {
				return len(l.Coins) == 1 && l.Coins[0].HeightRelative == nil && l.Coins[0].CoinID == coin.ID()
			}},
		{"a redundant leading zero", []conditions.Condition{raw(conditions.AssertSecondsAbsoluteOp, 0, 1)}, "malformed", nil},
		{"no argument", []conditions.Condition{conditions.New(conditions.AssertSecondsRelativeOp)}, "malformed", nil},
		{"before equal to after", []conditions.Condition{conditions.AssertHeightAbsolute(10), conditions.AssertBeforeHeightAbsolute(10)}, "never", nil},
		{"one height apart", []conditions.Condition{conditions.AssertHeightAbsolute(10), conditions.AssertBeforeHeightAbsolute(11)}, "",
			func(l TimeLocks) bool { return l.HeightAbsolute == 10 && *l.BeforeHeightAbsolute == 11 }},
		{"relative before equal to after", []conditions.Condition{conditions.AssertSecondsRelative(60),
			conditions.New(conditions.AssertBeforeSecondsRelativeOp, chia.Uint(60))}, "never", nil},
		{"two birth heights", []conditions.Condition{conditions.AssertMyBirthHeight(5), conditions.AssertMyBirthHeight(6)}, "never", nil},
	} {
		e, err := Explain([]chia.CoinSpend{me.Spend(coin, tc.conds...)}, k, sim.New().Network())
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: %v, want an error saying %q", tc.name, err, tc.err)
			}
		case err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case !tc.check(e.TimeLocks):
			t.Errorf("%s: %+v", tc.name, e.TimeLocks)
		}
	}

	// a relative lock on a coin the bundle creates: there is no record
	child := chia.Coin{ParentCoinInfo: coin.ID(), PuzzleHash: coin.PuzzleHash, Amount: 100}
	spends := []chia.CoinSpend{
		me.Spend(coin, conditions.CreateCoin(child.PuzzleHash, child.Amount)),
		me.Spend(child, conditions.AssertHeightRelative(1)),
	}
	if _, err := Explain(spends, k, sim.New().Network()); err == nil || !strings.Contains(err.Error(), "no record") {
		t.Errorf("relative lock on an ephemeral coin: %v", err)
	}
}
