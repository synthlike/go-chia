// Package offer makes, reads, takes and completes Chia offers: spend
// bundles that pay assets into the settlement puzzle and assert payments
// out of it, which a taker completes with the other side.
//
// An offer's maker spends its coins to settlement coins (coins locked by
// the settlement puzzle, wrapped in the asset's layers), and asserts the
// announcements of the payments it asks for. Those payments are part of
// the offer: in its serialized form, each asset's payments are the
// solution of a placeholder spend of a coin with parent 0. A taker
// builds the counter-offer, which pays what the maker asks for into
// settlement coins of its own, aggregates the two and completes them by
// spending every settlement coin with the payments the other side asked
// for.
//
// NFTs with royalties are traded as the reference wallet trades them: the
// NFT's spend states the price it is sold at, and its transfer program
// asserts that the buyer pays the royalty on it.
package offer

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/singleton"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// Asset is something an offer trades: XCH, a CAT or an NFT.
type Asset struct {
	// ID is a CAT's asset ID or an NFT's launcher ID, and zero for XCH.
	ID chia.Bytes32
	// NFT holds an NFT's layers. Its p2 puzzle hash is the settlement
	// puzzle's and it has no DID owner, as it is when traded.
	NFT *nft.NFT
}

// XCH is the asset XCH.
var XCH = Asset{}

// CAT is the CAT with the asset ID.
func CAT(assetID chia.Bytes32) Asset { return Asset{ID: assetID} }

// NFT is the NFT n as an asset. Only its layers matter: its launcher,
// metadata, metadata updater and royalty.
func NFT(n nft.NFT) Asset {
	n.Coin, n.Lineage, n.P2PuzzleHash = chia.Coin{}, singleton.LineageProof{}, puzzles.SettlementPaymentsHash
	if n.Ownership != nil {
		o := *n.Ownership
		o.Owner = nil
		n.Ownership = &o
	}
	return Asset{ID: n.LauncherID, NFT: &n}
}

// IsXCH reports whether a is XCH.
func (a Asset) IsXCH() bool { return a.ID == chia.Bytes32{} }

// IsNFT reports whether a is an NFT.
func (a Asset) IsNFT() bool { return a.NFT != nil }

// royalty is the NFT's royalty, or nil for a fungible asset or an NFT
// without the ownership layer.
func (a Asset) royalty() *nft.Royalty {
	if a.NFT == nil || a.NFT.Ownership == nil || a.NFT.Ownership.Royalty.BasisPoints == 0 {
		return nil
	}
	return &a.NFT.Ownership.Royalty
}

func (a Asset) String() string {
	switch {
	case a.IsXCH():
		return "XCH"
	case a.IsNFT():
		return "NFT " + a.ID.String()
	}
	return "CAT " + a.ID.String()
}

// SettlementPuzzle is the puzzle of the asset's settlement coins: the
// settlement puzzle wrapped in the asset's layers.
func (a Asset) SettlementPuzzle() chia.Program {
	switch {
	case a.IsXCH():
		return puzzles.SettlementPayments
	case a.IsNFT():
		return a.NFT.Puzzle(puzzles.SettlementPayments)
	}
	return cat.Puzzle(a.ID, puzzles.SettlementPayments)
}

// SettlementPuzzleHash is the hash of SettlementPuzzle.
func (a Asset) SettlementPuzzleHash() chia.Bytes32 {
	switch {
	case a.IsXCH():
		return puzzles.SettlementPaymentsHash
	case a.IsNFT():
		return a.NFT.PuzzleHash(puzzles.SettlementPaymentsHash)
	}
	return cat.PuzzleHash(a.ID, puzzles.SettlementPaymentsHash)
}

// parseAsset reads the asset of a settlement puzzle.
func parseAsset(puzzle chia.Program) (Asset, bool) {
	if puzzle.TreeHash() == puzzles.SettlementPaymentsHash {
		return XCH, true
	}
	if id, inner, ok := cat.Parse(puzzle); ok && inner.TreeHash() == puzzles.SettlementPaymentsHash {
		return CAT(id), true
	}
	if n, p2, ok := nft.Parse(puzzle); ok && p2.TreeHash() == puzzles.SettlementPaymentsHash && (n.Ownership == nil || n.Ownership.Owner == nil) {
		return NFT(n), true
	}
	return Asset{}, false
}

// Payment is a payment out of a settlement coin. Its nonce ties it to an
// offer: it is the hash of the coins the offer spends, so that the same
// payment in two offers needs two announcements.
type Payment struct {
	Nonce chia.Bytes32
	standard.Payment
}

// args are the payment's CREATE_COIN arguments as the settlement puzzle
// takes them: (puzzle_hash amount memos), with the memo list even when it
// is empty.
func (p Payment) args() chia.Program {
	memos := make([]chia.Program, len(p.Memos))
	for i, m := range p.Memos {
		memos[i] = chia.Atom(m)
	}
	return chia.List(chia.Atom(p.PuzzleHash[:]), chia.Uint(p.Amount), chia.List(memos...))
}

func parsePayment(nonce chia.Bytes32, args chia.Program) (Payment, error) {
	items, ok := args.ListItems()
	if !ok || len(items) < 2 {
		return Payment{}, fmt.Errorf("offer: bad payment %s", args)
	}
	p := Payment{Nonce: nonce}
	var ok1, ok2 bool
	p.PuzzleHash, ok1 = items[0].AsBytes32()
	p.Amount, ok2 = items[1].AsUint64()
	if !ok1 || !ok2 {
		return Payment{}, fmt.Errorf("offer: bad payment %s", args)
	}
	if len(items) > 2 {
		memos, ok := items[2].ListItems()
		if !ok {
			return Payment{}, fmt.Errorf("offer: bad payment memos %s", args)
		}
		for _, m := range memos {
			b, ok := m.AtomBytes()
			if !ok {
				return Payment{}, fmt.Errorf("offer: bad payment memo %s", m)
			}
			p.Memos = append(p.Memos, b)
		}
	}
	return p, nil
}

// settlementSolution is the settlement puzzle's solution that makes the
// payments: one (nonce . (args...)) per nonce, in the order the nonces
// first appear.
func settlementSolution(payments []Payment) chia.Program {
	var nonces []chia.Bytes32
	groups := map[chia.Bytes32][]chia.Program{}
	for _, p := range payments {
		if _, ok := groups[p.Nonce]; !ok {
			nonces = append(nonces, p.Nonce)
		}
		groups[p.Nonce] = append(groups[p.Nonce], p.args())
	}
	items := make([]chia.Program, len(nonces))
	for i, n := range nonces {
		items[i] = chia.Cons(chia.Atom(n[:]), chia.List(groups[n]...))
	}
	return chia.List(items...)
}

// Announcement is the assertion of the puzzle announcement that a
// settlement coin of the asset makes when it makes the payments, which
// share a nonce.
func Announcement(a Asset, payments []Payment) conditions.Condition {
	var nonce chia.Bytes32
	if len(payments) > 0 {
		nonce = payments[0].Nonce
	}
	args := make([]chia.Program, len(payments))
	for i, p := range payments {
		args[i] = p.args()
	}
	msg := chia.Cons(chia.Atom(nonce[:]), chia.List(args...)).TreeHash()
	return conditions.AssertPuzzleAnnouncement(conditions.PuzzleAnnouncementID(a.SettlementPuzzleHash(), msg[:]))
}

// Nonce is the nonce of an offer that spends coins: the tree hash of the
// list of (parent puzzle_hash amount), sorted by coin ID.
func Nonce(coins []chia.Coin) chia.Bytes32 {
	sorted := slices.Clone(coins)
	slices.SortFunc(sorted, func(a, b chia.Coin) int {
		ia, ib := a.ID(), b.ID()
		return bytes.Compare(ia[:], ib[:])
	})
	items := make([]chia.Program, len(sorted))
	for i, c := range sorted {
		items[i] = chia.List(chia.Atom(c.ParentCoinInfo[:]), chia.Atom(c.PuzzleHash[:]), chia.Uint(c.Amount))
	}
	return chia.List(items...).TreeHash()
}

// Requested is what an offer asks for of one asset.
type Requested struct {
	Asset    Asset
	Payments []Payment
}

// Offer is an offer: the maker's signed spends, which pay into settlement
// coins, and the payments it asks for in return.
type Offer struct {
	Requested []Requested
	Bundle    chia.SpendBundle
}

// SpendBundle is the offer in its serialized form: a placeholder spend
// for each requested asset, whose solution holds the payments, before the
// maker's spends. It is not valid on chain.
func (o Offer) SpendBundle() chia.SpendBundle {
	var spends []chia.CoinSpend
	for _, r := range o.Requested {
		puzzle := r.Asset.SettlementPuzzle()
		coin := chia.Coin{PuzzleHash: puzzle.TreeHash()}
		spends = append(spends, chia.NewCoinSpend(coin, puzzle, settlementSolution(r.Payments)))
	}
	return chia.SpendBundle{CoinSpends: append(spends, o.Bundle.CoinSpends...), AggregatedSignature: o.Bundle.AggregatedSignature}
}

// ID is the hash of the offer's serialized form, as chia names offers.
func (o Offer) ID() chia.Bytes32 { return o.SpendBundle().ID() }

// FromSpendBundle reads an offer from its serialized form.
func FromSpendBundle(sb chia.SpendBundle) (Offer, error) {
	o := Offer{Bundle: chia.SpendBundle{AggregatedSignature: sb.AggregatedSignature}}
	seen := map[chia.Bytes32]bool{}
	for _, cs := range sb.CoinSpends {
		if cs.PuzzleReveal.TreeHash() != cs.Coin.PuzzleHash {
			return Offer{}, fmt.Errorf("offer: coin %s: puzzle reveal does not match puzzle hash", cs.Coin.ID())
		}
		if cs.Coin.ParentCoinInfo != (chia.Bytes32{}) {
			o.Bundle.CoinSpends = append(o.Bundle.CoinSpends, cs)
			continue
		}
		a, ok := parseAsset(cs.PuzzleReveal)
		if !ok {
			return Offer{}, fmt.Errorf("offer: requested payments with an unknown puzzle %s", cs.PuzzleReveal.TreeHash())
		}
		if seen[a.ID] {
			return Offer{}, fmt.Errorf("offer: two sets of payments for %s", a)
		}
		seen[a.ID] = true
		groups, ok := cs.Solution.ListItems()
		if !ok {
			return Offer{}, errors.New("offer: bad requested payments")
		}
		r := Requested{Asset: a}
		names := map[chia.Bytes32]bool{}
		for _, g := range groups {
			n, rest, ok := g.Pair()
			nonce, ok2 := n.AsBytes32()
			args, ok3 := rest.ListItems()
			if !ok || !ok2 || !ok3 {
				return Offer{}, errors.New("offer: bad requested payments")
			}
			for _, arg := range args {
				p, err := parsePayment(nonce, arg)
				if err != nil {
					return Offer{}, err
				}
				// chia rejects an offer that asks for the same payment twice
				name := chia.Cons(chia.Atom(nonce[:]), p.args()).TreeHash()
				if names[name] {
					return Offer{}, fmt.Errorf("offer: a duplicate payment for %s", a)
				}
				names[name] = true
				r.Payments = append(r.Payments, p)
			}
		}
		o.Requested = append(o.Requested, r)
	}
	return o, nil
}

// Bytes is the offer's serialized form, uncompressed.
func (o Offer) Bytes() []byte { return o.SpendBundle().Bytes() }

// FromBytes reads an offer's serialized form, uncompressed.
func FromBytes(b []byte) (Offer, error) {
	sb, err := chia.SpendBundleFromBytes(b)
	if err != nil {
		return Offer{}, err
	}
	return FromSpendBundle(sb)
}

// OfferedCoin is a settlement coin the offer creates and leaves for the
// taker to spend.
type OfferedCoin struct {
	Asset Asset
	Coin  chia.Coin
	// Parent is the spend that creates the coin.
	Parent chia.CoinSpend
}

// OfferedCoins are the settlement coins the offer's spends create and do
// not spend themselves, in the order of the spends that create them.
func (o Offer) OfferedCoins() ([]OfferedCoin, error) {
	spent := map[chia.Bytes32]bool{}
	for _, cs := range o.Bundle.CoinSpends {
		spent[cs.Coin.ID()] = true
	}
	var r []OfferedCoin
	for _, cs := range o.Bundle.CoinSpends {
		if _, _, ok := singleton.Parse(cs.PuzzleReveal); ok {
			// an NFT's spend creates the NFT's next coin, which is offered
			// if the settlement puzzle owns it
			if _, _, ok := nft.Parse(cs.PuzzleReveal); !ok {
				continue
			}
			n, err := nft.Next(cs)
			if err != nil {
				return nil, err
			}
			if n.P2PuzzleHash == puzzles.SettlementPaymentsHash && (n.Ownership == nil || n.Ownership.Owner == nil) && !spent[n.Coin.ID()] {
				r = append(r, OfferedCoin{Asset: NFT(n), Coin: n.Coin, Parent: cs})
			}
			continue
		}
		a := XCH
		if id, _, ok := cat.Parse(cs.PuzzleReveal); ok {
			a = CAT(id)
		}
		ph := a.SettlementPuzzleHash()
		coins, err := chia.SpendBundle{CoinSpends: []chia.CoinSpend{cs}}.Additions()
		if err != nil {
			return nil, fmt.Errorf("offer: %w", err)
		}
		for _, c := range coins {
			if c.PuzzleHash == ph && !spent[c.ID()] {
				r = append(r, OfferedCoin{Asset: a, Coin: c, Parent: cs})
			}
		}
	}
	return r, nil
}

// ErrOutOfRange is the error, wrapped, when an amount the offer adds up
// does not fit in a uint64, so that one coin could not hold it. On chain
// each coin holds at most a uint64 of mojos, but a total of several coins
// or payments may be larger: an offer read from text can ask for payments
// whose total would wrap around to a small number.
var ErrOutOfRange = errors.New("offer: amount out of range")

// totals are amounts by asset ID, summed without overflow.
type totals map[chia.Bytes32]*big.Int

func (t totals) add(id chia.Bytes32, amount uint64) {
	if t[id] == nil {
		t[id] = new(big.Int)
	}
	t[id].Add(t[id], new(big.Int).SetUint64(amount))
}

// uint64s are the totals, or an error wrapping ErrOutOfRange if one does
// not fit in a uint64.
func (t totals) uint64s() (map[chia.Bytes32]uint64, error) {
	r := make(map[chia.Bytes32]uint64, len(t))
	for id, v := range t {
		if !v.IsUint64() {
			return nil, fmt.Errorf("%w: a total of %s for asset %s", ErrOutOfRange, v, id)
		}
		r[id] = v.Uint64()
	}
	return r, nil
}

// Offered is the total the offer gives of each asset, by ID (zero for
// XCH), and the assets. A total that does not fit in a uint64 is an
// error wrapping ErrOutOfRange.
func (o Offer) Offered() (map[chia.Bytes32]uint64, map[chia.Bytes32]Asset, error) {
	coins, err := o.OfferedCoins()
	if err != nil {
		return nil, nil, err
	}
	sums, assets := totals{}, map[chia.Bytes32]Asset{}
	for _, c := range coins {
		sums.add(c.Asset.ID, c.Coin.Amount)
		assets[c.Asset.ID] = c.Asset
	}
	amounts, err := sums.uint64s()
	if err != nil {
		return nil, nil, err
	}
	return amounts, assets, nil
}

// RequestedAmounts is the total the offer asks for of each asset, by ID.
// A total that does not fit in a uint64 is an error wrapping
// ErrOutOfRange.
func (o Offer) RequestedAmounts() (map[chia.Bytes32]uint64, error) {
	sums := totals{}
	for _, req := range o.Requested {
		for _, p := range req.Payments {
			sums.add(req.Asset.ID, p.Amount)
		}
	}
	return sums.uint64s()
}

// Fee is what the offer's spends leave for the farmer: what they spend
// less what they create. Settlement coins count as created.
func (o Offer) Fee() (uint64, error) {
	coins, err := o.Bundle.Additions()
	if err != nil {
		return 0, err
	}
	var in, out big.Int
	for _, cs := range o.Bundle.CoinSpends {
		in.Add(&in, new(big.Int).SetUint64(cs.Coin.Amount))
	}
	for _, c := range coins {
		out.Add(&out, new(big.Int).SetUint64(c.Amount))
	}
	fee := in.Sub(&in, &out)
	if fee.Sign() < 0 {
		return 0, errors.New("offer: the spends create more than they spend")
	}
	if !fee.IsUint64() {
		return 0, fmt.Errorf("%w: fee of %s", ErrOutOfRange, fee)
	}
	return fee.Uint64(), nil
}

// arbitrage is, for each asset in the offer, what it gives less what it
// asks for, in the order chia lists them: requested assets first.
func (o Offer) arbitrage() ([]Asset, map[chia.Bytes32]*big.Int, error) {
	coins, err := o.OfferedCoins()
	if err != nil {
		return nil, nil, err
	}
	var order []Asset
	r := map[chia.Bytes32]*big.Int{}
	add := func(a Asset) {
		if _, ok := r[a.ID]; !ok {
			order = append(order, a)
			r[a.ID] = new(big.Int)
		}
	}
	for _, req := range o.Requested {
		add(req.Asset)
		for _, p := range req.Payments {
			r[req.Asset.ID].Sub(r[req.Asset.ID], new(big.Int).SetUint64(p.Amount))
		}
	}
	for _, c := range coins {
		add(c.Asset)
		r[c.Asset.ID].Add(r[c.Asset.ID], new(big.Int).SetUint64(c.Coin.Amount))
	}
	return order, r, nil
}

// Aggregate combines offers into one, which asks for all their payments
// and holds all their spends: a taker's counter-offer with the offer it
// takes.
func Aggregate(offers ...Offer) (Offer, error) {
	var r Offer
	bundles := make([]chia.SpendBundle, len(offers))
	inputs := map[chia.Bytes32]bool{}
	index := map[chia.Bytes32]int{}
	seenPayments := map[chia.Bytes32]map[chia.Bytes32]bool{}
	for i, o := range offers {
		for _, cs := range o.Bundle.CoinSpends {
			id := cs.Coin.ID()
			if inputs[id] {
				return Offer{}, fmt.Errorf("offer: the offers both spend coin %s", id)
			}
			inputs[id] = true
		}
		for _, req := range o.Requested {
			j, ok := index[req.Asset.ID]
			if !ok {
				index[req.Asset.ID] = len(r.Requested)
				r.Requested = append(r.Requested, Requested{Asset: req.Asset})
				j = index[req.Asset.ID]
				seenPayments[req.Asset.ID] = map[chia.Bytes32]bool{}
			} else if r.Requested[j].Asset.SettlementPuzzleHash() != req.Asset.SettlementPuzzleHash() {
				return Offer{}, fmt.Errorf("offer: the offers disagree on what %s is", req.Asset)
			}
			names := seenPayments[req.Asset.ID]
			for _, p := range req.Payments {
				name := chia.Cons(chia.Atom(p.Nonce[:]), p.args()).TreeHash()
				if names[name] {
					return Offer{}, fmt.Errorf("offer: a duplicate payment for %s", req.Asset)
				}
				names[name] = true
			}
			r.Requested[j].Payments = append(r.Requested[j].Payments, req.Payments...)
		}
		bundles[i] = o.Bundle
	}
	r.Bundle = chia.Aggregate(bundles...)
	return r, nil
}

// Complete is the spend bundle that settles the offer, which must give
// at least what it asks for of every asset: an offer aggregated with its
// counter-offer. It spends every settlement coin the offer leaves, the
// first of each asset with the payments asked for of it. What is left of
// an asset, beyond what is asked for, goes to arbitragePH, which may be
// nil if nothing is left; an asset that is offered and not asked for is
// left over in full. What is left must fit in one coin, or Complete fails
// with ErrOutOfRange.
func (o Offer) Complete(arbitragePH *chia.Bytes32) (chia.SpendBundle, error) {
	order, arb, err := o.arbitrage()
	if err != nil {
		return chia.SpendBundle{}, err
	}
	for id, v := range arb {
		if v.Sign() < 0 {
			return chia.SpendBundle{}, fmt.Errorf("offer: asks for %s more of %s than it gives", new(big.Int).Neg(v), assetName(o, id))
		}
	}
	coins, err := o.OfferedCoins()
	if err != nil {
		return chia.SpendBundle{}, err
	}
	requested := map[chia.Bytes32][]Payment{}
	for _, req := range o.Requested {
		requested[req.Asset.ID] = append(requested[req.Asset.ID], req.Payments...)
	}
	var spends []chia.CoinSpend
	for _, a := range order {
		var offered []OfferedCoin
		for _, c := range coins {
			if c.Asset.ID == a.ID {
				offered = append(offered, c)
			}
		}
		payments := slices.Clone(requested[a.ID])
		if left := arb[a.ID]; left.Sign() > 0 {
			if arbitragePH == nil {
				return chia.SpendBundle{}, fmt.Errorf("offer: %s of %s is left over and there is no puzzle hash to send it to", left, a)
			}
			if !left.IsUint64() {
				return chia.SpendBundle{}, fmt.Errorf("%w: %s of %s is left over, more than one coin can hold", ErrOutOfRange, left, a)
			}
			payments = append(payments, Payment{Payment: standard.Payment{PuzzleHash: *arbitragePH, Amount: left.Uint64()}})
		}
		s, err := spendSettlement(a, offered, settlementSolution(payments))
		if err != nil {
			return chia.SpendBundle{}, err
		}
		spends = append(spends, s...)
	}
	return chia.Aggregate(chia.SpendBundle{CoinSpends: spends}, o.Bundle), nil
}

func assetName(o Offer, id chia.Bytes32) string {
	for _, r := range o.Requested {
		if r.Asset.ID == id {
			return r.Asset.String()
		}
	}
	return id.String()
}

// spendSettlement spends settlement coins of one asset: the first with
// the solution, the others with none.
func spendSettlement(a Asset, coins []OfferedCoin, solution chia.Program) ([]chia.CoinSpend, error) {
	sol := func(i int) chia.Program {
		if i == 0 {
			return solution
		}
		return chia.Nil
	}
	switch {
	case len(coins) == 0:
		return nil, fmt.Errorf("offer: no settlement coins of %s", a)
	case a.IsXCH():
		var r []chia.CoinSpend
		for i, c := range coins {
			r = append(r, chia.NewCoinSpend(c.Coin, puzzles.SettlementPayments, sol(i)))
		}
		return r, nil
	case a.IsNFT():
		var r []chia.CoinSpend
		for i, c := range coins {
			n, err := nft.FromParentSpend(c.Parent, c.Coin)
			if err != nil {
				return nil, err
			}
			s, err := nft.Spend(n, puzzles.SettlementPayments, sol(i))
			if err != nil {
				return nil, err
			}
			r = append(r, s)
		}
		return r, nil
	}
	// CATs spend as a ring, which chia orders by coin bytes
	type item struct {
		index int
		key   []byte
		spend cat.Spend
	}
	items := make([]item, len(coins))
	for i, c := range coins {
		ct, err := cat.FromParentSpend(c.Parent, c.Coin)
		if err != nil {
			return nil, err
		}
		key := append(append(slices.Clone(c.Coin.ParentCoinInfo[:]), c.Coin.PuzzleHash[:]...), uint64Bytes(c.Coin.Amount)...)
		items[i] = item{i, key, cat.Spend{Cat: ct, InnerPuzzle: puzzles.SettlementPayments, InnerSolution: sol(i)}}
	}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b item) int { return bytes.Compare(a.key, b.key) })
	ring := make([]cat.Spend, len(sorted))
	for i, it := range sorted {
		ring[i] = it.spend
	}
	spent, err := cat.SpendAll(ring)
	if err != nil {
		return nil, err
	}
	r := make([]chia.CoinSpend, len(coins))
	for i, it := range sorted {
		r[it.index] = spent[i]
	}
	return r, nil
}

func uint64Bytes(v uint64) []byte {
	b := make([]byte, 8)
	for i := range 8 {
		b[i] = byte(v >> (56 - 8*i))
	}
	return b
}
