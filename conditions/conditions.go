// Package conditions builds and reads the conditions a puzzle outputs:
// creating coins, requiring signatures, announcements and messages, fees,
// and time locks.
package conditions

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
)

// Opcode is a condition's opcode, its first element.
type Opcode int

// The condition opcodes (chia/types/condition_opcodes.py).
const (
	RemarkOp                      Opcode = 1
	AggSigParentOp                Opcode = 43
	AggSigPuzzleOp                Opcode = 44
	AggSigAmountOp                Opcode = 45
	AggSigPuzzleAmountOp          Opcode = 46
	AggSigParentAmountOp          Opcode = 47
	AggSigParentPuzzleOp          Opcode = 48
	AggSigUnsafeOp                Opcode = 49
	AggSigMeOp                    Opcode = 50
	CreateCoinOp                  Opcode = 51
	ReserveFeeOp                  Opcode = 52
	CreateCoinAnnouncementOp      Opcode = 60
	AssertCoinAnnouncementOp      Opcode = 61
	CreatePuzzleAnnouncementOp    Opcode = 62
	AssertPuzzleAnnouncementOp    Opcode = 63
	AssertConcurrentSpendOp       Opcode = 64
	AssertConcurrentPuzzleOp      Opcode = 65
	SendMessageOp                 Opcode = 66
	ReceiveMessageOp              Opcode = 67
	AssertMyCoinIDOp              Opcode = 70
	AssertMyParentIDOp            Opcode = 71
	AssertMyPuzzleHashOp          Opcode = 72
	AssertMyAmountOp              Opcode = 73
	AssertMyBirthSecondsOp        Opcode = 74
	AssertMyBirthHeightOp         Opcode = 75
	AssertEphemeralOp             Opcode = 76
	AssertSecondsRelativeOp       Opcode = 80
	AssertSecondsAbsoluteOp       Opcode = 81
	AssertHeightRelativeOp        Opcode = 82
	AssertHeightAbsoluteOp        Opcode = 83
	AssertBeforeSecondsRelativeOp Opcode = 84
	AssertBeforeSecondsAbsoluteOp Opcode = 85
	AssertBeforeHeightRelativeOp  Opcode = 86
	AssertBeforeHeightAbsoluteOp  Opcode = 87
	SoftforkOp                    Opcode = 90

	// Unknown marks a condition whose opcode is not a small integer.
	Unknown Opcode = -1
)

var opcodeNames = map[Opcode]string{
	RemarkOp: "REMARK", AggSigParentOp: "AGG_SIG_PARENT", AggSigPuzzleOp: "AGG_SIG_PUZZLE",
	AggSigAmountOp: "AGG_SIG_AMOUNT", AggSigPuzzleAmountOp: "AGG_SIG_PUZZLE_AMOUNT",
	AggSigParentAmountOp: "AGG_SIG_PARENT_AMOUNT", AggSigParentPuzzleOp: "AGG_SIG_PARENT_PUZZLE",
	AggSigUnsafeOp: "AGG_SIG_UNSAFE", AggSigMeOp: "AGG_SIG_ME", CreateCoinOp: "CREATE_COIN",
	ReserveFeeOp: "RESERVE_FEE", CreateCoinAnnouncementOp: "CREATE_COIN_ANNOUNCEMENT",
	AssertCoinAnnouncementOp: "ASSERT_COIN_ANNOUNCEMENT", CreatePuzzleAnnouncementOp: "CREATE_PUZZLE_ANNOUNCEMENT",
	AssertPuzzleAnnouncementOp: "ASSERT_PUZZLE_ANNOUNCEMENT", AssertConcurrentSpendOp: "ASSERT_CONCURRENT_SPEND",
	AssertConcurrentPuzzleOp: "ASSERT_CONCURRENT_PUZZLE", SendMessageOp: "SEND_MESSAGE",
	ReceiveMessageOp: "RECEIVE_MESSAGE", AssertMyCoinIDOp: "ASSERT_MY_COIN_ID",
	AssertMyParentIDOp: "ASSERT_MY_PARENT_ID", AssertMyPuzzleHashOp: "ASSERT_MY_PUZZLEHASH",
	AssertMyAmountOp: "ASSERT_MY_AMOUNT", AssertMyBirthSecondsOp: "ASSERT_MY_BIRTH_SECONDS",
	AssertMyBirthHeightOp: "ASSERT_MY_BIRTH_HEIGHT", AssertEphemeralOp: "ASSERT_EPHEMERAL",
	AssertSecondsRelativeOp: "ASSERT_SECONDS_RELATIVE", AssertSecondsAbsoluteOp: "ASSERT_SECONDS_ABSOLUTE",
	AssertHeightRelativeOp: "ASSERT_HEIGHT_RELATIVE", AssertHeightAbsoluteOp: "ASSERT_HEIGHT_ABSOLUTE",
	AssertBeforeSecondsRelativeOp: "ASSERT_BEFORE_SECONDS_RELATIVE",
	AssertBeforeSecondsAbsoluteOp: "ASSERT_BEFORE_SECONDS_ABSOLUTE",
	AssertBeforeHeightRelativeOp:  "ASSERT_BEFORE_HEIGHT_RELATIVE",
	AssertBeforeHeightAbsoluteOp:  "ASSERT_BEFORE_HEIGHT_ABSOLUTE", SoftforkOp: "SOFTFORK",
}

func (o Opcode) String() string {
	if n, ok := opcodeNames[o]; ok {
		return n
	}
	return fmt.Sprintf("Opcode(%d)", int(o))
}

// IsAggSig reports whether o is one of the AGG_SIG_* opcodes.
func (o Opcode) IsAggSig() bool { return o >= AggSigParentOp && o <= AggSigMeOp }

// Condition is one condition: an opcode and its arguments.
type Condition struct {
	Opcode Opcode
	Args   []chia.Program
}

// New is a condition with any opcode and arguments.
func New(op Opcode, args ...chia.Program) Condition { return Condition{Opcode: op, Args: args} }

// Program is the condition as CLVM: (opcode args...).
func (c Condition) Program() chia.Program {
	return chia.List(append([]chia.Program{chia.Int(int64(c.Opcode))}, c.Args...)...)
}

func (c Condition) String() string {
	parts := []string{c.Opcode.String()}
	for _, a := range c.Args {
		parts = append(parts, a.String())
	}
	return "(" + strings.Join(parts, " ") + ")"
}

// Program is the list of conditions as CLVM, the output a puzzle gives.
func Program(conds ...Condition) chia.Program {
	items := make([]chia.Program, len(conds))
	for i, c := range conds {
		items[i] = c.Program()
	}
	return chia.List(items...)
}

// Parse reads a list of conditions, as a puzzle outputs them.
func Parse(p chia.Program) ([]Condition, error) {
	items, ok := p.ListItems()
	if !ok {
		return nil, fmt.Errorf("conditions: not a list: %s", p)
	}
	conds := make([]Condition, len(items))
	for i, it := range items {
		parts, ok := it.ListItems()
		if !ok || len(parts) == 0 {
			// consensus ignores the improper tail of a condition, but every
			// puzzle in use outputs proper lists
			return nil, fmt.Errorf("conditions: condition %d is not a list: %s", i, it)
		}
		op := Unknown
		if b, ok := parts[0].AtomBytes(); ok && len(b) <= 4 {
			if n, ok := parts[0].AsUint64(); ok {
				op = Opcode(n)
			}
		}
		conds[i] = Condition{Opcode: op, Args: parts[1:]}
	}
	return conds, nil
}

// CreateCoin creates a coin with puzzle hash ph holding amount mojos. Memos
// are hints for wallets; by convention the first is the receiver's puzzle
// hash, which lets them find the coin by hint.
func CreateCoin(ph chia.Bytes32, amount uint64, memos ...[]byte) Condition {
	args := []chia.Program{chia.Atom(ph[:]), chia.Uint(amount)}
	if len(memos) > 0 {
		m := make([]chia.Program, len(memos))
		for i, b := range memos {
			m[i] = chia.Atom(b)
		}
		args = append(args, chia.List(m...))
	}
	return New(CreateCoinOp, args...)
}

// CreateCoinArgs are a CREATE_COIN condition's arguments.
type CreateCoinArgs struct {
	PuzzleHash chia.Bytes32
	Amount     uint64
	Memos      [][]byte
}

// AsCreateCoin reads a CREATE_COIN condition.
func (c Condition) AsCreateCoin() (CreateCoinArgs, bool) {
	var r CreateCoinArgs
	if c.Opcode != CreateCoinOp || len(c.Args) < 2 {
		return r, false
	}
	ph, ok1 := c.Args[0].AsBytes32()
	amount, ok2 := c.Args[1].AsUint64()
	if !ok1 || !ok2 {
		return r, false
	}
	r.PuzzleHash, r.Amount = ph, amount
	if len(c.Args) > 2 {
		if memos, ok := c.Args[2].ListItems(); ok {
			for _, m := range memos {
				if b, ok := m.AtomBytes(); ok {
					r.Memos = append(r.Memos, b)
				}
			}
		}
	}
	return r, true
}

// ReserveFee requires the spend bundle to leave at least amount mojos as a
// fee.
func ReserveFee(amount uint64) Condition { return New(ReserveFeeOp, chia.Uint(amount)) }

// AggSig requires pk's signature of msg with an AGG_SIG_* opcode, which
// says what the message is extended with (see the sign package).
func AggSig(op Opcode, pk bls.PublicKey, msg []byte) Condition {
	b := pk.Bytes()
	return New(op, chia.Atom(b[:]), chia.Atom(msg))
}

// AggSigMe requires pk's signature of msg, the coin ID and the network's
// genesis challenge: the usual signature condition.
func AggSigMe(pk bls.PublicKey, msg []byte) Condition { return AggSig(AggSigMeOp, pk, msg) }

// AggSigUnsafe requires pk's signature of msg alone.
func AggSigUnsafe(pk bls.PublicKey, msg []byte) Condition { return AggSig(AggSigUnsafeOp, pk, msg) }

// AsAggSig reads an AGG_SIG_* condition.
func (c Condition) AsAggSig() (pk bls.PublicKey, msg []byte, ok bool) {
	if !c.Opcode.IsAggSig() || len(c.Args) < 2 {
		return pk, nil, false
	}
	b, ok1 := c.Args[0].AtomBytes()
	m, ok2 := c.Args[1].AtomBytes()
	if !ok1 || !ok2 {
		return pk, nil, false
	}
	pk, err := bls.PublicKeyFromBytes(b)
	if err != nil {
		return pk, nil, false
	}
	return pk, m, true
}

// AsReserveFee reads a RESERVE_FEE condition.
func (c Condition) AsReserveFee() (uint64, bool) {
	if c.Opcode != ReserveFeeOp || len(c.Args) < 1 {
		return 0, false
	}
	return c.Args[0].AsUint64()
}

func hash2(a, b []byte) chia.Bytes32 {
	h := sha256.New()
	h.Write(a)
	h.Write(b)
	var r chia.Bytes32
	h.Sum(r[:0])
	return r
}

// CoinAnnouncementID is the ID of the announcement msg by the coin coinID,
// which ASSERT_COIN_ANNOUNCEMENT takes.
func CoinAnnouncementID(coinID chia.Bytes32, msg []byte) chia.Bytes32 { return hash2(coinID[:], msg) }

// PuzzleAnnouncementID is the ID of the announcement msg by a coin with
// puzzle hash ph, which ASSERT_PUZZLE_ANNOUNCEMENT takes.
func PuzzleAnnouncementID(ph chia.Bytes32, msg []byte) chia.Bytes32 { return hash2(ph[:], msg) }

// CreateCoinAnnouncement announces msg, tied to this coin's ID.
func CreateCoinAnnouncement(msg []byte) Condition {
	return New(CreateCoinAnnouncementOp, chia.Atom(msg))
}

// AssertCoinAnnouncement requires a coin announcement with this ID (see
// CoinAnnouncementID) in the same block.
func AssertCoinAnnouncement(id chia.Bytes32) Condition {
	return New(AssertCoinAnnouncementOp, chia.Atom(id[:]))
}

// CreatePuzzleAnnouncement announces msg, tied to this coin's puzzle hash.
func CreatePuzzleAnnouncement(msg []byte) Condition {
	return New(CreatePuzzleAnnouncementOp, chia.Atom(msg))
}

// AssertPuzzleAnnouncement requires a puzzle announcement with this ID (see
// PuzzleAnnouncementID) in the same block.
func AssertPuzzleAnnouncement(id chia.Bytes32) Condition {
	return New(AssertPuzzleAnnouncementOp, chia.Atom(id[:]))
}

// AssertConcurrentSpend requires the coin coinID to be spent in the same
// block.
func AssertConcurrentSpend(coinID chia.Bytes32) Condition {
	return New(AssertConcurrentSpendOp, chia.Atom(coinID[:]))
}

// AssertConcurrentPuzzle requires a coin with puzzle hash ph to be spent in
// the same block.
func AssertConcurrentPuzzle(ph chia.Bytes32) Condition {
	return New(AssertConcurrentPuzzleOp, chia.Atom(ph[:]))
}

// SendMessage sends msg to the coins mode and receiver identify (see
// CHIP-25); ReceiveMessage receives it.
func SendMessage(mode byte, msg []byte, receiver ...chia.Program) Condition {
	return New(SendMessageOp, append([]chia.Program{chia.Int(int64(mode)), chia.Atom(msg)}, receiver...)...)
}

// ReceiveMessage receives msg from the coins mode and sender identify.
func ReceiveMessage(mode byte, msg []byte, sender ...chia.Program) Condition {
	return New(ReceiveMessageOp, append([]chia.Program{chia.Int(int64(mode)), chia.Atom(msg)}, sender...)...)
}

func bytes32Cond(op Opcode, b chia.Bytes32) Condition { return New(op, chia.Atom(b[:])) }

// AssertMyCoinID requires the spent coin's ID to be id.
func AssertMyCoinID(id chia.Bytes32) Condition { return bytes32Cond(AssertMyCoinIDOp, id) }

// AssertMyParentID requires the spent coin's parent to be id.
func AssertMyParentID(id chia.Bytes32) Condition { return bytes32Cond(AssertMyParentIDOp, id) }

// AssertMyPuzzleHash requires the spent coin's puzzle hash to be ph.
func AssertMyPuzzleHash(ph chia.Bytes32) Condition { return bytes32Cond(AssertMyPuzzleHashOp, ph) }

// AssertMyAmount requires the spent coin to hold amount mojos.
func AssertMyAmount(amount uint64) Condition { return New(AssertMyAmountOp, chia.Uint(amount)) }

// AssertMyBirthSeconds requires the spent coin to have been created at
// this timestamp.
func AssertMyBirthSeconds(t uint64) Condition { return New(AssertMyBirthSecondsOp, chia.Uint(t)) }

// AssertMyBirthHeight requires the spent coin to have been created at
// this height.
func AssertMyBirthHeight(h uint32) Condition {
	return New(AssertMyBirthHeightOp, chia.Uint(uint64(h)))
}

// AssertEphemeral requires the spent coin to have been created in the same
// block.
func AssertEphemeral() Condition { return New(AssertEphemeralOp) }

// AssertSecondsRelative requires at least n seconds since the coin was
// created.
func AssertSecondsRelative(n uint64) Condition { return New(AssertSecondsRelativeOp, chia.Uint(n)) }

// AssertSecondsAbsolute requires the block's timestamp to be at least t.
func AssertSecondsAbsolute(t uint64) Condition { return New(AssertSecondsAbsoluteOp, chia.Uint(t)) }

// AssertHeightRelative requires at least n blocks since the coin was
// created.
func AssertHeightRelative(n uint32) Condition {
	return New(AssertHeightRelativeOp, chia.Uint(uint64(n)))
}

// AssertHeightAbsolute requires the block height to be at least h.
func AssertHeightAbsolute(h uint32) Condition {
	return New(AssertHeightAbsoluteOp, chia.Uint(uint64(h)))
}

// AssertBeforeSecondsAbsolute requires the block's timestamp to be before
// t, which bounds how long a transaction stays valid.
func AssertBeforeSecondsAbsolute(t uint64) Condition {
	return New(AssertBeforeSecondsAbsoluteOp, chia.Uint(t))
}

// AssertBeforeHeightAbsolute requires the block height to be below h.
func AssertBeforeHeightAbsolute(h uint32) Condition {
	return New(AssertBeforeHeightAbsoluteOp, chia.Uint(uint64(h)))
}

// Remark is a condition that does nothing, for data a puzzle wants to
// leave on chain.
func Remark(args ...chia.Program) Condition { return New(RemarkOp, args...) }
