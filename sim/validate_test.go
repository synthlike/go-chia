package sim

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	var c corpus
	readTestdata(t, "validate.json.gz", &c)
	compareCorpora(t, c, map[string]Flags{
		"mempool":   MainnetForks.Flags(c.Height) | MempoolMode,
		"consensus": MainnetForks.Flags(c.Height),
	})
}

// testdata/hardfork2.json.gz holds chia_rs's verdicts under hard fork
// 2's rules, at testnet11's hard fork 2 height: on validate.json.gz's
// bundles, and on spends seen on mainnet, without their signatures.
// tools/hf2-vectors writes it. The flags must match chia_rs's exactly.
func TestValidateHardFork2AgainstChiaRS(t *testing.T) {
	var c corpus
	readTestdata(t, "hardfork2.json.gz", &c)
	forks := Forks{HardFork2: 5_086_000, SoftFork8: 3_755_000, SoftFork9: 3_924_000}
	if forks.Flags(c.Height)&InternedSpendList == 0 {
		t.Fatalf("height %d is before hard fork 2", c.Height)
	}
	compareCorpora(t, c, map[string]Flags{
		"mempool":   forks.Flags(c.Height) | MempoolMode,
		"consensus": forks.Flags(c.Height),
		"real":      forks.Flags(c.Height) | MempoolMode | DontValidateSignature,
	})
}

// compareCorpora validates each case of c with the flags of its corpus
// and compares the verdict with chia_rs's.
func compareCorpora(t *testing.T, c corpus, modes map[string]Flags) {
	t.Helper()
	for _, cp := range c.Corpora {
		t.Run(cp.Name, func(t *testing.T) {
			flags, ok := modes[cp.Name]
			if !ok {
				t.Fatalf("no flags for corpus %q", cp.Name)
			}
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
