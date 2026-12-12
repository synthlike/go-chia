package sim

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"sort"
	"sync"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/rpc"
)

// Mempool limits, from chia-blockchain's mempool.
const (
	MaxSpendsPerItem = 1000
	// MaxTxCost is the most a bundle may cost in the mempool.
	MaxTxCost = MaxBlockCost / 2
	// MinFeeIncrease is how much a replacement must add to the fees of the
	// items it replaces.
	MinFeeIncrease = 10_000_000
	feeLimit       = 1 << 50
)

// Sim is an in-memory coin set with a mempool, which takes spend bundles
// the way a full node does and puts them into blocks when asked.
//
// Coins come from Mint. PushTx validates a bundle against the coin set
// and the peak, the latest block: one that is valid joins the mempool, and
// one that waits for a height is kept and retried after every block. Farm
// makes the next block from the mempool.
//
// The mempool takes every valid bundle: it is never full, so it has no fee
// rules but replacement's. It does not deduplicate identical spends or
// fast-forward singleton spends.
//
// A Sim is safe for concurrent use.
type Sim struct {
	mu        sync.Mutex
	net       network.Network
	forks     *Forks
	blockTime uint64
	height    uint32
	timestamp uint64
	coins     map[chia.Bytes32]*record
	order     []chia.Bytes32 // coin IDs as created
	mempool   []*item
	pending   []*item // waiting for a height, or for a replacement to be possible
	minted    uint64
	// the cost and fees of the latest block
	lastCost, lastFees uint64
}

type record struct {
	rpc.CoinRecord
	hint  []byte
	spend *chia.CoinSpend
}

type item struct {
	bundle   chia.SpendBundle
	id       chia.Bytes32
	conds    *BundleConditions
	fee      uint64
	removals []chia.Bytes32
	// effective time locks, for expiry and replacement
	assertHeight        uint32
	assertSeconds       uint64
	assertBeforeHeight  *uint32
	assertBeforeSeconds *uint64
}

func (it *item) cost() uint64 { return it.conds.Cost }

// Option configures a Sim.
type Option func(*Sim)

// WithNetwork sets the network whose AGG_SIG data signatures cover, and
// whose fork heights the sim follows unless WithForks sets them:
// network.Mainnet by default.
func WithNetwork(n network.Network) Option { return func(s *Sim) { s.net = n } }

// WithForks sets the fork heights: by default, the network's.
func WithForks(f Forks) Option { return func(s *Sim) { s.forks = &f } }

// WithPeak sets the height and timestamp of the latest block. By default
// it is block 10,000,000 at 1,800,000,000 seconds.
func WithPeak(height uint32, timestamp uint64) Option {
	return func(s *Sim) { s.height, s.timestamp = height, timestamp }
}

// WithBlockTime sets the seconds between the blocks Farm makes: 52 by
// default, about mainnet's time between transaction blocks.
func WithBlockTime(seconds uint64) Option { return func(s *Sim) { s.blockTime = seconds } }

// New is an empty coin set.
func New(opts ...Option) *Sim {
	s := &Sim{
		net:       network.Mainnet,
		blockTime: 52,
		height:    10_000_000,
		timestamp: 1_800_000_000,
		coins:     map[chia.Bytes32]*record{},
	}
	for _, o := range opts {
		o(s)
	}
	if s.forks == nil {
		f := NetworkForks(s.net)
		s.forks = &f
	}
	return s
}

// Network is the network the simulator signs for.
func (s *Sim) Network() network.Network { return s.net }

// Height is the latest block's height.
func (s *Sim) Height() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.height
}

// Timestamp is the latest block's timestamp.
func (s *Sim) Timestamp() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.timestamp
}

// Mint adds a coin to the latest block, out of nothing.
func (s *Sim) Mint(puzzleHash chia.Bytes32, amount uint64) chia.Coin {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.minted++
	parent := sha256.Sum256(binary.BigEndian.AppendUint64([]byte("sim mint"), s.minted))
	c := chia.Coin{ParentCoinInfo: parent, PuzzleHash: puzzleHash, Amount: amount}
	s.add(c, nil)
	return c
}

func (s *Sim) add(c chia.Coin, hint []byte) *record {
	r := &record{CoinRecord: rpc.CoinRecord{Coin: c, ConfirmedBlockIndex: s.height, Timestamp: s.timestamp}, hint: hint}
	id := c.ID()
	s.coins[id] = r
	s.order = append(s.order, id)
	return r
}

// Status is the outcome of PushTx: rpc.StatusSuccess or rpc.StatusPending.
type Status = string

// PushTx offers a spend bundle to the mempool, as the push_tx RPC does.
// A valid bundle joins the mempool: rpc.StatusSuccess. One that is valid
// only at a later height, or that conflicts with a mempool item it cannot
// replace, is kept and retried after each block: rpc.StatusPending, with
// the reason as the error. Any other bundle is rejected with an *Error.
func (s *Sim) PushTx(sb chia.SpendBundle) (Status, error) {
	// the simulator keeps its own copy, which the caller cannot change
	sb = cloneBundle(sb)
	if len(sb.CoinSpends) == 0 {
		return "", fail(InvalidSpendBundle)
	}
	if len(sb.CoinSpends) > MaxSpendsPerItem {
		return "", fail(TooManySpends)
	}
	id := sb.ID()

	s.mu.Lock()
	if slices.ContainsFunc(s.mempool, func(it *item) bool { return it.id == id }) {
		s.mu.Unlock()
		return rpc.StatusSuccess, nil
	}
	flags := s.forks.Flags(s.height) | MempoolMode
	net := s.net
	s.mu.Unlock()

	conds, err := Validate(sb, MaxTxCost, flags, net)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.mempool, func(it *item) bool { return it.id == id }) {
		return rpc.StatusSuccess, nil
	}
	if curFlags := s.forks.Flags(s.height) | MempoolMode; curFlags != flags {
		conds, err = Validate(sb, MaxTxCost, curFlags, s.net)
		if err != nil {
			return "", err
		}
	}
	return s.addItem(sb, id, conds)
}

// addItem is the rest of the mempool's checks, which depend on the coin
// set, the peak and the mempool: mempool_manager's validate_spend_bundle
// and add_spend_bundle. Pending items come back through here.
func (s *Sim) addItem(sb chia.SpendBundle, id chia.Bytes32, conds *BundleConditions) (Status, error) {
	for _, cs := range sb.CoinSpends {
		if !canonical(cs.PuzzleReveal) || !canonical(cs.Solution) {
			return "", fail(InvalidCoinSolution)
		}
	}
	additions := map[chia.Bytes32]chia.Coin{}
	for _, c := range conds.Additions() {
		additions[c.ID()] = c
	}
	records := map[chia.Bytes32]rpc.CoinRecord{}
	it := &item{bundle: sb, id: id, conds: conds}
	for _, sp := range conds.Spends {
		it.removals = append(it.removals, sp.CoinID)
		if r, ok := s.coins[sp.CoinID]; ok {
			records[sp.CoinID] = r.CoinRecord
		} else if c, ok := additions[sp.CoinID]; ok {
			// an ephemeral coin, created and spent in the next block
			records[sp.CoinID] = rpc.CoinRecord{Coin: c, ConfirmedBlockIndex: s.height + 1, Timestamp: s.timestamp}
		} else {
			return "", fail(UnknownUnspent)
		}
	}
	if conds.Cost == 0 {
		return "", fail(Unknown)
	}
	if conds.Cost > MaxTxCost {
		return "", fail(BlockCostExceedsMax)
	}
	fee := conds.Fee()
	var total uint64
	for _, m := range s.mempool {
		total += m.fee
	}
	if fee.Cmp(big.NewInt(feeLimit)) > 0 || math.MaxInt64-total <= fee.Uint64() {
		return "", fail(InvalidBlockFeeAmount)
	}
	it.fee = fee.Uint64()

	var conflicts []*item
	for _, sp := range conds.Spends {
		if records[sp.CoinID].Spent {
			return "", fail(DoubleSpend)
		}
		for _, m := range s.mempool {
			if slices.Contains(m.removals, sp.CoinID) && !slices.Contains(conflicts, m) {
				conflicts = append(conflicts, m)
			}
		}
	}

	nowrap := s.height >= s.forks.HardFork2
	tlErr := CheckTimeLocks(records, conds, s.height, s.timestamp, nowrap)
	it.effectiveTimeLocks(records, nowrap)
	if it.assertBeforeHeight != nil && *it.assertBeforeHeight <= it.assertHeight {
		return "", fail(ImpossibleHeightAbsoluteConstraints)
	}
	if it.assertBeforeSeconds != nil && *it.assertBeforeSeconds <= it.assertSeconds {
		return "", fail(ImpossibleSecondsAbsoluteConstraints)
	}
	if tlErr != nil {
		if c := ErrorCode(tlErr); c == AssertHeightAbsoluteFailed || c == AssertHeightRelativeFailed {
			s.keep(it)
			return rpc.StatusPending, tlErr
		}
		return "", tlErr
	}
	if len(conflicts) > 0 {
		if !canReplace(conflicts, it) {
			s.keep(it)
			return rpc.StatusPending, fail(MempoolConflict)
		}
		s.mempool = slices.DeleteFunc(s.mempool, func(m *item) bool { return slices.Contains(conflicts, m) })
	}
	s.mempool = append(s.mempool, it)
	return rpc.StatusSuccess, nil
}

// keep puts an item aside to retry after the next block.
func (s *Sim) keep(it *item) {
	if !slices.ContainsFunc(s.pending, func(p *item) bool { return p.id == it.id }) {
		s.pending = append(s.pending, it)
	}
}

// effectiveTimeLocks resolves the relative time locks to absolute ones,
// as mempool_manager's compute_assert_height.
func (it *item) effectiveTimeLocks(records map[chia.Bytes32]rpc.CoinRecord, nowrap bool) {
	c := it.conds
	it.assertHeight = c.HeightAbsolute
	it.assertSeconds = c.SecondsAbsolute
	it.assertBeforeHeight = c.BeforeHeightAbsolute
	it.assertBeforeSeconds = c.BeforeSecondsAbsolute
	for _, sp := range c.Spends {
		r := records[sp.CoinID]
		if sp.HeightRelative != nil {
			it.assertHeight = max(it.assertHeight, add32(r.ConfirmedBlockIndex, *sp.HeightRelative, nowrap))
		}
		if sp.SecondsRelative != nil {
			it.assertSeconds = max(it.assertSeconds, add64(r.Timestamp, *sp.SecondsRelative, nowrap))
		}
		if sp.BeforeHeightRelative != nil {
			it.assertBeforeHeight = minPtr(it.assertBeforeHeight, add32(r.ConfirmedBlockIndex, *sp.BeforeHeightRelative, nowrap))
		}
		if sp.BeforeSecondsRelative != nil {
			it.assertBeforeSeconds = minPtr(it.assertBeforeSeconds, add64(r.Timestamp, *sp.BeforeSecondsRelative, nowrap))
		}
	}
}

// feeRateGreater reports whether feeA/costA > feeB/costB using exact 128-bit arithmetic.
func feeRateGreater(feeA, costA, feeB, costB uint64) bool {
	hiA, loA := bits.Mul64(feeA, costB)
	hiB, loB := bits.Mul64(feeB, costA)
	if hiA != hiB {
		return hiA > hiB
	}
	return loA > loB
}

// canReplace is mempool_manager's can_replace: the new item spends every
// coin the conflicting items spend, keeps their time locks, pays more per
// cost, and adds at least MinFeeIncrease to their fees.
func canReplace(conflicts []*item, it *item) bool {
	var fees, cost uint64
	for _, c := range conflicts {
		fees += c.fee
		cost += c.cost()
		for _, id := range c.removals {
			if !slices.Contains(it.removals, id) {
				return false
			}
		}
		if it.assertHeight != c.assertHeight || !equalPtr(it.assertBeforeHeight, c.assertBeforeHeight) ||
			!equalPtr(it.assertBeforeSeconds, c.assertBeforeSeconds) {
			return false
		}
	}
	if !feeRateGreater(it.fee, it.cost(), fees, cost) {
		return false
	}
	return it.fee >= fees && it.fee-fees >= MinFeeIncrease
}

func equalPtr[T comparable](a, b *T) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// Block is a block the simulator made.
type Block struct {
	Height    uint32
	Timestamp uint64
	Bundles   []chia.SpendBundle
	// Additions and Removals are the coins the block created and spent,
	// ephemeral coins in both.
	Additions, Removals []chia.Coin
}

// Farm makes the next block, BlockTime seconds after the latest one, from
// the mempool.
func (s *Sim) Farm() Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.farm(s.blockTime)
}

// FarmAfter makes the next block, seconds after the latest one, from the
// mempool: its items with the highest fee per cost first, as many as fit
// in MaxBlockCost. Afterwards the mempool drops the items the new block
// expired, and retries the pending ones.
func (s *Sim) FarmAfter(seconds uint64) Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.farm(seconds)
}

func (s *Sim) farm(seconds uint64) Block {
	oldFlags := s.forks.Flags(s.height) | MempoolMode
	items := slices.Clone(s.mempool)
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		return feeRateGreater(a.fee, a.cost(), b.fee, b.cost())
	})
	s.height++
	s.timestamp += seconds
	b := Block{Height: s.height, Timestamp: s.timestamp}
	var cost, fees uint64
	included := map[*item]bool{}
	for _, it := range items {
		if cost+it.cost() > MaxBlockCost {
			continue
		}
		cost += it.cost()
		fees += it.fee
		included[it] = true
		b.Bundles = append(b.Bundles, cloneBundle(it.bundle))
		for _, sp := range it.conds.Spends {
			for _, nc := range sp.CreateCoin {
				c := chia.Coin{ParentCoinInfo: sp.CoinID, PuzzleHash: nc.PuzzleHash, Amount: nc.Amount}
				s.add(c, nc.Hint)
				b.Additions = append(b.Additions, c)
			}
		}
		for _, cs := range it.bundle.CoinSpends {
			r := s.coins[cs.Coin.ID()]
			r.Spent, r.SpentBlockIndex = true, s.height
			r.spend = &cs
			b.Removals = append(b.Removals, cs.Coin)
		}
	}
	s.lastCost, s.lastFees = cost, fees
	s.mempool = slices.DeleteFunc(s.mempool, func(it *item) bool {
		return included[it] ||
			(it.assertBeforeSeconds != nil && *it.assertBeforeSeconds <= s.timestamp) ||
			(it.assertBeforeHeight != nil && *it.assertBeforeHeight <= s.height)
	})
	newFlags := s.forks.Flags(s.height) | MempoolMode
	pending := s.pending
	s.pending = nil
	for _, it := range pending {
		conds := it.conds
		if newFlags != oldFlags {
			var err error
			conds, err = Validate(it.bundle, MaxTxCost, newFlags, s.net)
			if err != nil {
				continue
			}
		}
		s.addItem(it.bundle, it.id, conds)
	}
	return b
}

// FarmBlocks makes n blocks.
func (s *Sim) FarmBlocks(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for range n {
		s.farm(s.blockTime)
	}
}

// Mempool is the bundles waiting for the next block, in the order they
// arrived.
func (s *Sim) Mempool() []chia.SpendBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := make([]chia.SpendBundle, len(s.mempool))
	for i, it := range s.mempool {
		r[i] = cloneBundle(it.bundle)
	}
	return r
}

// Pending is the bundles kept to retry after the next block.
func (s *Sim) Pending() []chia.SpendBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := make([]chia.SpendBundle, len(s.pending))
	for i, it := range s.pending {
		r[i] = cloneBundle(it.bundle)
	}
	return r
}

// CoinRecord is the record of the coin with this ID.
func (s *Sim) CoinRecord(id chia.Bytes32) (rpc.CoinRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.coins[id]
	if !ok {
		return rpc.CoinRecord{}, false
	}
	return r.CoinRecord, true
}

func (s *Sim) query(q rpc.CoinQuery, match func(*record) bool) []rpc.CoinRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []rpc.CoinRecord
	for _, id := range s.order {
		r := s.coins[id]
		h := r.ConfirmedBlockIndex
		if (r.Spent && !q.IncludeSpent) || (q.StartHeight != 0 && h < q.StartHeight) ||
			(q.EndHeight != 0 && h >= q.EndHeight) || !match(r) {
			continue
		}
		out = append(out, r.CoinRecord)
	}
	return out
}

// CoinRecordsByPuzzleHash are the records of the coins locked by ph.
func (s *Sim) CoinRecordsByPuzzleHash(ph chia.Bytes32, q rpc.CoinQuery) []rpc.CoinRecord {
	return s.query(q, func(r *record) bool { return r.Coin.PuzzleHash == ph })
}

// CoinRecordsByHint are the records of the coins created with this hint,
// the first memo of their CREATE_COIN.
func (s *Sim) CoinRecordsByHint(hint chia.Bytes32, q rpc.CoinQuery) []rpc.CoinRecord {
	return s.query(q, func(r *record) bool { return string(r.hint) == string(hint[:]) })
}

// CoinRecordsByPuzzleHashes are the records of the coins locked by any of
// phs.
func (s *Sim) CoinRecordsByPuzzleHashes(phs []chia.Bytes32, q rpc.CoinQuery) []rpc.CoinRecord {
	return s.query(q, func(r *record) bool { return slices.Contains(phs, r.Coin.PuzzleHash) })
}

// CoinRecordsByNames are the records of the coins with these IDs.
func (s *Sim) CoinRecordsByNames(ids []chia.Bytes32, q rpc.CoinQuery) []rpc.CoinRecord {
	return s.query(q, func(r *record) bool { return slices.Contains(ids, r.Coin.ID()) })
}

// CoinRecordsByParentIDs are the records of the children of these coins.
func (s *Sim) CoinRecordsByParentIDs(ids []chia.Bytes32, q rpc.CoinQuery) []rpc.CoinRecord {
	return s.query(q, func(r *record) bool { return slices.Contains(ids, r.Coin.ParentCoinInfo) })
}

// PuzzleAndSolution is how a spent coin was spent.
func (s *Sim) PuzzleAndSolution(id chia.Bytes32) (chia.CoinSpend, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.coins[id]
	if !ok || r.spend == nil {
		return chia.CoinSpend{}, false
	}
	return cloneSpend(*r.spend), true
}

// cloneBundle is a copy of sb that shares no memory with it, so that the
// simulator's bundles and those it returns can each change alone.
func cloneBundle(sb chia.SpendBundle) chia.SpendBundle {
	spends := make([]chia.CoinSpend, len(sb.CoinSpends))
	for i, cs := range sb.CoinSpends {
		spends[i] = cloneSpend(cs)
	}
	return chia.SpendBundle{CoinSpends: spends, AggregatedSignature: sb.AggregatedSignature}
}

func cloneSpend(cs chia.CoinSpend) chia.CoinSpend {
	return chia.CoinSpend{Coin: cs.Coin, PuzzleReveal: bytes.Clone(cs.PuzzleReveal), Solution: bytes.Clone(cs.Solution)}
}

// canonical reports whether a serialized program encodes every atom's
// length in the fewest bytes and has no back references, as
// mempool_manager's is_clvm_canonical.
func canonical(b []byte) bool {
	off, left := 0, 1
	for left > 0 {
		if off >= len(b) {
			return false
		}
		x := b[off]
		switch {
		case x == 0xff:
			left++
			off++
			continue
		case x == 0xfe:
			return false
		case x <= 0x80:
			off++
		default:
			prefix, mask, minLen := 0, byte(0), uint64(0)
			switch {
			case x&0xc0 == 0x80:
				prefix, mask, minLen = 0, 0x3f, 1
			case x&0xe0 == 0xc0:
				prefix, mask, minLen = 1, 0x1f, 1<<6
			case x&0xf0 == 0xe0:
				prefix, mask, minLen = 2, 0x0f, 1<<13
			case x&0xf8 == 0xf0:
				prefix, mask, minLen = 3, 0x07, 1<<20
			case x&0xfc == 0xf8:
				prefix, mask, minLen = 4, 0x03, 1<<27
			default:
				prefix, mask, minLen = 5, 0x01, 1<<34
			}
			n := uint64(x & mask)
			for range prefix {
				off++
				if off >= len(b) {
					return false
				}
				n = n<<8 | uint64(b[off])
			}
			if n < minLen || n > uint64(len(b)-(off+1)) {
				return false
			}
			if n == 1 && b[off+1] < 0x80 {
				return false
			}
			off += 1 + int(n)
		}
		left--
	}
	return off == len(b)
}
