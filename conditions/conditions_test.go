package conditions

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/synthlike/go-chia/bls"
	"github.com/synthlike/go-chia/chia"
)

// testdata/vectors.json comes from chia-blockchain, through
// tools/gen_vectors.py.
type vectors struct {
	Opcodes              map[string]int `json:"opcodes"`
	PuzzleHash           chia.Bytes32   `json:"puzzle_hash"`
	CoinID               chia.Bytes32   `json:"coin_id"`
	CreateCoin           chia.Program   `json:"create_coin"`
	CreateCoinMemo       chia.Program   `json:"create_coin_memo"`
	ReserveFee           chia.Program   `json:"reserve_fee"`
	CoinAnnouncementID   chia.Bytes32   `json:"coin_announcement_id"`
	PuzzleAnnouncementID chia.Bytes32   `json:"puzzle_announcement_id"`
}

func load(t *testing.T) vectors {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpcodes(t *testing.T) {
	v := load(t)
	if len(v.Opcodes) != len(opcodeNames) {
		t.Errorf("%d opcodes, chia-blockchain has %d", len(opcodeNames), len(v.Opcodes))
	}
	for name, code := range v.Opcodes {
		if got := Opcode(code).String(); got != name {
			t.Errorf("opcode %d is %s, want %s", code, got, name)
		}
	}
}

func TestEncoding(t *testing.T) {
	v := load(t)
	ph := v.PuzzleHash
	cases := []struct {
		c    Condition
		want chia.Program
	}{
		{CreateCoin(ph, 1000), v.CreateCoin},
		{CreateCoin(ph, 1<<64-1, ph[:], []byte("note")), v.CreateCoinMemo},
		{ReserveFee(0), v.ReserveFee},
	}
	for _, c := range cases {
		if got := c.c.Program(); !got.Equal(c.want) {
			t.Errorf("%s = %s, want %s", c.c, got, c.want)
		}
	}
	if got := CoinAnnouncementID(v.CoinID, []byte("hello")); got != v.CoinAnnouncementID {
		t.Errorf("CoinAnnouncementID = %s", got)
	}
	if got := PuzzleAnnouncementID(ph, []byte("hello")); got != v.PuzzleAnnouncementID {
		t.Errorf("PuzzleAnnouncementID = %s", got)
	}
}

func TestParse(t *testing.T) {
	v := load(t)
	sk, _ := bls.SecretKeyFromBytes(append(make([]byte, 31), 7))
	pk := sk.PublicKey()
	in := []Condition{
		CreateCoin(v.PuzzleHash, 1<<64-1, v.PuzzleHash[:], []byte("note")),
		AggSigMe(pk, []byte("message")),
		ReserveFee(5),
		AssertConcurrentSpend(v.CoinID),
		Remark(chia.String("hi")),
	}
	parsed, err := Parse(Program(in...))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != len(in) {
		t.Fatalf("%d conditions, want %d", len(parsed), len(in))
	}
	for i := range in {
		if !parsed[i].Program().Equal(in[i].Program()) {
			t.Errorf("condition %d = %s, want %s", i, parsed[i], in[i])
		}
	}
	cc, ok := parsed[0].AsCreateCoin()
	if !ok || cc.PuzzleHash != v.PuzzleHash || cc.Amount != 1<<64-1 || len(cc.Memos) != 2 || string(cc.Memos[1]) != "note" {
		t.Errorf("AsCreateCoin = %+v, %v", cc, ok)
	}
	gotPK, msg, ok := parsed[1].AsAggSig()
	if !ok || !gotPK.Equal(pk) || string(msg) != "message" {
		t.Errorf("AsAggSig = %s %q %v", gotPK, msg, ok)
	}
	if fee, ok := parsed[2].AsReserveFee(); !ok || fee != 5 {
		t.Errorf("AsReserveFee = %d %v", fee, ok)
	}
	if _, ok := parsed[2].AsCreateCoin(); ok {
		t.Error("RESERVE_FEE read as CREATE_COIN")
	}
	if _, err := Parse(chia.Int(5)); err == nil {
		t.Error("an atom parsed as conditions")
	}
	odd, err := Parse(chia.List(chia.List(chia.Atom([]byte{1, 2, 3, 4, 5}))))
	if err != nil || odd[0].Opcode != Unknown {
		t.Errorf("long opcode: %v %v", odd, err)
	}
}
