package chia

import (
	"encoding/json"
	"os"
	"testing"

	clvm "github.com/synthlike/go-clvm"
)

// testdata/vectors.json was generated with chia-blockchain (see the
// repository's tools/gen_vectors.py).
type vectors struct {
	Coins []struct {
		Parent     Bytes32 `json:"parent"`
		PuzzleHash Bytes32 `json:"puzzle_hash"`
		Amount     uint64  `json:"amount"`
		ID         Bytes32 `json:"id"`
	} `json:"coins"`
	Programs []struct {
		Hex      Program `json:"hex"`
		TreeHash Bytes32 `json:"tree_hash"`
	} `json:"programs"`
	Curry struct {
		Mod      Program   `json:"mod"`
		Args     []Program `json:"args"`
		Curried  Program   `json:"curried"`
		TreeHash Bytes32   `json:"tree_hash"`
	} `json:"curry"`
}

func loadVectors(t *testing.T) vectors {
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

func TestCoinID(t *testing.T) {
	for _, c := range loadVectors(t).Coins {
		coin := Coin{c.Parent, c.PuzzleHash, c.Amount}
		if got := coin.ID(); got != c.ID {
			t.Errorf("amount %d: ID %s, want %s", c.Amount, got, c.ID)
		}
	}
}

func TestTreeHash(t *testing.T) {
	for _, p := range loadVectors(t).Programs {
		if got := p.Hex.TreeHash(); got != p.TreeHash {
			t.Errorf("%s: tree hash %s, want %s", p.Hex, got, p.TreeHash)
		}
	}
}

func TestCurry(t *testing.T) {
	c := loadVectors(t).Curry
	curried := c.Mod.Curry(c.Args...)
	if !curried.Equal(c.Curried) {
		t.Fatalf("Curry = %s\nwant %s", curried.Hex(), c.Curried.Hex())
	}
	if got := curried.TreeHash(); got != c.TreeHash {
		t.Errorf("tree hash %s, want %s", got, c.TreeHash)
	}
	hashes := make([]Bytes32, len(c.Args))
	for i, a := range c.Args {
		hashes[i] = a.TreeHash()
	}
	if got := CurryTreeHash(c.Mod.TreeHash(), hashes...); got != c.TreeHash {
		t.Errorf("CurryTreeHash %s, want %s", got, c.TreeHash)
	}
	mod, args, ok := curried.Uncurry()
	if !ok || !mod.Equal(c.Mod) || len(args) != len(c.Args) {
		t.Fatalf("Uncurry: ok=%v, %d args", ok, len(args))
	}
	for i := range args {
		if !args[i].Equal(c.Args[i]) {
			t.Errorf("arg %d = %s, want %s", i, args[i], c.Args[i])
		}
	}
	// compiled Chialisp has Curry's shape itself, so test a list
	if _, _, ok := List(Int(1), Int(2), Int(3)).Uncurry(); ok {
		t.Error("Uncurry accepted (1 2 3)")
	}
}

// TestAtomEncoding checks Atom against go-clvm's serializer for every
// length class.
func TestAtomEncoding(t *testing.T) {
	for _, n := range []int{0, 1, 2, 63, 64, 0x1fff, 0x2000, 0xfffff, 0x100000} {
		for _, first := range []byte{0x00, 0x7f, 0x80, 0xff} {
			b := make([]byte, n)
			if n > 0 {
				b[0] = first
			}
			a := clvm.NewAllocator()
			node, err := a.NewAtom(b)
			if err != nil {
				t.Fatal(err)
			}
			want, err := clvm.NodeToBytes(a, node)
			if err != nil {
				t.Fatal(err)
			}
			got := Atom(b)
			if !got.Equal(Program(want)) {
				t.Fatalf("Atom(%d bytes, first %#x) = %x..., want %x...", n, first, got[:min(8, len(got))], want[:min(8, len(want))])
			}
			if ab, ok := got.AtomBytes(); !ok || len(ab) != n {
				t.Errorf("AtomBytes of %d-byte atom: %d, %v", n, len(ab), ok)
			}
		}
	}
}

func TestBuildAndInspect(t *testing.T) {
	p := List(Int(1), String("two"), Cons(Uint(3), Nil), BigIntFromString(t, "-123456789012345678901234567890"))
	items, ok := p.ListItems()
	if !ok || len(items) != 4 {
		t.Fatalf("ListItems: %v %d", ok, len(items))
	}
	if n, ok := items[0].AsUint64(); !ok || n != 1 {
		t.Errorf("item 0 = %v", n)
	}
	if b, _ := items[1].AtomBytes(); string(b) != "two" {
		t.Errorf("item 1 = %q", b)
	}
	if f, r, ok := items[2].Pair(); !ok || !f.Equal(Uint(3)) || !r.IsNil() {
		t.Errorf("item 2 = %s", items[2])
	}
	if n, ok := items[3].AsBigInt(); !ok || n.String() != "-123456789012345678901234567890" {
		t.Errorf("item 3 = %v", n)
	}
	if _, ok := items[3].AsUint64(); ok {
		t.Error("negative number read as uint64")
	}
	res, cost, err := List(Program{16}, Program{2}, Program{5}).Run(List(Int(40), Int(2)), 0)
	if err != nil || !res.Equal(Int(42)) || cost == 0 {
		t.Errorf("Run = %s, %d, %v", res, cost, err)
	}
}

func BigIntFromString(t *testing.T, s string) Program {
	a := clvm.NewAllocator()
	n, err := clvm.ParseSExp(a, s)
	if err != nil {
		t.Fatal(err)
	}
	return BigInt(a.Number(n))
}

func TestParseProgram(t *testing.T) {
	// a list of two equal items, serialized with a back reference
	a := clvm.NewAllocator()
	big := make([]byte, 100)
	item, _ := a.NewAtom(big)
	l, _ := a.NewPair(item, clvm.Nil)
	l, _ = a.NewPair(item, l)
	backrefs, err := clvm.NodeToBytesBackrefs(a, l)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := clvm.NodeToBytes(a, l)
	if len(backrefs) >= len(plain) {
		t.Fatalf("no back reference used (%d >= %d bytes)", len(backrefs), len(plain))
	}
	p, err := ParseProgram(backrefs)
	if err != nil || !p.Equal(Program(plain)) {
		t.Errorf("ParseProgram(backrefs) = %x, %v", p, err)
	}
	if _, err := ParseProgram(append(plain, 0x80)); err == nil {
		t.Error("trailing bytes accepted")
	}
	if _, err := ParseProgram([]byte{0xff, 0x01}); err == nil {
		t.Error("truncated program accepted")
	}
	var j struct{ P Program }
	if err := json.Unmarshal([]byte(`{"P":"0xff0180"}`), &j); err != nil || !j.P.Equal(List(Program{1})) {
		t.Errorf("JSON: %s %v", j.P, err)
	}
	out, _ := json.Marshal(j)
	if string(out) != `{"P":"0xff0180"}` {
		t.Errorf("JSON out = %s", out)
	}
	// Non-canonical atoms must be rejected so TreeHash never panics.
	for _, bad := range [][]byte{{0x81, 0x05}, {0x81, 0x00}, {0xc0, 0x00}, {0xc0, 0x01, 0x80}} {
		if _, err := ParseProgram(bad); err == nil {
			t.Errorf("ParseProgram accepted non-canonical %x", bad)
		}
	}
	if !BigInt(nil).IsNil() {
		t.Error("BigInt(nil) != Nil")
	}
	if _, ok := (Program{0x01, 0x02}).AtomBytes(); ok {
		t.Error("AtomBytes accepted trailing byte")
	}
	if _, _, ok := (Program{0xff, 0x01}).Pair(); ok {
		t.Error("Pair accepted truncated pair")
	}
}
