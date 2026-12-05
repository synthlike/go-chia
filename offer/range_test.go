package offer

import (
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/puzzles"
	"github.com/synthlike/go-chia/puzzles/standard"
)

// rangeOffer is an offer whose spends create XCH settlement coins of the
// amounts offered, and that asks for XCH payments of the amounts
// requested. Its spends are not signed: only the totals matter.
func rangeOffer(offered, requested []uint64) Offer {
	layer := standard.New(bls.SecretKeyFromInt(big.NewInt(7)).PublicKey())
	var o Offer
	for i, amount := range offered {
		coin := chia.Coin{ParentCoinInfo: chia.Bytes32{byte(i + 1)}, PuzzleHash: layer.PuzzleHash(), Amount: amount}
		o.Bundle.CoinSpends = append(o.Bundle.CoinSpends,
			layer.Spend(coin, conditions.CreateCoin(puzzles.SettlementPaymentsHash, amount)))
	}
	if len(requested) > 0 {
		r := Requested{Asset: XCH}
		for i, amount := range requested {
			// distinct puzzle hashes, as FromSpendBundle rejects duplicates
			r.Payments = append(r.Payments, Payment{Payment: standard.Payment{PuzzleHash: chia.Bytes32{byte(i + 1)}, Amount: amount}})
		}
		o.Requested = []Requested{r}
	}
	return o
}

func TestRequestedAmountsRange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		payments  []uint64
		want      uint64
		wantRange bool
	}{
		{"one coin's worth", []uint64{math.MaxUint64}, math.MaxUint64, false},
		{"exactly the maximum", []uint64{math.MaxUint64 - 1, 1}, math.MaxUint64, false},
		// with wrapping arithmetic this read as asking for 1 mojo
		{"one past the maximum", []uint64{math.MaxUint64, 2}, 0, true},
	} {
		// as the offer text decodes: the payments are untrusted
		o, err := FromSpendBundle(rangeOffer([]uint64{1}, tc.payments).SpendBundle())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, err := o.RequestedAmounts()
		if tc.wantRange {
			if !errors.Is(err, ErrOutOfRange) {
				t.Errorf("%s: RequestedAmounts = %v, %v; want ErrOutOfRange", tc.name, got, err)
			}
			continue
		}
		if err != nil || got[XCH.ID] != tc.want {
			t.Errorf("%s: RequestedAmounts = %v, %v; want %d", tc.name, got, err, tc.want)
		}
	}
}

func TestOfferedRange(t *testing.T) {
	got, _, err := rangeOffer([]uint64{math.MaxUint64 - 1, 1}, nil).Offered()
	if err != nil || got[XCH.ID] != math.MaxUint64 {
		t.Errorf("at the maximum: Offered = %v, %v", got, err)
	}
	got, _, err = rangeOffer([]uint64{math.MaxUint64, 1}, nil).Offered()
	if !errors.Is(err, ErrOutOfRange) {
		t.Errorf("past the maximum: Offered = %v, %v; want ErrOutOfRange", got, err)
	}
}

func TestCompleteLeftoverRange(t *testing.T) {
	arb := chia.Bytes32{0xaa}
	// left over: MaxUint64 + 1 - 1, which one coin holds
	if _, err := rangeOffer([]uint64{math.MaxUint64, 1}, []uint64{1}).Complete(&arb); err != nil {
		t.Errorf("leftover of MaxUint64: %v", err)
	}
	// left over: MaxUint64 + 2 - 1, which Uint64() would have made 0
	_, err := rangeOffer([]uint64{math.MaxUint64, 2}, []uint64{1}).Complete(&arb)
	if !errors.Is(err, ErrOutOfRange) {
		t.Errorf("leftover past MaxUint64: %v; want ErrOutOfRange", err)
	}
}

func TestTakeRange(t *testing.T) {
	w := Wallet{Layer: standard.New(bls.SecretKeyFromInt(big.NewInt(8)).PublicKey())}
	// asks for 2^63 + 1 more than it gives: representable, so Take goes on
	// to look for the coins, which this wallet does not have
	_, err := Take(rangeOffer([]uint64{1}, []uint64{1 << 63, 2}), w, 0)
	if err == nil || errors.Is(err, ErrOutOfRange) {
		t.Errorf("asks for 2^63+1: %v; want the wallet to lack coins", err)
	}
	// asks for more than a uint64
	_, err = Take(rangeOffer([]uint64{1}, []uint64{math.MaxUint64, 2}), w, 0)
	if !errors.Is(err, ErrOutOfRange) {
		t.Errorf("asks for MaxUint64+2: %v; want ErrOutOfRange", err)
	}
	// gives more than a uint64
	_, err = Take(rangeOffer([]uint64{math.MaxUint64, 2}, nil), w, 0)
	if !errors.Is(err, ErrOutOfRange) {
		t.Errorf("gives MaxUint64+2: %v; want ErrOutOfRange", err)
	}
}

func TestRoyaltyAmountRange(t *testing.T) {
	if got, err := royaltyAmount(math.MaxUint64, 1, 10000); err != nil || got != math.MaxUint64 {
		t.Errorf("100%%: %d, %v", got, err)
	}
	// a puzzle may curry up to 65535 basis points
	if got, err := royaltyAmount(math.MaxUint64, 1, math.MaxUint16); !errors.Is(err, ErrOutOfRange) {
		t.Errorf("655.35%%: %d, %v; want ErrOutOfRange", got, err)
	}
}
