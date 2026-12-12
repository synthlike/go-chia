package offer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/cat"
	"github.com/synthlike/go-chia/puzzles/nft"
	"github.com/synthlike/go-chia/puzzles/standard"
	"github.com/synthlike/go-chia/sign"
)

// Wallet is what a standard puzzle layer owns that an offer may spend.
// Make and Take spend every coin of each asset they give, and the XCH
// coins for the fee; change goes back to the layer.
type Wallet struct {
	Layer standard.Layer
	XCH   []chia.Coin
	CATs  []cat.Cat
	NFTs  []nft.NFT
}

// Amount is an amount of an asset, in mojos; 1 for an NFT.
type Amount struct {
	Asset  Asset
	Amount uint64
}

// Unsigned is an offer whose spends still need the maker's signatures.
type Unsigned struct {
	Requested []Requested
	Spends    []chia.CoinSpend
}

// Sign signs the spends, making the offer.
func (u Unsigned) Sign(ctx context.Context, net network.Network, signer sign.Signer) (Offer, error) {
	sb, err := sign.SpendBundle(ctx, u.Spends, net, signer)
	if err != nil {
		return Offer{}, err
	}
	return Offer{Requested: u.Requested, Bundle: sb}, nil
}

// Make makes an offer from the wallet that gives the amounts in gives
// and asks for those in wants, paid to the wallet's puzzle hash, leaving
// fee for the farmer.
//
// Royalties follow the reference wallet. An NFT with royalties that is
// given states the price it is sold at, each fungible amount wanted
// divided among such NFTs, and its transfer program will require the
// royalty on that price. For an NFT with royalties that is wanted, the
// maker pays the royalty on each fungible amount it gives, divided among
// such NFTs, into a settlement coin that it spends in the offer itself.
func Make(w Wallet, gives, wants []Amount, fee uint64) (Unsigned, error) {
	var entries []entry
	for _, g := range gives {
		entries = append(entries, entry{g.Asset, true, g.Amount})
	}
	for _, a := range wants {
		entries = append(entries, entry{a.Asset, false, a.Amount})
	}
	return build(w, entries, fee)
}

// Take makes the counter-offer that takes o from the wallet: it gives
// what o asks for and asks for what o gives. Sign it, aggregate it with
// o and complete the result, as Accept does.
func Take(o Offer, w Wallet, fee uint64) (Unsigned, error) {
	order, arb, err := o.arbitrage()
	if err != nil {
		return Unsigned{}, err
	}
	var entries []entry
	for _, a := range order {
		v := arb[a.ID]
		if !new(big.Int).Abs(v).IsUint64() {
			return Unsigned{}, fmt.Errorf("%w: %s of %s", ErrOutOfRange, v, a)
		}
		switch v.Sign() {
		case -1:
			entries = append(entries, entry{a, true, new(big.Int).Neg(v).Uint64()})
		case 1:
			entries = append(entries, entry{a, false, v.Uint64()})
		}
	}
	return build(w, entries, fee)
}

// Accept takes o from the wallet: it makes and signs the counter-offer
// and completes the trade, sending anything left over to the wallet. The
// result is ready to push.
func Accept(ctx context.Context, o Offer, w Wallet, fee uint64, net network.Network, signer sign.Signer) (chia.SpendBundle, error) {
	u, err := Take(o, w, fee)
	if err != nil {
		return chia.SpendBundle{}, err
	}
	counter, err := u.Sign(ctx, net, signer)
	if err != nil {
		return chia.SpendBundle{}, err
	}
	both, err := Aggregate(o, counter)
	if err != nil {
		return chia.SpendBundle{}, err
	}
	ph := w.Layer.PuzzleHash()
	return both.Complete(&ph)
}

type entry struct {
	asset  Asset
	give   bool
	amount uint64
}

type royaltyPayment struct {
	launcherID chia.Bytes32
	payment    standard.Payment
}

// royaltyAmount is chia's compute_royalty_amount: amount divided among
// split NFTs, times basis points over 10000, in integers. An NFT's puzzle
// can hold more than 10000 basis points, and the royalty then may not fit
// in a coin.
func royaltyAmount(amount uint64, split int, bps uint16) (uint64, error) {
	v := new(big.Int).SetUint64(amount / uint64(split))
	v.Mul(v, big.NewInt(int64(bps)))
	v.Div(v, big.NewInt(nft.MaxRoyaltyBasisPoints))
	if !v.IsUint64() {
		return 0, fmt.Errorf("%w: a royalty of %s", ErrOutOfRange, v)
	}
	return v.Uint64(), nil
}

func build(w Wallet, entries []entry, fee uint64) (Unsigned, error) {
	receive := w.Layer.PuzzleHash()
	seen := map[chia.Bytes32]bool{}
	offerSplit, requestSplit := 0, 0
	givesXCH := false
	for _, e := range entries {
		if seen[e.asset.ID] {
			return Unsigned{}, fmt.Errorf("offer: %s listed twice", e.asset)
		}
		seen[e.asset.ID] = true
		if e.amount == 0 || (e.asset.IsNFT() && e.amount != 1) {
			return Unsigned{}, fmt.Errorf("offer: bad amount %d of %s", e.amount, e.asset)
		}
		if e.asset.royalty() != nil {
			if e.give {
				offerSplit++
			} else {
				requestSplit++
			}
		}
		if e.give && e.asset.IsXCH() {
			givesXCH = true
		}
	}

	// the prices given NFTs sell at, and the royalties wanted NFTs need
	var prices []nft.TradePrice
	var required []Asset
	for _, e := range entries {
		if !e.give && !e.asset.IsNFT() && offerSplit > 0 {
			prices = append(prices, nft.TradePrice{Amount: e.amount / uint64(offerSplit), PuzzleHash: e.asset.SettlementPuzzleHash()})
		}
		if !e.give && e.asset.royalty() != nil {
			required = append(required, e.asset)
		}
	}
	royalties := map[chia.Bytes32][]royaltyPayment{}
	for _, e := range entries {
		if e.give && !e.asset.IsNFT() && requestSplit > 0 {
			for _, n := range required {
				r := n.royalty()
				amount, err := royaltyAmount(e.amount, requestSplit, r.BasisPoints)
				if err != nil {
					return Unsigned{}, err
				}
				royalties[e.asset.ID] = append(royalties[e.asset.ID], royaltyPayment{n.ID, standard.Hinted(r.PuzzleHash, amount)})
			}
		}
	}

	// the coins given, whose IDs make the nonce
	var offered []chia.Coin
	cats := map[chia.Bytes32][]cat.Cat{}
	nfts := map[chia.Bytes32]nft.NFT{}
	for _, e := range entries {
		if !e.give {
			continue
		}
		switch {
		case e.asset.IsXCH():
			if len(w.XCH) == 0 {
				return Unsigned{}, errors.New("offer: no XCH coins to give")
			}
			offered = append(offered, w.XCH...)
		case e.asset.IsNFT():
			for _, n := range w.NFTs {
				if n.LauncherID == e.asset.ID {
					nfts[e.asset.ID] = n
					offered = append(offered, n.Coin)
					break
				}
			}
			if _, ok := nfts[e.asset.ID]; !ok {
				return Unsigned{}, fmt.Errorf("offer: the wallet does not hold %s", e.asset)
			}
		default:
			for _, c := range w.CATs {
				if c.AssetID == e.asset.ID {
					cats[e.asset.ID] = append(cats[e.asset.ID], c)
					offered = append(offered, c.Coin)
				}
			}
			if len(cats[e.asset.ID]) == 0 {
				return Unsigned{}, fmt.Errorf("offer: no coins of %s to give", e.asset)
			}
		}
	}
	if len(offered) == 0 {
		return Unsigned{}, errors.New("offer: gives nothing")
	}
	if fee > 0 && len(w.XCH) == 0 {
		return Unsigned{}, errors.New("offer: no XCH coins for the fee")
	}
	nonce := Nonce(offered)

	// the payments asked for, and the announcements of those payments
	// and of the royalties, which every spend asserts
	var u Unsigned
	var asserts []conditions.Condition
	for _, e := range entries {
		if e.give {
			continue
		}
		p := standard.Payment{PuzzleHash: receive, Amount: e.amount}
		if !e.asset.IsXCH() {
			p.Memos = [][]byte{receive[:]}
		}
		r := Requested{Asset: e.asset, Payments: []Payment{{Nonce: nonce, Payment: p}}}
		u.Requested = append(u.Requested, r)
		asserts = append(asserts, Announcement(r.Asset, r.Payments))
	}
	for _, e := range entries {
		for _, rp := range royalties[e.asset.ID] {
			if rp.payment.Amount > 0 {
				asserts = append(asserts, Announcement(e.asset, []Payment{{Nonce: rp.launcherID, Payment: rp.payment}}))
			}
		}
	}

	settle := puzzles.SettlementPaymentsHash
	for _, e := range entries {
		if !e.give {
			continue
		}
		var spends []chia.CoinSpend
		var err error
		switch {
		case e.asset.IsNFT():
			n := nfts[e.asset.ID]
			conds := []conditions.Condition{conditions.CreateCoin(settle, n.Coin.Amount, settle[:])}
			if n.Ownership != nil {
				var ps []nft.TradePrice
				for _, p := range prices {
					if n.Ownership.Royalty.Amount(p.Amount) != 0 {
						ps = append(ps, p)
					}
				}
				conds = append(conds, nft.TransferCondition(nil, ps, nil))
			}
			var s chia.CoinSpend
			s, err = nft.Spend(n, w.Layer.Puzzle(), standard.Solution(append(conds, asserts...)...))
			spends = []chia.CoinSpend{s}
		default:
			pays := []standard.Payment{{PuzzleHash: settle, Amount: e.amount}}
			var sum uint64
			type payKey struct {
				ph     chia.Bytes32
				amount uint64
			}
			seenPay := map[payKey]bool{}
			for _, rp := range royalties[e.asset.ID] {
				if sum > math.MaxUint64-rp.payment.Amount {
					return Unsigned{}, fmt.Errorf("%w: the royalties on %s", ErrOutOfRange, e.asset)
				}
				sum += rp.payment.Amount
				key := payKey{rp.payment.PuzzleHash, rp.payment.Amount}
				if rp.payment.Amount > 0 && seenPay[key] {
					// chia pays these through further generations of
					// settlement coins
					return Unsigned{}, errors.New("offer: two royalties of the same amount to the same puzzle hash are not supported")
				}
				seenPay[key] = true
			}
			if sum > 0 {
				if sum == e.amount {
					return Unsigned{}, errors.New("offer: the royalty equals the amount given, which would make two identical coins")
				}
				pays = append(pays, standard.Payment{PuzzleHash: settle, Amount: sum})
			}
			if e.asset.IsXCH() {
				spends, err = w.Layer.Send(w.XCH, pays, fee, receive, asserts...)
			} else {
				spends, err = cat.Send(w.Layer, cats[e.asset.ID], pays, receive, asserts...)
			}
			if err == nil && sum > 0 {
				var s []chia.CoinSpend
				s, err = spendRoyalties(e.asset, spends, sum, royalties[e.asset.ID])
				spends = append(spends, s...)
			}
		}
		if err != nil {
			return Unsigned{}, err
		}
		if fee > 0 && !givesXCH {
			// the first asset given carries the fee, from XCH coins spent
			// with it
			feeSpends, err := w.Layer.Send(w.XCH, nil, fee, receive, conditions.AssertConcurrentSpend(spends[0].Coin.ID()))
			if err != nil {
				return Unsigned{}, err
			}
			spends = append(spends, feeSpends...)
			fee = 0
		}
		u.Spends = append(u.Spends, spends...)
	}
	return u, nil
}

// spendRoyalties spends the settlement coin of amount sum that spends
// create, paying the royalties.
func spendRoyalties(a Asset, spends []chia.CoinSpend, sum uint64, royalties []royaltyPayment) ([]chia.CoinSpend, error) {
	ph := a.SettlementPuzzleHash()
	for _, s := range spends {
		coins, err := chia.SpendBundle{CoinSpends: []chia.CoinSpend{s}}.Additions()
		if err != nil {
			return nil, err
		}
		for _, c := range coins {
			if c.PuzzleHash != ph || c.Amount != sum {
				continue
			}
			var payments []Payment
			for _, rp := range royalties {
				if rp.payment.Amount > 0 { // the settlement puzzle fails on 0
					payments = append(payments, Payment{Nonce: rp.launcherID, Payment: rp.payment})
				}
			}
			return spendSettlement(a, []OfferedCoin{{Asset: a, Coin: c, Parent: s}}, settlementSolution(payments))
		}
	}
	return nil, errors.New("offer: no royalty coin")
}
