package network

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/conditions"
)

// testdata/mainnet.json is chia-blockchain's DEFAULT_CONSTANTS, through
// tools/gen_vectors.py.
func TestAggSigAdditionalData(t *testing.T) {
	b, err := os.ReadFile("testdata/mainnet.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	ops := map[string]conditions.Opcode{
		"ME": conditions.AggSigMeOp, "PARENT": conditions.AggSigParentOp, "PUZZLE": conditions.AggSigPuzzleOp,
		"AMOUNT": conditions.AggSigAmountOp, "PUZZLE_AMOUNT": conditions.AggSigPuzzleAmountOp,
		"PARENT_AMOUNT": conditions.AggSigParentAmountOp, "PARENT_PUZZLE": conditions.AggSigParentPuzzleOp,
	}
	for name, op := range ops {
		if got := hex.EncodeToString(Mainnet.AggSigAdditionalData(op)); got != want[name] {
			t.Errorf("AGG_SIG_%s: %s, want %s", name, got, want[name])
		}
	}
	if Mainnet.AggSigAdditionalData(conditions.AggSigUnsafeOp) != nil {
		t.Error("AGG_SIG_UNSAFE has additional data")
	}
}
