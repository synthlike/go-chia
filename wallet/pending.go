package wallet

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/rpc"
	"github.com/synthlike/go-chia/sim"
)

// This file reads the conditions whose outcome depends on more than the
// bundle's own spends: messages (CHIP-25), which another spend must
// receive or send, and time locks, which depend on the chain and on coin
// records. It follows the simulator's reading of them (sim/parse.go),
// which follows chia_rs.

// TimeLocks are a bundle's time locks: the heights and times at which a
// block may include it. Absolute locks depend only on the chain; the
// locks of each coin in Coins depend also on that coin's record, when and
// where it was created.
type TimeLocks struct {
	// The bundle is valid only after a block at height HeightAbsolute or
	// with timestamp SecondsAbsolute (0 for none), and before a block at
	// height BeforeHeightAbsolute or with timestamp BeforeSecondsAbsolute
	// (nil for none).
	HeightAbsolute        uint32
	SecondsAbsolute       uint64
	BeforeHeightAbsolute  *uint32
	BeforeSecondsAbsolute *uint64
	// Coins are the spent coins whose locks are relative to their coin
	// records, or that assert their birth, in the order of the spends.
	Coins []CoinTimeLocks
}

// CoinTimeLocks are the time locks of one spent coin, relative to the
// height and timestamp of the block that created it; nil means none. A
// coin listed with no locks still depends on its record: its spend has a
// relative lock that is always satisfied, which means the coin must
// exist before the bundle (it cannot be ephemeral).
type CoinTimeLocks struct {
	CoinID                                               chia.Bytes32
	HeightRelative, BeforeHeightRelative, BirthHeight    *uint32
	SecondsRelative, BeforeSecondsRelative, BirthSeconds *uint64
}

// IsZero reports whether there are no time locks: the bundle's validity
// does not depend on the height, the time or any coin record.
func (t TimeLocks) IsZero() bool {
	return t.HeightAbsolute == 0 && t.SecondsAbsolute == 0 && t.BeforeHeightAbsolute == nil &&
		t.BeforeSecondsAbsolute == nil && len(t.Coins) == 0
}

// Check checks the time locks for a block after the one at prevHeight
// with timestamp, as sim.CheckTimeLocks does: records must hold the
// record of each coin in Coins, and nowrap is whether hard fork 2 is
// active. A failure is a *sim.Error naming the lock, such as
// ASSERT_BEFORE_SECONDS_ABSOLUTE_FAILED.
func (t TimeLocks) Check(records map[chia.Bytes32]rpc.CoinRecord, prevHeight uint32, timestamp uint64, nowrap bool) error {
	b := &sim.BundleConditions{
		HeightAbsolute: t.HeightAbsolute, SecondsAbsolute: t.SecondsAbsolute,
		BeforeHeightAbsolute: t.BeforeHeightAbsolute, BeforeSecondsAbsolute: t.BeforeSecondsAbsolute,
	}
	for _, c := range t.Coins {
		b.Spends = append(b.Spends, sim.SpendConditions{
			CoinID:         c.CoinID,
			HeightRelative: c.HeightRelative, BeforeHeightRelative: c.BeforeHeightRelative, BirthHeight: c.BirthHeight,
			SecondsRelative: c.SecondsRelative, BeforeSecondsRelative: c.BeforeSecondsRelative, BirthSeconds: c.BirthSeconds,
		})
	}
	return sim.CheckTimeLocks(records, b, prevHeight, timestamp, nowrap)
}

// lockReader collects time locks as Explain reads each spend's
// conditions.
type lockReader struct {
	locks TimeLocks
	index map[chia.Bytes32]int // into locks.Coins
}

// coin is the entry of the coin id, which it adds if there is none.
func (r *lockReader) coin(id chia.Bytes32) *CoinTimeLocks {
	if r.index == nil {
		r.index = map[chia.Bytes32]int{}
	}
	i, ok := r.index[id]
	if !ok {
		i = len(r.locks.Coins)
		r.index[id] = i
		r.locks.Coins = append(r.locks.Coins, CoinTimeLocks{CoinID: id})
	}
	return &r.locks.Coins[i]
}

// What a time lock's argument means when it is negative or larger than
// the lock's size, as sim's parseArgs decides.
type outOfRange int

const (
	never  outOfRange = iota // the bundle can never be valid
	always                   // the lock is always satisfied
)

// read takes c if it is a time lock of the spend of coin id. It fails if
// the lock can never be satisfied.
func (r *lockReader) read(id chia.Bytes32, c conditions.Condition) error {
	var size int
	var neg, big outOfRange
	switch c.Opcode {
	case conditions.AssertHeightAbsoluteOp, conditions.AssertHeightRelativeOp:
		size, neg, big = 4, always, never
	case conditions.AssertSecondsAbsoluteOp, conditions.AssertSecondsRelativeOp:
		size, neg, big = 8, always, never
	case conditions.AssertBeforeHeightAbsoluteOp, conditions.AssertBeforeHeightRelativeOp:
		size, neg, big = 4, never, always
	case conditions.AssertBeforeSecondsAbsoluteOp, conditions.AssertBeforeSecondsRelativeOp:
		size, neg, big = 8, never, always
	case conditions.AssertMyBirthHeightOp:
		size, neg, big = 4, never, never
	case conditions.AssertMyBirthSecondsOp:
		size, neg, big = 8, never, never
	default:
		return nil
	}
	relative := c.Opcode != conditions.AssertHeightAbsoluteOp && c.Opcode != conditions.AssertSecondsAbsoluteOp &&
		c.Opcode != conditions.AssertBeforeHeightAbsoluteOp && c.Opcode != conditions.AssertBeforeSecondsAbsoluteOp
	if len(c.Args) == 0 {
		return fmt.Errorf("malformed %s", c)
	}
	v, res, ok := sanitizeUint(c.Args[0], size)
	if !ok {
		return fmt.Errorf("malformed %s", c)
	}
	if res != inRange {
		if (res == negative && neg == never) || (res == tooLarge && big == never) {
			return fmt.Errorf("%s can never be satisfied", c)
		}
		if relative {
			r.coin(id) // satisfied, but the coin must not be ephemeral
		}
		return nil
	}

	l := &r.locks
	h, s := uint32(v), v
	switch c.Opcode {
	case conditions.AssertHeightAbsoluteOp:
		l.HeightAbsolute = max(l.HeightAbsolute, h)
	case conditions.AssertSecondsAbsoluteOp:
		l.SecondsAbsolute = max(l.SecondsAbsolute, s)
	case conditions.AssertBeforeHeightAbsoluteOp:
		l.BeforeHeightAbsolute = minPtr(l.BeforeHeightAbsolute, h)
	case conditions.AssertBeforeSecondsAbsoluteOp:
		l.BeforeSecondsAbsolute = minPtr(l.BeforeSecondsAbsolute, s)
	case conditions.AssertHeightRelativeOp:
		cl := r.coin(id)
		cl.HeightRelative = maxPtr(cl.HeightRelative, h)
	case conditions.AssertSecondsRelativeOp:
		cl := r.coin(id)
		cl.SecondsRelative = maxPtr(cl.SecondsRelative, s)
	case conditions.AssertBeforeHeightRelativeOp:
		cl := r.coin(id)
		cl.BeforeHeightRelative = minPtr(cl.BeforeHeightRelative, h)
	case conditions.AssertBeforeSecondsRelativeOp:
		cl := r.coin(id)
		cl.BeforeSecondsRelative = minPtr(cl.BeforeSecondsRelative, s)
	case conditions.AssertMyBirthHeightOp:
		cl := r.coin(id)
		if cl.BirthHeight != nil && *cl.BirthHeight != h {
			return fmt.Errorf("%s can never be satisfied: the spend asserts another birth height", c)
		}
		cl.BirthHeight = &h
	case conditions.AssertMyBirthSecondsOp:
		cl := r.coin(id)
		if cl.BirthSeconds != nil && *cl.BirthSeconds != s {
			return fmt.Errorf("%s can never be satisfied: the spend asserts another birth time", c)
		}
		cl.BirthSeconds = &s
	}
	return nil
}

// check fails if the locks contradict each other, as the simulator's
// ImpossibleHeightAbsoluteConstraints and the like, or lock a coin that
// the bundle creates, which has no record (EphemeralRelativeCondition).
func (r *lockReader) check(ephemeral map[chia.Bytes32]bool) error {
	l := r.locks
	if l.BeforeHeightAbsolute != nil && *l.BeforeHeightAbsolute <= l.HeightAbsolute {
		return fmt.Errorf("the bundle's height locks can never be satisfied together")
	}
	if l.BeforeSecondsAbsolute != nil && *l.BeforeSecondsAbsolute <= l.SecondsAbsolute {
		return fmt.Errorf("the bundle's time locks can never be satisfied together")
	}
	for _, c := range l.Coins {
		if c.HeightRelative != nil && c.BeforeHeightRelative != nil && *c.BeforeHeightRelative <= *c.HeightRelative {
			return fmt.Errorf("coin %s: its relative height locks can never be satisfied together", c.CoinID)
		}
		if c.SecondsRelative != nil && c.BeforeSecondsRelative != nil && *c.BeforeSecondsRelative <= *c.SecondsRelative {
			return fmt.Errorf("coin %s: its relative time locks can never be satisfied together", c.CoinID)
		}
		if ephemeral[c.CoinID] {
			return fmt.Errorf("coin %s: the bundle creates it, so it has no record for its relative lock", c.CoinID)
		}
	}
	return nil
}

type uintResult int

const (
	inRange uintResult = iota
	negative
	tooLarge
)

// sanitizeUint reads an unsigned integer of at most size bytes, as
// chia_rs's sanitize_uint: a negative or too large number is reported, a
// redundant leading zero is malformed (ok false).
func sanitizeUint(p chia.Program, size int) (uint64, uintResult, bool) {
	b, ok := p.AtomBytes()
	if !ok {
		return 0, 0, false
	}
	if len(b) == 0 {
		return 0, inRange, true
	}
	if b[0]&0x80 != 0 {
		return 0, negative, true
	}
	if (len(b) == 1 && b[0] == 0) || (len(b) > 1 && b[0] == 0 && b[1]&0x80 == 0) {
		return 0, 0, false
	}
	limit := size
	if b[0] == 0 {
		limit++
	}
	if len(b) > limit {
		return 0, tooLarge, true
	}
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v, inRange, true
}

func maxPtr[T uint32 | uint64](p *T, v T) *T {
	if p != nil && *p > v {
		v = *p
	}
	return &v
}

func minPtr[T uint32 | uint64](p *T, v T) *T {
	if p != nil && *p < v {
		v = *p
	}
	return &v
}

// message is a SEND_MESSAGE or RECEIVE_MESSAGE condition, by the key
// that pairs a message sent with one received: the sender's side, the
// receiver's side and the message.
type message struct {
	key  string
	sent bool
	cond conditions.Condition
}

// Message modes: the bits of each side say which of the coin's parent,
// puzzle hash and amount the message commits to; all three mean its ID.
const (
	modeParent = 0b100
	modePuzzle = 0b010
	modeAmount = 0b001
	modeCoinID = 0b111
)

// readMessage reads a message condition of the spend of coin, whose ID
// is id.
func readMessage(coin chia.Coin, id chia.Bytes32, c conditions.Condition) (message, error) {
	bad := fmt.Errorf("malformed %s", c)
	if len(c.Args) < 2 {
		return message{}, bad
	}
	mode, ok := c.Args[0].AsUint64()
	if !ok || mode > 0b11_1111 {
		return message{}, bad
	}
	msg, ok := c.Args[1].AtomBytes()
	if !ok || len(msg) > 1024 {
		return message{}, bad
	}
	sent := c.Opcode == conditions.SendMessageOp
	self, otherMode := byte(mode>>3), byte(mode&7)
	if !sent {
		self, otherMode = otherMode, self
	}
	other, ok := otherSide(otherMode, c.Args[2:])
	if !ok {
		return message{}, bad
	}
	mine := ownSide(self, coin, id)
	src, dst := mine, other
	if !sent {
		src, dst = other, mine
	}
	return message{key: string(src) + string(dst) + string(msg), sent: sent, cond: c}, nil
}

// ownSide is the spend's own side of a message, as a key.
func ownSide(mode byte, coin chia.Coin, id chia.Bytes32) []byte {
	key := []byte{mode}
	if mode == modeCoinID {
		return append(key, id[:]...)
	}
	if mode&modeParent != 0 {
		key = append(key, coin.ParentCoinInfo[:]...)
	}
	if mode&modePuzzle != 0 {
		key = append(key, coin.PuzzleHash[:]...)
	}
	if mode&modeAmount != 0 {
		key = binary.BigEndian.AppendUint64(key, coin.Amount)
	}
	return key
}

// otherSide is the other side of a message, read from the condition's
// arguments after the message, as a key.
func otherSide(mode byte, args []chia.Program) ([]byte, bool) {
	key := []byte{mode}
	next := func() (chia.Program, bool) {
		if len(args) == 0 {
			return nil, false
		}
		a := args[0]
		args = args[1:]
		return a, true
	}
	bytes32 := func() bool {
		a, ok := next()
		if !ok {
			return false
		}
		b, ok := a.AsBytes32()
		key = append(key, b[:]...)
		return ok
	}
	if mode == modeCoinID {
		return key, bytes32()
	}
	if mode&modeParent != 0 && !bytes32() {
		return nil, false
	}
	if mode&modePuzzle != 0 && !bytes32() {
		return nil, false
	}
	if mode&modeAmount != 0 {
		a, ok := next()
		if !ok {
			return nil, false
		}
		amount, ok := a.AsUint64()
		if !ok {
			return nil, false
		}
		key = binary.BigEndian.AppendUint64(key, amount)
	}
	return key, true
}

// unmatchedMessages are the messages sent that no spend receives and
// those received that no spend sends: for each key, as many of the
// later conditions on the side that has more.
func unmatchedMessages(msgs []message) []conditions.Condition {
	balance := map[string]int{}
	for _, m := range msgs {
		if m.sent {
			balance[m.key]++
		} else {
			balance[m.key]--
		}
	}
	var r []conditions.Condition
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		switch n := balance[m.key]; {
		case n > 0 && m.sent:
			balance[m.key]--
		case n < 0 && !m.sent:
			balance[m.key]++
		default:
			continue
		}
		r = append(r, m.cond)
	}
	slices.Reverse(r)
	return r
}
