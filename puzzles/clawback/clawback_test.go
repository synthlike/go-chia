package clawback

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/puzzles/standard"
)

type spendJSON struct {
	Puzzle   chia.Program `json:"puzzle"`
	Solution chia.Program `json:"solution"`
}

// testdata/sdk.json comes from chia-wallet-sdk's ClawbackV2, the
// reference implementation of CHIP-0044, through tools/clawback-vectors:
// the hashes of clawbacks and the puzzle and solution of each spend path,
// with standard puzzles of two keys (used as synthetic keys) as sender
// and receiver.
func TestSDK(t *testing.T) {
	var v struct {
		SenderSK   string       `json:"sender_sk"`
		ReceiverSK string       `json:"receiver_sk"`
		SenderPH   chia.Bytes32 `json:"sender_puzzle_hash"`
		ReceiverPH chia.Bytes32 `json:"receiver_puzzle_hash"`
		Cases      []struct {
			Seconds      uint64       `json:"seconds"`
			Amount       uint64       `json:"amount"`
			Hinted       bool         `json:"hinted"`
			PuzzleHash   chia.Bytes32 `json:"puzzle_hash"`
			MerkleRoot   chia.Bytes32 `json:"merkle_root"`
			SenderPath   chia.Bytes32 `json:"sender_path_hash"`
			ReceiverPath chia.Bytes32 `json:"receiver_path_hash"`
			PushPath     chia.Bytes32 `json:"push_through_path_hash"`
			Memos        chia.Program `json:"memos"`
			Recover      spendJSON    `json:"recover"`
			Force        spendJSON    `json:"force"`
			Finish       spendJSON    `json:"finish"`
			PushThrough  spendJSON    `json:"push_through"`
		} `json:"cases"`
	}
	b, err := os.ReadFile("testdata/sdk.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	layer := func(h string) standard.Layer {
		kb, _ := hex.DecodeString(h)
		sk, err := bls.SecretKeyFromBytes(kb)
		if err != nil {
			t.Fatal(err)
		}
		return standard.FromSyntheticKey(sk.PublicKey())
	}
	sender, receiver := layer(v.SenderSK), layer(v.ReceiverSK)
	if sender.PuzzleHash() != v.SenderPH || receiver.PuzzleHash() != v.ReceiverPH {
		t.Fatal("the keys' puzzle hashes differ")
	}
	if len(v.Cases) == 0 {
		t.Fatal("no cases")
	}
	same := func(name string, got Spend, err error, want spendJSON) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !got.Puzzle.Equal(want.Puzzle) || !got.Solution.Equal(want.Solution) {
			t.Errorf("%s spend differs from the SDK's:\n%s\n%s", name, got.Solution, want.Solution)
		}
	}
	for _, tc := range v.Cases {
		c := Clawback{Sender: v.SenderPH, Receiver: v.ReceiverPH, Seconds: tc.Seconds, Amount: tc.Amount, Hinted: tc.Hinted}
		tr := c.tree()
		if tr.root != tc.MerkleRoot || pathHash(c.senderCondition(), c.Sender) != tc.SenderPath ||
			pathHash(c.receiverCondition(), c.Receiver) != tc.ReceiverPath || c.pushThrough().TreeHash() != tc.PushPath {
			t.Fatalf("%+v: tree differs from the SDK's", tc)
		}
		if c.PuzzleHash() != tc.PuzzleHash || c.Puzzle().TreeHash() != tc.PuzzleHash {
			t.Fatalf("%+v: puzzle hash differs from the SDK's", tc)
		}
		if !c.Memos().Equal(tc.Memos) {
			t.Errorf("memos %s, SDK %s", c.Memos(), tc.Memos)
		}
		got, ok := FromMemos(tc.Memos, tc.PuzzleHash, tc.Amount)
		if !ok || got != c {
			t.Errorf("FromMemos = %+v, %v", got, ok)
		}
		s, err := c.Recover(sender)
		same("recover", s, err, tc.Recover)
		s, err = c.Force(sender)
		same("force", s, err, tc.Force)
		s, err = c.Finish(receiver)
		same("finish", s, err, tc.Finish)
		same("push through", c.PushThrough(), nil, tc.PushThrough)

		// a party's path needs that party's puzzle
		if _, err := c.Recover(receiver); err == nil {
			t.Error("recovered with the receiver's puzzle")
		}
	}
}

// The merkle tree of more leaves than a clawback has, checked by running
// p2_1_of_n with each proof.
func TestMerkleTree(t *testing.T) {
	for n := 1; n <= 7; n++ {
		var leaves []chia.Bytes32
		var puzzles []chia.Program
		for i := range n {
			p := chia.Quote(chia.List(chia.List(chia.Int(1), chia.Int(int64(i)))))
			puzzles = append(puzzles, p)
			leaves = append(leaves, p.TreeHash())
		}
		tr := newMerkleTree(leaves)
		puzzle := Clawback{}.Puzzle() // only its module matters
		mod, _, _ := puzzle.Uncurry()
		p2 := mod.Curry(chia.Atom(tr.root[:]))
		for i, leaf := range leaves {
			proof, ok := tr.proof(leaf)
			if !ok {
				t.Fatalf("n=%d: no proof for leaf %d", n, i)
			}
			out, _, err := p2.Run(chia.List(proof, puzzles[i], chia.Nil), 1_000_000)
			if err != nil || !out.Equal(chia.List(chia.List(chia.Int(1), chia.Int(int64(i))))) {
				t.Fatalf("n=%d leaf %d: %s, %v", n, i, out, err)
			}
			if _, _, err := p2.Run(chia.List(proof, puzzles[(i+1)%n], chia.Nil), 1_000_000); n > 1 && err == nil {
				t.Fatalf("n=%d: leaf %d's proof accepted another puzzle", n, i)
			}
		}
	}
}
