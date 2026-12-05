package sim

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/network"
)

// testdata/validate.json.gz holds random spend bundles of the puzzle 1,
// whose solutions are condition lists, valid and broken, with chia_rs's
// verdict on each: an error code or the conditions it validated.
// tools/gen_vectors.py writes it with chia_rs's validate_clvm_and_signature,
// once with the mempool's flags and once with consensus flags alone.
type corpus struct {
	Height  uint32 `json:"height"`
	MaxCost uint64 `json:"max_cost"`
	Corpora []struct {
		Name  string `json:"name"`
		Flags uint32 `json:"flags"`
		Cases []struct {
			Bundle string          `json:"bundle"`
			Error  int             `json:"error"`
			Result json.RawMessage `json:"result"`
		} `json:"cases"`
	} `json:"corpora"`
}

type result struct {
	Cost                  uint64  `json:"cost"`
	ExecutionCost         uint64  `json:"execution_cost"`
	ConditionCost         uint64  `json:"condition_cost"`
	ReserveFee            uint64  `json:"reserve_fee"`
	RemovalAmount         string  `json:"removal_amount"`
	AdditionAmount        string  `json:"addition_amount"`
	HeightAbsolute        uint32  `json:"height_absolute"`
	SecondsAbsolute       uint64  `json:"seconds_absolute"`
	BeforeHeightAbsolute  *uint32 `json:"before_height_absolute"`
	BeforeSecondsAbsolute *uint64 `json:"before_seconds_absolute"`
	Spends                []struct {
		CoinID                string   `json:"coin_id"`
		HeightRelative        *uint32  `json:"height_relative"`
		SecondsRelative       *uint64  `json:"seconds_relative"`
		BeforeHeightRelative  *uint32  `json:"before_height_relative"`
		BeforeSecondsRelative *uint64  `json:"before_seconds_relative"`
		BirthHeight           *uint32  `json:"birth_height"`
		BirthSeconds          *uint64  `json:"birth_seconds"`
		ExecutionCost         uint64   `json:"execution_cost"`
		ConditionCost         uint64   `json:"condition_cost"`
		CreateCoin            [][3]any `json:"create_coin"`
	} `json:"spends"`
}

func ptr[T any](p *T) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprint(*p)
}

// summary renders conditions the way both sides can be compared.
func summary(b *BundleConditions) string {
	s := fmt.Sprintf("cost=%d exec=%d cond=%d fee=%d rem=%s add=%s h=%d s=%d bh=%s bs=%s\n",
		b.Cost, b.ExecutionCost, b.ConditionCost, b.ReserveFee, b.RemovalAmount, b.AdditionAmount,
		b.HeightAbsolute, b.SecondsAbsolute, ptr(b.BeforeHeightAbsolute), ptr(b.BeforeSecondsAbsolute))
	for _, sp := range b.Spends {
		var cc []string
		for _, c := range sp.CreateCoin {
			hint := "none"
			if c.Hint != nil {
				hint = hex.EncodeToString(c.Hint)
			}
			cc = append(cc, fmt.Sprintf("%s/%d/%s", c.PuzzleHash, c.Amount, hint))
		}
		sort.Strings(cc)
		s += fmt.Sprintf("  %s hr=%s sr=%s bhr=%s bsr=%s bh=%s bs=%s exec=%d cond=%d %v\n", sp.CoinID,
			ptr(sp.HeightRelative), ptr(sp.SecondsRelative), ptr(sp.BeforeHeightRelative), ptr(sp.BeforeSecondsRelative),
			ptr(sp.BirthHeight), ptr(sp.BirthSeconds), sp.ExecutionCost, sp.ConditionCost, cc)
	}
	return s
}

func (r result) summary() string {
	s := fmt.Sprintf("cost=%d exec=%d cond=%d fee=%d rem=%s add=%s h=%d s=%d bh=%s bs=%s\n",
		r.Cost, r.ExecutionCost, r.ConditionCost, r.ReserveFee, r.RemovalAmount, r.AdditionAmount,
		r.HeightAbsolute, r.SecondsAbsolute, ptr(r.BeforeHeightAbsolute), ptr(r.BeforeSecondsAbsolute))
	for _, sp := range r.Spends {
		var cc []string
		for _, c := range sp.CreateCoin {
			hint := "none"
			if c[2] != nil {
				hint = c[2].(string)
			}
			cc = append(cc, fmt.Sprintf("%s/%s/%s", c[0], c[1].(json.Number), hint))
		}
		sort.Strings(cc)
		s += fmt.Sprintf("  %s hr=%s sr=%s bhr=%s bsr=%s bh=%s bs=%s exec=%d cond=%d %v\n", sp.CoinID,
			ptr(sp.HeightRelative), ptr(sp.SecondsRelative), ptr(sp.BeforeHeightRelative), ptr(sp.BeforeSecondsRelative),
			ptr(sp.BirthHeight), ptr(sp.BirthSeconds), sp.ExecutionCost, sp.ConditionCost, cc)
	}
	return s
}

func TestValidateAgainstChiaRS(t *testing.T) {
	f, err := os.Open("testdata/validate.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var c corpus
	if err := json.NewDecoder(z).Decode(&c); err != nil {
		t.Fatal(err)
	}
	modes := map[string]Flags{"mempool": MainnetForks.Flags(c.Height) | MempoolMode, "consensus": MainnetForks.Flags(c.Height)}
	for _, cp := range c.Corpora {
		t.Run(cp.Name, func(t *testing.T) {
			flags := modes[cp.Name]
			if uint32(flags) != cp.Flags {
				t.Fatalf("flags %#x, chia_rs used %#x", uint32(flags), cp.Flags)
			}
			failures := 0
			for i, tc := range cp.Cases {
				raw, _ := hex.DecodeString(tc.Bundle)
				sb, err := chia.SpendBundleFromBytes(raw)
				if err != nil {
					t.Fatalf("case %d: %v", i, err)
				}
				got, err := Validate(sb, c.MaxCost, flags, network.Mainnet)
				var msg string
				switch {
				case tc.Error != 0 && err == nil:
					msg = fmt.Sprintf("accepted; chia_rs rejects with %s", Code(tc.Error))
				case tc.Error != 0 && ErrorCode(err) != Code(tc.Error):
					msg = fmt.Sprintf("%v; chia_rs rejects with %s", err, Code(tc.Error))
				case tc.Error == 0 && err != nil:
					msg = fmt.Sprintf("%v; chia_rs accepts", err)
				case tc.Error == 0:
					var want result
					d := json.NewDecoder(bytes.NewReader(tc.Result))
					d.UseNumber()
					if err := d.Decode(&want); err != nil {
						t.Fatal(err)
					}
					if g, w := summary(got), want.summary(); g != w {
						msg = fmt.Sprintf("conditions differ:\n got %s want %s", g, w)
					}
				}
				if msg != "" {
					failures++
					if failures <= 15 {
						t.Errorf("case %d: %s", i, msg)
					}
				}
			}
			if failures > 0 {
				t.Errorf("%d of %d cases differ", failures, len(cp.Cases))
			}
		})
	}
}
