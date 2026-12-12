package sign

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"strconv"
	"testing"

	"github.com/synthlike/go-chia/bls"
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

func TestPuzzleHashMismatchRejected(t *testing.T) {
	// Puzzle (q . ()) does not match Coin.PuzzleHash.
	puz := chia.Cons(chia.Int(1), chia.Nil)
	cs := chia.CoinSpend{
		Coin:         chia.Coin{ParentCoinInfo: chia.Bytes32{1}, PuzzleHash: chia.Bytes32{2}, Amount: 1},
		PuzzleReveal: puz,
		Solution:     chia.Nil,
	}
	if _, err := RequiredSignatures([]chia.CoinSpend{cs}, network.Mainnet); err == nil {
		t.Error("RequiredSignatures accepted mismatched puzzle reveal")
	}
	sb := chia.SpendBundle{CoinSpends: []chia.CoinSpend{cs}}
	if err := Verify(sb, network.Mainnet); err == nil {
		t.Error("Verify accepted mismatched puzzle reveal")
	}
}

func TestKeySignerZeroValueAndCancel(t *testing.T) {
	var ks KeySigner
	sk := bls.SecretKeyFromInt(big.NewInt(7))
	ks.Add(sk)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ks.Sign(ctx, []Required{{PublicKey: sk.PublicKey(), Message: []byte("hi")}}); err == nil {
		t.Error("Sign ignored cancelled context")
	}
}
