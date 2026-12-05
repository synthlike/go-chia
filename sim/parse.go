package sim

import (
	"encoding/binary"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-clvm"
)

// This file parses condition arguments as chia_rs's parse_args and its
// sanitizers do, error for error.

type condKind int

const (
	kSkip condKind = iota
	kSkipRelative
	kAggSig
	kCreateCoin
	kReserveFee
	kCreateCoinAnnouncement
	kCreatePuzzleAnnouncement
	kAssertCoinAnnouncement
	kAssertPuzzleAnnouncement
	kConcurrentSpend
	kConcurrentPuzzle
	kMyCoinID
	kMyParentID
	kMyPuzzleHash
	kMyAmount
	kMyBirthSeconds
	kMyBirthHeight
	kSecondsRelative
	kSecondsAbsolute
	kHeightRelative
	kHeightAbsolute
	kBeforeSecondsRelative
	kBeforeSecondsAbsolute
	kBeforeHeightRelative
	kBeforeHeightAbsolute
	kEphemeral
	kSoftfork
	kSendMessage
	kReceiveMessage
)

type condition struct {
	kind    condKind
	u       uint64       // amount, fee, height, seconds or softfork cost
	hash    chia.Bytes32 // puzzle hash, coin ID or announcement ID
	hint    []byte
	pk, msg []byte
	mode    byte   // the sender's or receiver's own mode, for messages
	spendID []byte // the other side of a message, as a key
}

func first(a *clvm.Allocator, n clvm.NodePtr) (clvm.NodePtr, error) {
	f, _, ok := a.Pair(n)
	if !ok {
		return 0, fail(InvalidCondition)
	}
	return f, nil
}

func rest(a *clvm.Allocator, n clvm.NodePtr) (clvm.NodePtr, error) {
	_, r, ok := a.Pair(n)
	if !ok {
		return 0, fail(InvalidCondition)
	}
	return r, nil
}

// nextItem splits a list; ok is false at a nil terminator.
func nextItem(a *clvm.Allocator, n clvm.NodePtr) (item, next clvm.NodePtr, ok bool, err error) {
	if f, r, isPair := a.Pair(n); isPair {
		return f, r, true, nil
	}
	if a.AtomLen(n) == 0 {
		return 0, 0, false, nil
	}
	return 0, 0, false, fail(InvalidCondition)
}

func atom(a *clvm.Allocator, n clvm.NodePtr, c Code) ([]byte, error) {
	if n.IsPair() {
		return nil, fail(c)
	}
	return a.Atom(n), nil
}

func checkNil(a *clvm.Allocator, n clvm.NodePtr) error {
	b, err := atom(a, n, InvalidCondition)
	if err != nil {
		return err
	}
	if len(b) != 0 {
		return fail(InvalidCondition)
	}
	return nil
}

func hashArg(a *clvm.Allocator, n clvm.NodePtr, size int, c Code) ([]byte, error) {
	b, err := atom(a, n, c)
	if err != nil {
		return nil, err
	}
	if len(b) != size {
		return nil, fail(c)
	}
	return b, nil
}

func bytes32Arg(a *clvm.Allocator, n clvm.NodePtr, c Code) (chia.Bytes32, error) {
	b, err := hashArg(a, n, 32, c)
	if err != nil {
		return chia.Bytes32{}, err
	}
	return chia.Bytes32(b), nil
}

func messageArg(a *clvm.Allocator, n clvm.NodePtr, c Code) ([]byte, error) {
	b, err := atom(a, n, c)
	if err != nil {
		return nil, err
	}
	if len(b) > 1024 {
		return nil, fail(c)
	}
	return b, nil
}

type uintResult int

const (
	uintOK uintResult = iota
	uintNegative
	uintTooBig
)

// sanitizeUint reads an unsigned integer of at most maxSize bytes, as
// chia_rs's sanitize_uint: negative numbers and too-large numbers are
// reported rather than rejected, but redundant leading zeros are errors.
func sanitizeUint(a *clvm.Allocator, n clvm.NodePtr, maxSize int, c Code) (uint64, uintResult, error) {
	b, err := atom(a, n, c)
	if err != nil {
		return 0, 0, err
	}
	if len(b) == 0 {
		return 0, uintOK, nil
	}
	if b[0]&0x80 != 0 {
		return 0, uintNegative, nil
	}
	if (len(b) == 1 && b[0] == 0) || (len(b) > 1 && b[0] == 0 && b[1]&0x80 == 0) {
		return 0, 0, fail(c)
	}
	limit := maxSize
	if b[0] == 0 {
		limit++
	}
	if len(b) > limit {
		return 0, uintTooBig, nil
	}
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v, uintOK, nil
}

// amountArg is parse_amount: any overflow is the error c.
func amountArg(a *clvm.Allocator, n clvm.NodePtr, c Code) (uint64, error) {
	v, r, err := sanitizeUint(a, n, 8, c)
	if err != nil {
		return 0, err
	}
	if r != uintOK {
		return 0, fail(c)
	}
	return v, nil
}

// coinAmountArg is the amount of CREATE_COIN and of message spend IDs.
func coinAmountArg(a *clvm.Allocator, n clvm.NodePtr) (uint64, error) {
	v, r, err := sanitizeUint(a, n, 8, rInvalidCoinAmount)
	if err != nil {
		return 0, err
	}
	switch r {
	case uintTooBig:
		return 0, fail(CoinAmountExceedsMaximum)
	case uintNegative:
		return 0, fail(CoinAmountNegative)
	}
	return v, nil
}

// knownOpcodes are the one-byte condition opcodes chia knows.
var knownOpcodes = map[byte]bool{}

func init() {
	for _, op := range []conditions.Opcode{
		conditions.AggSigUnsafeOp, conditions.AggSigMeOp, conditions.CreateCoinOp, conditions.ReserveFeeOp,
		conditions.CreateCoinAnnouncementOp, conditions.AssertCoinAnnouncementOp, conditions.CreatePuzzleAnnouncementOp,
		conditions.AssertPuzzleAnnouncementOp, conditions.AssertMyCoinIDOp, conditions.AssertMyParentIDOp,
		conditions.AssertMyPuzzleHashOp, conditions.AssertMyAmountOp, conditions.AssertSecondsRelativeOp,
		conditions.AssertSecondsAbsoluteOp, conditions.AssertHeightRelativeOp, conditions.AssertHeightAbsoluteOp,
		conditions.RemarkOp, conditions.AssertBeforeSecondsRelativeOp, conditions.AssertBeforeSecondsAbsoluteOp,
		conditions.AssertBeforeHeightRelativeOp, conditions.AssertBeforeHeightAbsoluteOp, conditions.AssertConcurrentSpendOp,
		conditions.AssertConcurrentPuzzleOp, conditions.AssertMyBirthSecondsOp, conditions.AssertMyBirthHeightOp,
		conditions.AssertEphemeralOp, conditions.SoftforkOp, conditions.AggSigParentOp, conditions.AggSigPuzzleOp,
		conditions.AggSigAmountOp, conditions.AggSigPuzzleAmountOp, conditions.AggSigParentAmountOp,
		conditions.AggSigParentPuzzleOp, conditions.SendMessageOp, conditions.ReceiveMessageOp,
	} {
		knownOpcodes[byte(op)] = true
	}
}

// parseOpcode is chia_rs's parse_opcode: a known one-byte opcode, or any
// two-byte one without a leading zero.
func parseOpcode(a *clvm.Allocator, n clvm.NodePtr) (conditions.Opcode, bool) {
	if n.IsPair() {
		return 0, false
	}
	b := a.Atom(n)
	switch {
	case len(b) == 2 && b[0] != 0:
		return conditions.Opcode(binary.BigEndian.Uint16(b)), true
	case len(b) == 1 && knownOpcodes[b[0]]:
		return conditions.Opcode(b[0]), true
	}
	return 0, false
}

// unknownConditionCosts are the costs of two-byte opcodes, indexed by
// their low byte: 100 * (17/16)^i to three significant figures.
var unknownConditionCosts = func() [256]uint64 {
	var s [256]uint64
	num, den := uint64(100), uint64(1)
	const limit = 1 << 59
	for i := range s {
		v := num / den
		p := uint64(1000)
		for p < v {
			p *= 10
		}
		p /= 1000
		s[i] = v / p * p
		num *= 17
		den *= 16
		for num > limit {
			num >>= 5
			den >>= 5
		}
	}
	return s
}()

func (v *validator) parseArgs(c clvm.NodePtr, op conditions.Opcode) (condition, error) {
	a := v.a
	strict := v.flags&StrictArgsCount != 0
	// terminator checks that the argument list c has one item
	terminator := func() error {
		if !strict {
			return nil
		}
		r, err := rest(a, c)
		if err != nil {
			return err
		}
		return checkNil(a, r)
	}
	arg := func() (clvm.NodePtr, error) { return first(a, c) }
	hash := func(code Code) (chia.Bytes32, error) {
		if err := terminator(); err != nil {
			return chia.Bytes32{}, err
		}
		n, err := arg()
		if err != nil {
			return chia.Bytes32{}, err
		}
		return bytes32Arg(a, n, code)
	}
	// timelock reads a time lock: neg and big say what a negative or a
	// too-large value means.
	timelock := func(size int, code Code, kind condKind, neg, big condKind) (condition, error) {
		if err := terminator(); err != nil {
			return condition{}, err
		}
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		x, r, err := sanitizeUint(a, n, size, code)
		if err != nil {
			return condition{}, err
		}
		pick := map[uintResult]condKind{uintOK: kind, uintNegative: neg, uintTooBig: big}[r]
		if pick < 0 {
			return condition{}, fail(code)
		}
		return condition{kind: pick, u: x}, nil
	}
	const errKind condKind = -1

	switch {
	case op.IsAggSig():
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		pk, err := hashArg(a, n, 48, rInvalidPublicKey)
		if err != nil {
			return condition{}, err
		}
		if c, err = rest(a, c); err != nil {
			return condition{}, err
		}
		if n, err = arg(); err != nil {
			return condition{}, err
		}
		msg, err := messageArg(a, n, rInvalidMessage)
		if err != nil {
			return condition{}, err
		}
		if strict {
			if err := terminator(); err != nil {
				return condition{}, err
			}
		}
		return condition{kind: kAggSig, pk: pk, msg: msg}, nil

	case op == conditions.CreateCoinOp:
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		ph, err := bytes32Arg(a, n, rInvalidPuzzleHash)
		if err != nil {
			return condition{}, err
		}
		if c, err = rest(a, c); err != nil {
			return condition{}, err
		}
		if n, err = arg(); err != nil {
			return condition{}, err
		}
		amount, err := coinAmountArg(a, n)
		if err != nil {
			return condition{}, err
		}
		if c, err = rest(a, c); err != nil {
			return condition{}, err
		}
		cc := condition{kind: kCreateCoin, hash: ph, u: amount}
		if memos, err := first(a, c); err == nil {
			if err := terminator(); err != nil {
				return condition{}, err
			}
			if m, err := first(a, memos); err == nil && !m.IsPair() && a.AtomLen(m) <= 32 {
				cc.hint = append([]byte{}, a.Atom(m)...)
			}
		} else if strict {
			if err := checkNil(a, c); err != nil {
				return condition{}, err
			}
		}
		return cc, nil

	case op == conditions.SoftforkOp:
		if v.flags&NoUnknownConds != 0 {
			return condition{}, fail(rInvalidConditionOpcode)
		}
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		x, r, err := sanitizeUint(a, n, 4, InvalidSoftforkCost)
		if err != nil {
			return condition{}, err
		}
		if r != uintOK {
			return condition{}, fail(InvalidSoftforkCost)
		}
		return condition{kind: kSoftfork, u: x * 10000}, nil

	case op >= 256:
		if v.flags&NoUnknownConds != 0 {
			return condition{}, fail(rInvalidConditionOpcode)
		}
		return condition{kind: kSoftfork, u: unknownConditionCosts[op&0xff]}, nil

	case op == conditions.ReserveFeeOp:
		if err := terminator(); err != nil {
			return condition{}, err
		}
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		fee, err := amountArg(a, n, ReserveFeeConditionFailed)
		return condition{kind: kReserveFee, u: fee}, err

	case op == conditions.CreateCoinAnnouncementOp, op == conditions.CreatePuzzleAnnouncementOp:
		code, kind := rInvalidCoinAnnouncement, kCreateCoinAnnouncement
		if op == conditions.CreatePuzzleAnnouncementOp {
			code, kind = rInvalidPuzzleAnnouncement, kCreatePuzzleAnnouncement
		}
		if err := terminator(); err != nil {
			return condition{}, err
		}
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		msg, err := messageArg(a, n, code)
		return condition{kind: kind, msg: msg}, err

	case op == conditions.AssertCoinAnnouncementOp:
		h, err := hash(rAssertCoinAnnouncementFailed)
		return condition{kind: kAssertCoinAnnouncement, hash: h}, err
	case op == conditions.AssertPuzzleAnnouncementOp:
		h, err := hash(rAssertPuzzleAnnouncementFailed)
		return condition{kind: kAssertPuzzleAnnouncement, hash: h}, err
	case op == conditions.AssertConcurrentSpendOp:
		h, err := hash(AssertConcurrentSpendFailed)
		return condition{kind: kConcurrentSpend, hash: h}, err
	case op == conditions.AssertConcurrentPuzzleOp:
		h, err := hash(AssertConcurrentPuzzleFailed)
		return condition{kind: kConcurrentPuzzle, hash: h}, err
	case op == conditions.AssertMyCoinIDOp:
		h, err := hash(AssertMyCoinIdFailed)
		return condition{kind: kMyCoinID, hash: h}, err
	case op == conditions.AssertMyParentIDOp:
		h, err := hash(AssertMyParentIdFailed)
		return condition{kind: kMyParentID, hash: h}, err
	case op == conditions.AssertMyPuzzleHashOp:
		h, err := hash(AssertMyPuzzlehashFailed)
		return condition{kind: kMyPuzzleHash, hash: h}, err

	case op == conditions.AssertMyAmountOp:
		if err := terminator(); err != nil {
			return condition{}, err
		}
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		x, err := amountArg(a, n, AssertMyAmountFailed)
		return condition{kind: kMyAmount, u: x}, err

	case op == conditions.AssertMyBirthSecondsOp:
		return timelock(8, AssertMyBirthSecondsFailed, kMyBirthSeconds, errKind, errKind)
	case op == conditions.AssertMyBirthHeightOp:
		return timelock(4, AssertMyBirthHeightFailed, kMyBirthHeight, errKind, errKind)

	case op == conditions.AssertEphemeralOp:
		if strict {
			if err := checkNil(a, c); err != nil {
				return condition{}, err
			}
		}
		return condition{kind: kEphemeral}, nil

	case op == conditions.AssertSecondsRelativeOp:
		return timelock(8, AssertSecondsRelativeFailed, kSecondsRelative, kSkipRelative, errKind)
	case op == conditions.AssertSecondsAbsoluteOp:
		return timelock(8, AssertSecondsAbsoluteFailed, kSecondsAbsolute, kSkip, errKind)
	case op == conditions.AssertHeightRelativeOp:
		return timelock(4, AssertHeightRelativeFailed, kHeightRelative, kSkipRelative, errKind)
	case op == conditions.AssertHeightAbsoluteOp:
		return timelock(4, AssertHeightAbsoluteFailed, kHeightAbsolute, kSkip, errKind)
	case op == conditions.AssertBeforeSecondsRelativeOp:
		return timelock(8, AssertBeforeSecondsRelativeFailed, kBeforeSecondsRelative, errKind, kSkipRelative)
	case op == conditions.AssertBeforeSecondsAbsoluteOp:
		return timelock(8, AssertBeforeSecondsAbsoluteFailed, kBeforeSecondsAbsolute, errKind, kSkip)
	case op == conditions.AssertBeforeHeightRelativeOp:
		return timelock(4, AssertBeforeHeightRelativeFailed, kBeforeHeightRelative, errKind, kSkipRelative)
	case op == conditions.AssertBeforeHeightAbsoluteOp:
		return timelock(4, AssertBeforeHeightAbsoluteFailed, kBeforeHeightAbsolute, errKind, kSkip)

	case op == conditions.SendMessageOp, op == conditions.ReceiveMessageOp:
		n, err := arg()
		if err != nil {
			return condition{}, err
		}
		mode, ok := a.SmallNumber(n)
		if n.IsPair() || !ok || mode&^0b11_1111 != 0 {
			return condition{}, fail(InvalidMessageMode)
		}
		if c, err = rest(a, c); err != nil {
			return condition{}, err
		}
		if n, err = arg(); err != nil {
			return condition{}, err
		}
		msg, err := messageArg(a, n, rInvalidMessage)
		if err != nil {
			return condition{}, err
		}
		if c, err = rest(a, c); err != nil {
			return condition{}, err
		}
		self, other, kind := byte(mode>>3&7), byte(mode&7), kSendMessage
		if op == conditions.ReceiveMessageOp {
			self, other, kind = byte(mode&7), byte(mode>>3&7), kReceiveMessage
		}
		id, err := parseSpendID(a, &c, other)
		if err != nil {
			return condition{}, err
		}
		if strict {
			if err := checkNil(a, c); err != nil {
				return condition{}, err
			}
		}
		return condition{kind: kind, mode: self, spendID: id, msg: msg}, nil

	case op == conditions.RemarkOp:
		return condition{kind: kSkip}, nil
	}
	return condition{}, fail(rInvalidConditionOpcode)
}

// Message spend ID modes: which of a coin's parent, puzzle hash and
// amount a message commits to.
const (
	modeParent = 0b100
	modePuzzle = 0b010
	modeAmount = 0b001
	modeCoinID = 0b111
)

// parseSpendID reads the other side of a message from the arguments
// *args, advancing it, and returns it as the key chia_rs's make_key
// writes.
func parseSpendID(a *clvm.Allocator, args *clvm.NodePtr, mode byte) ([]byte, error) {
	next := func(code Code, size int) ([]byte, error) {
		n, err := first(a, *args)
		if err != nil {
			return nil, err
		}
		b, err := hashArg(a, n, size, code)
		if err != nil {
			return nil, err
		}
		*args, err = rest(a, *args)
		return b, err
	}
	key := []byte{mode}
	if mode == modeCoinID {
		id, err := next(InvalidCoinId, 32)
		return append(key, id...), err
	}
	if mode&modeParent != 0 {
		p, err := next(rInvalidParentId, 32)
		if err != nil {
			return nil, err
		}
		key = append(key, p...)
	}
	if mode&modePuzzle != 0 {
		p, err := next(rInvalidPuzzleHash, 32)
		if err != nil {
			return nil, err
		}
		key = append(key, p...)
	}
	if mode&modeAmount != 0 {
		n, err := first(a, *args)
		if err != nil {
			return nil, err
		}
		amount, err := coinAmountArg(a, n)
		if err != nil {
			return nil, err
		}
		if *args, err = rest(a, *args); err != nil {
			return nil, err
		}
		key = binary.BigEndian.AppendUint64(key, amount)
	}
	return key, nil
}

// selfSpendID is a spend's own side of a message, as a key.
func selfSpendID(mode byte, coin chia.Coin, id chia.Bytes32) []byte {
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

func messageKey(src, dst, msg []byte) []byte {
	return append(append(append([]byte{}, src...), dst...), msg...)
}
