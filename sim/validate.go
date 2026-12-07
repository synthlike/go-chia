package sim

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-clvm"
)

// Code is a validation error code, numbered as chia-blockchain's Err enum.
type Code int

func (c Code) String() string {
	if n, ok := codeNames[c]; ok {
		return n
	}
	return fmt.Sprintf("Code(%d)", int(c))
}

// Error is a spend bundle that the simulator rejects, with chia's reason.
type Error struct {
	// Code is the reason as the node reports it.
	Code Code
	// Detail is chia_rs's finer reason, for a code that covers several,
	// such as InvalidPublicKey for INVALID_CONDITION.
	Detail string
	// Err is the CLVM error, for a puzzle that failed to run.
	Err error
}

func (e *Error) Error() string {
	s := "sim: " + e.Code.String()
	if e.Detail != "" {
		s += " (" + e.Detail + ")"
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Is makes errors.Is(err, &sim.Error{Code: c}) match by code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func fail(c Code) error {
	if coarse, ok := fineCodes[c]; ok {
		return &Error{Code: coarse, Detail: fineNames[c]}
	}
	return &Error{Code: c}
}

// chia_rs's finer reasons, which the node reports under a coarser code.
const (
	rInvalidConditionOpcode         Code = 1000
	rInvalidParentId                Code = 1001
	rInvalidPuzzleHash              Code = 1002
	rInvalidPublicKey               Code = 1003
	rInvalidMessage                 Code = 1004
	rInvalidCoinAmount              Code = 1005
	rInvalidCoinAnnouncement        Code = 1006
	rInvalidPuzzleAnnouncement      Code = 1007
	rAssertCoinAnnouncementFailed   Code = 1008
	rAssertPuzzleAnnouncementFailed Code = 1009
)

var fineCodes = map[Code]Code{
	rInvalidConditionOpcode:         InvalidCondition,
	rInvalidParentId:                InvalidCondition,
	rInvalidPuzzleHash:              InvalidCondition,
	rInvalidPublicKey:               InvalidCondition,
	rInvalidMessage:                 InvalidCondition,
	rInvalidCoinAmount:              InvalidCondition,
	rInvalidCoinAnnouncement:        InvalidCondition,
	rInvalidPuzzleAnnouncement:      InvalidCondition,
	rAssertCoinAnnouncementFailed:   AssertAnnounceConsumedFailed,
	rAssertPuzzleAnnouncementFailed: AssertAnnounceConsumedFailed,
}

var fineNames = map[Code]string{
	rInvalidConditionOpcode:         "InvalidConditionOpcode",
	rInvalidParentId:                "InvalidParentId",
	rInvalidPuzzleHash:              "InvalidPuzzleHash",
	rInvalidPublicKey:               "InvalidPublicKey",
	rInvalidMessage:                 "InvalidMessage",
	rInvalidCoinAmount:              "InvalidCoinAmount",
	rInvalidCoinAnnouncement:        "InvalidCoinAnnouncement",
	rInvalidPuzzleAnnouncement:      "InvalidPuzzleAnnouncement",
	rAssertCoinAnnouncementFailed:   "AssertCoinAnnouncementFailed",
	rAssertPuzzleAnnouncementFailed: "AssertPuzzleAnnouncementFailed",
}

// ErrorCode is err's code, or 0 if err is not a validation error.
func ErrorCode(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

// Flags select consensus rules. The low 16 bits are go-clvm's clvm.Flags;
// the others are chia_rs's consensus flags, with the same values.
type Flags uint32

const (
	// DontValidateSignature skips the aggregate signature check.
	DontValidateSignature Flags = 0x1_0000
	// NoUnknownConds rejects unknown condition opcodes (mempool mode).
	NoUnknownConds Flags = 0x2_0000
	// StrictArgsCount requires conditions to have exactly their arguments
	// (mempool mode).
	StrictArgsCount Flags = 0x8_0000
	// CostConditions charges a flat cost for every condition and spend
	// (hard fork 2).
	CostConditions Flags = 0x80_0000
	// SimpleGenerator is a block generator rule; it does not affect
	// spend bundles.
	SimpleGenerator Flags = 0x100_0000
	// LimitSpends caps the number of spends at MaxSpendsPerBlock.
	LimitSpends Flags = 0x200_0000
	// InternedSpendList prices a bundle's bytes by its interned spend
	// list, in which equal atoms and pairs count once (hard fork 2).
	InternedSpendList Flags = 0x800_0000
)

// MempoolMode is the stricter checking the mempool adds to consensus.
const MempoolMode = Flags(clvm.MempoolMode) | NoUnknownConds | StrictArgsCount | LimitSpends

// Forks are the heights at which consensus rules changed.
type Forks struct {
	HardFork2, SoftFork8, SoftFork9 uint32
}

// MainnetForks are mainnet's fork heights. Hard fork 2 is not scheduled.
var MainnetForks = Forks{HardFork2: 0xFFFF_FFFA, SoftFork8: 8_655_000, SoftFork9: 8_655_000}

// Testnet11Forks are testnet11's fork heights, from chia-blockchain's
// initial-config.yaml.
var Testnet11Forks = Forks{HardFork2: 5_086_000, SoftFork8: 3_755_000, SoftFork9: 3_924_000}

// NetworkForks are the fork heights of a network: MainnetForks for a
// network it doesn't know.
func NetworkForks(n network.Network) Forks {
	if n.GenesisChallenge == network.Testnet11.GenesisChallenge {
		return Testnet11Forks
	}
	return MainnetForks
}

// Flags are the consensus flags for a block after prevTxHeight, as chia_rs's
// get_flags_for_height_and_constants.
func (f Forks) Flags(prevTxHeight uint32) Flags {
	var r Flags
	if prevTxHeight >= f.HardFork2 {
		r |= Flags(clvm.EnableKeccakOpsOutsideGuard|clvm.EnableSecpOps|clvm.NewCostModel|clvm.RelaxedBLS|
			clvm.EnableSha256Tree|clvm.SoftforkAccounting) | CostConditions | InternedSpendList
	} else if prevTxHeight >= f.SoftFork8 {
		r |= Flags(clvm.DisableOp)
	}
	if prevTxHeight >= f.SoftFork9 {
		r |= SimpleGenerator | Flags(clvm.CanonicalInts) | LimitSpends
		if prevTxHeight < f.HardFork2 {
			r |= Flags(clvm.Limits)
		}
	}
	return r
}

// Costs and limits, from chia's consensus constants.
const (
	MaxBlockCost      = 11_000_000_000
	CostPerByte       = 12_000
	MaxSpendsPerBlock = 6000

	CreateCoinCost       = 1_800_000
	AggSigCost           = 1_200_000
	SpendCost            = CreateCoinCost / 4
	NewCreateCoinCost    = CreateCoinCost - SpendCost
	MessageConditionCost = 700
	GenericConditionCost = 200
)

// NewCoin is a coin a spend creates.
type NewCoin struct {
	PuzzleHash chia.Bytes32
	Amount     uint64
	// Hint is the first memo, if it is an atom of at most 32 bytes.
	Hint []byte
}

// SigPair is a public key and the final message it must sign.
type SigPair struct {
	PublicKey bls.PublicKey
	Message   []byte
}

// SpendConditions are what one coin spend asserts and creates.
type SpendConditions struct {
	Coin   chia.Coin
	CoinID chia.Bytes32
	// relative time locks and birth assertions; nil means none
	HeightRelative, BeforeHeightRelative, BirthHeight    *uint32
	SecondsRelative, BeforeSecondsRelative, BirthSeconds *uint64
	CreateCoin                                           []NewCoin
	ExecutionCost, ConditionCost                         uint64

	created     map[newCoinKey]bool
	hasRelative bool
}

type newCoinKey struct {
	ph     chia.Bytes32
	amount uint64
}

// BundleConditions are a spend bundle's validated conditions.
type BundleConditions struct {
	Spends     []SpendConditions
	ReserveFee uint64
	// absolute time locks; 0 and nil mean none
	HeightAbsolute        uint32
	SecondsAbsolute       uint64
	BeforeHeightAbsolute  *uint32
	BeforeSecondsAbsolute *uint64
	// Cost is the bundle's total cost: bytes, execution and conditions.
	Cost, ExecutionCost, ConditionCost uint64
	RemovalAmount, AdditionAmount      *big.Int
	// Signatures are the pairs the aggregated signature must cover.
	Signatures []SigPair
}

// Fee is what the removals hold beyond the additions.
func (b *BundleConditions) Fee() *big.Int { return new(big.Int).Sub(b.RemovalAmount, b.AdditionAmount) }

// Additions are the coins the bundle creates.
func (b *BundleConditions) Additions() []chia.Coin {
	var r []chia.Coin
	for _, s := range b.Spends {
		for _, c := range s.CreateCoin {
			r = append(r, chia.Coin{ParentCoinInfo: s.CoinID, PuzzleHash: c.PuzzleHash, Amount: c.Amount})
		}
	}
	return r
}

type message struct {
	key     []byte
	counter int
}

type announcement struct {
	prefix chia.Bytes32 // coin ID or puzzle hash
	msg    []byte
}

type parseState struct {
	announceCoin, announcePuzzle []announcement
	assertCoin, assertPuzzle     []chia.Bytes32
	messages                     []message
	assertConcurrentSpend        []chia.Bytes32
	assertConcurrentPuzzle       []chia.Bytes32
	spentCoins                   map[chia.Bytes32]int
	spentPuzzles                 map[chia.Bytes32]bool
	assertEphemeral              []int
	assertNotEphemeral           []int
	pairs                        []SigPair
}

// Validate runs a spend bundle's puzzles and checks their conditions and
// the aggregated signature, as chia_rs's validate_clvm_and_signature does.
// It does not look at the coin set: whether the coins exist, are unspent,
// and satisfy the time locks is Sim's job. maxCost limits the whole
// bundle; the mempool allows MaxBlockCost / 2.
func Validate(sb chia.SpendBundle, maxCost uint64, flags Flags, net network.Network) (*BundleConditions, error) {
	v := validator{flags: flags, net: net, costLeft: maxCost}
	v.ret = &BundleConditions{RemovalAmount: new(big.Int), AdditionAmount: new(big.Int)}
	v.state = parseState{spentCoins: map[chia.Bytes32]int{}, spentPuzzles: map[chia.Bytes32]bool{}}

	base := baseCost(sb.CoinSpends)
	if flags&InternedSpendList != 0 {
		var err error
		if base, err = internedCost(sb.CoinSpends); err != nil {
			return nil, &Error{Code: GeneratorRuntimeError, Err: err}
		}
	}
	if err := v.charge(base); err != nil {
		return nil, err
	}
	if flags&LimitSpends != 0 && len(sb.CoinSpends) > MaxSpendsPerBlock {
		return nil, fail(TooManySpends)
	}
	v.a = clvm.NewAllocator()
	dialect := clvm.NewChiaDialect(clvm.Flags(flags & 0xFFFF))
	for _, cs := range sb.CoinSpends {
		puz, err := clvm.NodeFromBytes(v.a, cs.PuzzleReveal)
		if err != nil {
			return nil, &Error{Code: GeneratorRuntimeError, Err: err}
		}
		sol, err := clvm.NodeFromBytes(v.a, cs.Solution)
		if err != nil {
			return nil, &Error{Code: GeneratorRuntimeError, Err: err}
		}
		if v.costLeft == 0 {
			return nil, fail(BlockCostExceedsMax)
		}
		r, err := clvm.RunProgram(v.a, dialect, puz, sol, clvm.Cost(v.costLeft))
		if err != nil {
			if errors.Is(err, clvm.ErrCostExceeded) {
				return nil, &Error{Code: BlockCostExceedsMax, Err: err}
			}
			return nil, &Error{Code: GeneratorRuntimeError, Err: err}
		}
		cost := uint64(r.Cost)
		v.ret.ExecutionCost += cost
		if err := v.charge(cost); err != nil {
			return nil, err
		}
		if cs.PuzzleReveal.TreeHash() != cs.Coin.PuzzleHash {
			return nil, fail(WrongPuzzleHash)
		}
		if err := v.spend(cs.Coin, r.Node, cost); err != nil {
			return nil, err
		}
	}
	if err := v.validateConditions(); err != nil {
		return nil, err
	}
	v.ret.Cost = maxCost - v.costLeft
	v.ret.Signatures = v.state.pairs
	if flags&DontValidateSignature == 0 {
		pks := make([]bls.PublicKey, len(v.state.pairs))
		msgs := make([][]byte, len(v.state.pairs))
		for i, p := range v.state.pairs {
			pks[i], msgs[i] = p.PublicKey, p.Message
		}
		if !bls.AggregateVerify(pks, msgs, sb.AggregatedSignature) {
			return nil, fail(BadAggregateSignature)
		}
	}
	return v.ret, nil
}

// baseCost is the cost of a bundle's bytes: the length of the block
// generator that would hold its spends, without the quote.
func baseCost(spends []chia.CoinSpend) uint64 {
	size := 5 // (q . (()))
	for _, s := range spends {
		amount := 1 // amounts below 0x80 serialize as one byte
		if s.Coin.Amount >= 0x80 {
			amount = 1 + len(chia.AmountBytes(s.Coin.Amount))
		}
		size += 39 + len(s.PuzzleReveal) + amount + len(s.Solution)
	}
	return uint64(size-2) * CostPerByte
}

type validator struct {
	a        *clvm.Allocator
	flags    Flags
	net      network.Network
	costLeft uint64
	ret      *BundleConditions
	state    parseState
}

func (v *validator) charge(cost uint64) error {
	if cost > v.costLeft {
		return fail(BlockCostExceedsMax)
	}
	v.costLeft -= cost
	return nil
}

func (v *validator) chargeCondition(s *SpendConditions, cost uint64) error {
	if err := v.charge(cost); err != nil {
		return err
	}
	v.ret.ConditionCost += cost
	s.ConditionCost += cost
	return nil
}

// spend processes one spend's conditions, as process_single_spend and
// parse_conditions do.
func (v *validator) spend(coin chia.Coin, conds clvm.NodePtr, execCost uint64) error {
	id := coin.ID()
	if _, dup := v.state.spentCoins[id]; dup {
		return fail(DoubleSpend)
	}
	idx := len(v.ret.Spends)
	v.state.spentCoins[id] = idx
	v.state.spentPuzzles[coin.PuzzleHash] = true
	v.ret.RemovalAmount.Add(v.ret.RemovalAmount, new(big.Int).SetUint64(coin.Amount))
	s := SpendConditions{Coin: coin, CoinID: id, ExecutionCost: execCost, created: map[newCoinKey]bool{}}
	if v.flags&CostConditions != 0 {
		if err := v.chargeCondition(&s, SpendCost); err != nil {
			return err
		}
	}
	a := v.a
	countdown := 1024
	countAnnouncement := func() error {
		if v.flags&CostConditions != 0 {
			return nil
		}
		if countdown == 0 {
			return fail(TooManyAnnouncements)
		}
		countdown--
		return nil
	}
	notEphemeral := func() {
		if !s.hasRelative {
			v.state.assertNotEphemeral = append(v.state.assertNotEphemeral, idx)
			s.hasRelative = true
		}
	}
	iter := conds
	for {
		c, next, ok, err := nextItem(a, iter)
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		iter = next
		opNode, err := first(a, c)
		if err != nil {
			return err
		}
		op, known := parseOpcode(a, opNode)
		if !known {
			if v.flags&NoUnknownConds != 0 {
				return fail(rInvalidConditionOpcode)
			}
			if v.flags&CostConditions != 0 {
				if err := v.chargeCondition(&s, GenericConditionCost); err != nil {
					return err
				}
			}
			continue
		}
		switch {
		case op == conditions.CreateCoinOp:
			cost := uint64(CreateCoinCost)
			if v.flags&CostConditions != 0 {
				cost = NewCreateCoinCost
			}
			if err := v.chargeCondition(&s, cost); err != nil {
				return err
			}
		case op.IsAggSig():
			if err := v.chargeCondition(&s, AggSigCost); err != nil {
				return err
			}
		case op >= conditions.CreateCoinAnnouncementOp && op <= conditions.ReceiveMessageOp:
			if v.flags&CostConditions != 0 {
				if err := v.chargeCondition(&s, MessageConditionCost); err != nil {
					return err
				}
			}
		default:
			if v.flags&CostConditions != 0 {
				if err := v.chargeCondition(&s, GenericConditionCost); err != nil {
					return err
				}
			}
		}
		args, err := rest(a, c)
		if err != nil {
			return err
		}
		cond, err := v.parseArgs(args, op)
		if err != nil {
			return err
		}
		switch cond.kind {
		case kReserveFee:
			sum := v.ret.ReserveFee + cond.u
			if sum < v.ret.ReserveFee {
				return fail(ReserveFeeConditionFailed)
			}
			v.ret.ReserveFee = sum
		case kCreateCoin:
			k := newCoinKey{cond.hash, cond.u}
			if s.created[k] {
				return fail(DuplicateOutput)
			}
			s.created[k] = true
			s.CreateCoin = append(s.CreateCoin, NewCoin{PuzzleHash: cond.hash, Amount: cond.u, Hint: cond.hint})
			v.ret.AdditionAmount.Add(v.ret.AdditionAmount, new(big.Int).SetUint64(cond.u))
		case kSecondsRelative:
			s.SecondsRelative = maxPtr(s.SecondsRelative, cond.u)
			if s.BeforeSecondsRelative != nil && *s.BeforeSecondsRelative <= cond.u {
				return fail(ImpossibleSecondsRelativeConstraints)
			}
			notEphemeral()
		case kSecondsAbsolute:
			v.ret.SecondsAbsolute = max(v.ret.SecondsAbsolute, cond.u)
		case kHeightRelative:
			h := uint32(cond.u)
			s.HeightRelative = maxPtr(s.HeightRelative, h)
			if s.BeforeHeightRelative != nil && *s.BeforeHeightRelative <= h {
				return fail(ImpossibleHeightRelativeConstraints)
			}
			notEphemeral()
		case kHeightAbsolute:
			v.ret.HeightAbsolute = max(v.ret.HeightAbsolute, uint32(cond.u))
		case kBeforeSecondsRelative:
			s.BeforeSecondsRelative = minPtr(s.BeforeSecondsRelative, cond.u)
			if s.SecondsRelative != nil && cond.u <= *s.SecondsRelative {
				return fail(ImpossibleSecondsRelativeConstraints)
			}
			notEphemeral()
		case kBeforeSecondsAbsolute:
			v.ret.BeforeSecondsAbsolute = minPtr(v.ret.BeforeSecondsAbsolute, cond.u)
		case kBeforeHeightRelative:
			h := uint32(cond.u)
			s.BeforeHeightRelative = minPtr(s.BeforeHeightRelative, h)
			if s.HeightRelative != nil && h <= *s.HeightRelative {
				return fail(ImpossibleHeightRelativeConstraints)
			}
			notEphemeral()
		case kBeforeHeightAbsolute:
			v.ret.BeforeHeightAbsolute = minPtr(v.ret.BeforeHeightAbsolute, uint32(cond.u))
		case kMyCoinID:
			if cond.hash != id {
				return fail(AssertMyCoinIdFailed)
			}
		case kMyAmount:
			if cond.u != coin.Amount {
				return fail(AssertMyAmountFailed)
			}
		case kMyBirthSeconds:
			if s.BirthSeconds != nil && *s.BirthSeconds != cond.u {
				return fail(AssertMyBirthSecondsFailed)
			}
			s.BirthSeconds = &cond.u
			notEphemeral()
		case kMyBirthHeight:
			h := uint32(cond.u)
			if s.BirthHeight != nil && *s.BirthHeight != h {
				return fail(AssertMyBirthHeightFailed)
			}
			s.BirthHeight = &h
			notEphemeral()
		case kEphemeral:
			v.state.assertEphemeral = append(v.state.assertEphemeral, idx)
		case kMyParentID:
			if cond.hash != coin.ParentCoinInfo {
				return fail(AssertMyParentIdFailed)
			}
		case kMyPuzzleHash:
			if cond.hash != coin.PuzzleHash {
				return fail(AssertMyPuzzlehashFailed)
			}
		case kCreateCoinAnnouncement:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.announceCoin = append(v.state.announceCoin, announcement{id, cond.msg})
		case kCreatePuzzleAnnouncement:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.announcePuzzle = append(v.state.announcePuzzle, announcement{coin.PuzzleHash, cond.msg})
		case kAssertCoinAnnouncement:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.assertCoin = append(v.state.assertCoin, cond.hash)
		case kAssertPuzzleAnnouncement:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.assertPuzzle = append(v.state.assertPuzzle, cond.hash)
		case kConcurrentSpend:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.assertConcurrentSpend = append(v.state.assertConcurrentSpend, cond.hash)
		case kConcurrentPuzzle:
			if err := countAnnouncement(); err != nil {
				return err
			}
			v.state.assertConcurrentPuzzle = append(v.state.assertConcurrentPuzzle, cond.hash)
		case kAggSig:
			if op == conditions.AggSigUnsafeOp {
				if err := v.checkUnsafeMessage(cond.msg); err != nil {
					return err
				}
			}
			pk, err := toKey(cond.pk)
			if err != nil {
				return err
			}
			var suffix []byte
			switch op {
			case conditions.AggSigMeOp:
				suffix = id[:]
			case conditions.AggSigParentOp:
				suffix = coin.ParentCoinInfo[:]
			case conditions.AggSigPuzzleOp:
				suffix = coin.PuzzleHash[:]
			case conditions.AggSigAmountOp:
				suffix = chia.AmountBytes(coin.Amount)
			case conditions.AggSigPuzzleAmountOp:
				suffix = append(coin.PuzzleHash[:], chia.AmountBytes(coin.Amount)...)
			case conditions.AggSigParentAmountOp:
				suffix = append(coin.ParentCoinInfo[:], chia.AmountBytes(coin.Amount)...)
			case conditions.AggSigParentPuzzleOp:
				suffix = append(coin.ParentCoinInfo[:], coin.PuzzleHash[:]...)
			}
			if v.flags&DontValidateSignature == 0 {
				msg := append(append(append([]byte{}, cond.msg...), suffix...), v.net.AggSigAdditionalData(op)...)
				if op == conditions.AggSigUnsafeOp {
					msg = append([]byte{}, cond.msg...)
				}
				v.state.pairs = append(v.state.pairs, SigPair{pk, msg})
			}
		case kSoftfork:
			if err := v.chargeCondition(&s, cond.u); err != nil {
				return err
			}
		case kSendMessage:
			if err := countAnnouncement(); err != nil {
				return err
			}
			src := selfSpendID(cond.mode, coin, id)
			v.state.messages = append(v.state.messages, message{messageKey(src, cond.spendID, cond.msg), 1})
		case kReceiveMessage:
			if err := countAnnouncement(); err != nil {
				return err
			}
			dst := selfSpendID(cond.mode, coin, id)
			v.state.messages = append(v.state.messages, message{messageKey(cond.spendID, dst, cond.msg), -1})
		case kSkipRelative:
			notEphemeral()
		case kSkip:
		}
	}
	v.ret.Spends = append(v.ret.Spends, s)
	return nil
}

func (v *validator) checkUnsafeMessage(msg []byte) error {
	if len(msg) < 32 {
		return nil
	}
	for _, op := range []conditions.Opcode{conditions.AggSigMeOp, conditions.AggSigParentOp, conditions.AggSigPuzzleOp,
		conditions.AggSigAmountOp, conditions.AggSigPuzzleAmountOp, conditions.AggSigParentAmountOp, conditions.AggSigParentPuzzleOp} {
		if bytes.HasSuffix(msg, v.net.AggSigAdditionalData(op)) {
			return fail(rInvalidMessage)
		}
	}
	return nil
}

func toKey(b []byte) (bls.PublicKey, error) {
	// the point at infinity: 0xc0 followed by zeros
	if b[0] == 0xc0 && bytes.Count(b[1:], []byte{0}) == len(b)-1 {
		return bls.PublicKey{}, fail(rInvalidPublicKey)
	}
	pk, err := bls.PublicKeyFromBytes(b)
	if err != nil {
		return bls.PublicKey{}, fail(rInvalidPublicKey)
	}
	return pk, nil
}

// validateConditions checks what spends assert about each other, as
// chia_rs's validate_conditions, in its order.
func (v *validator) validateConditions() error {
	r, st := v.ret, &v.state
	if r.RemovalAmount.Cmp(r.AdditionAmount) < 0 {
		return fail(MintingCoin)
	}
	if r.Fee().Cmp(new(big.Int).SetUint64(r.ReserveFee)) < 0 {
		return fail(ReserveFeeConditionFailed)
	}
	if r.BeforeHeightAbsolute != nil && *r.BeforeHeightAbsolute <= r.HeightAbsolute {
		return fail(ImpossibleHeightAbsoluteConstraints)
	}
	if r.BeforeSecondsAbsolute != nil && *r.BeforeSecondsAbsolute <= r.SecondsAbsolute {
		return fail(ImpossibleSecondsAbsoluteConstraints)
	}
	for _, id := range st.assertConcurrentSpend {
		if _, ok := st.spentCoins[id]; !ok {
			return fail(AssertConcurrentSpendFailed)
		}
	}
	for _, ph := range st.assertConcurrentPuzzle {
		if !st.spentPuzzles[ph] {
			return fail(AssertConcurrentPuzzleFailed)
		}
	}
	if len(st.assertCoin) > 0 {
		ids := announcementIDs(st.announceCoin)
		for _, a := range st.assertCoin {
			if !ids[a] {
				return fail(rAssertCoinAnnouncementFailed)
			}
		}
	}
	for _, i := range st.assertEphemeral {
		if !v.isEphemeral(i) {
			return fail(AssertEphemeralFailed)
		}
	}
	for _, i := range st.assertNotEphemeral {
		if v.isEphemeral(i) {
			return fail(EphemeralRelativeCondition)
		}
	}
	if len(st.assertPuzzle) > 0 {
		ids := announcementIDs(st.announcePuzzle)
		for _, a := range st.assertPuzzle {
			if !ids[a] {
				return fail(rAssertPuzzleAnnouncementFailed)
			}
		}
	}
	if len(st.messages) > 0 {
		counts := map[string]int{}
		for _, m := range st.messages {
			counts[string(m.key)] += m.counter
		}
		for _, n := range counts {
			if n != 0 {
				return fail(MessageNotSentOrReceived)
			}
		}
	}
	return nil
}

func announcementIDs(anns []announcement) map[chia.Bytes32]bool {
	ids := make(map[chia.Bytes32]bool, len(anns))
	for _, a := range anns {
		ids[sha256.Sum256(append(append([]byte{}, a.prefix[:]...), a.msg...))] = true
	}
	return ids
}

// isEphemeral reports whether spend i's coin is created by another spend
// in the bundle.
func (v *validator) isEphemeral(i int) bool {
	s := v.ret.Spends[i]
	p, ok := v.state.spentCoins[s.Coin.ParentCoinInfo]
	if !ok {
		return false
	}
	return v.ret.Spends[p].created[newCoinKey{s.Coin.PuzzleHash, s.Coin.Amount}]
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
