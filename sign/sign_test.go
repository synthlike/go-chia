package sign

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/conditions"
	"github.com/synthlike/go-chia/network"
)

// testdata/messages.json is chia-blockchain's make_aggsig_final_message
// for each AGG_SIG_* kind on mainnet, through tools/gen_vectors.py.
func TestFinalMessage(t *testing.T) {
	b, err := os.ReadFile("testdata/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Coin    chia.Coin         `json:"coin"`
		Message string            `json:"message"`
		Final   map[string]string `json:"final"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	msg, _ := hex.DecodeString(v.Message)
	for op, want := range v.Final {
		n, _ := strconv.Atoi(op)
		got := hex.EncodeToString(FinalMessage(conditions.Opcode(n), msg, v.Coin, network.Mainnet))
		if got != want {
			t.Errorf("%s: %s, want %s", conditions.Opcode(n), got, want)
		}
	}
	if got := FinalMessage(conditions.AggSigUnsafeOp, msg, v.Coin, network.Mainnet); string(got) != string(msg) {
		t.Errorf("AGG_SIG_UNSAFE: %x", got)
	}
}
