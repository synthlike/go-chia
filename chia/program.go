package chia

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"

	clvm "github.com/synthlike/go-clvm"
)

// Program is a CLVM value (a puzzle, a solution, or data) in CLVM's
// serialized form. Programs from ParseProgram, from JSON, and from this
// package's builders are in canonical form, without back references, so
// they can be combined by concatenation and compared with bytes.Equal.
//
// Methods that inspect a Program assume it is well formed; a Program built
// from arbitrary bytes by conversion should go through ParseProgram first.
type Program []byte

// Nil is the empty list, the atom ().
var Nil = Program{0x80}

// ParseProgram reads a serialized CLVM value, which may use back
// references, and returns it in canonical form. The value must use all of
// b.
func ParseProgram(b []byte) (Program, error) {
	end, err := skip(b, 0)
	if err == nil {
		if end != len(b) {
			return nil, fmt.Errorf("chia: %d trailing bytes after program", len(b)-end)
		}
		return Program(bytes.Clone(b)), nil
	}
	a := clvm.NewAllocator()
	n, err2 := clvm.NodeFromBytesBackrefs(a, b)
	if err2 != nil {
		return nil, fmt.Errorf("chia: bad program: %w", err2)
	}
	out, err := clvm.NodeToBytes(a, n)
	if err != nil {
		return nil, fmt.Errorf("chia: bad program: %w", err)
	}
	return Program(out), nil
}

// ProgramFromHex is ParseProgram of hex, with or without a 0x prefix.
func ProgramFromHex(s string) (Program, error) {
	b, err := decodeHex(s)
	if err != nil {
		return nil, err
	}
	return ParseProgram(b)
}

// MustProgram is ProgramFromHex for constants: it panics on bad input.
func MustProgram(s string) Program {
	p, err := ProgramFromHex(s)
	if err != nil {
		panic(err)
	}
	return p
}

// Hex is p's serialization in hex, without a prefix.
func (p Program) Hex() string { return hex.EncodeToString(p) }

// String is p in CLVM's text form, such as (q . 1), for debugging.
func (p Program) String() string {
	a := clvm.NewAllocator()
	n, err := clvm.NodeFromBytes(a, p)
	if err != nil {
		return "<bad program " + p.Hex() + ">"
	}
	return clvm.FormatSExp(a, n)
}

func (p Program) MarshalText() ([]byte, error) { return []byte("0x" + p.Hex()), nil }

func (p *Program) UnmarshalText(text []byte) error {
	v, err := ProgramFromHex(string(text))
	if err != nil {
		return err
	}
	*p = v
	return nil
}

// Equal reports whether p and q are the same value.
func (p Program) Equal(q Program) bool { return bytes.Equal(p, q) }

// Atom is an atom holding b.
func Atom(b []byte) Program {
	n := len(b)
	switch {
	case n == 0:
		return Program{0x80}
	case n == 1 && b[0] <= 0x7f:
		return Program{b[0]}
	case n < 0x40:
		return append(Program{0x80 | byte(n)}, b...)
	case n < 0x2000:
		return append(Program{0xc0 | byte(n>>8), byte(n)}, b...)
	case n < 0x100000:
		return append(Program{0xe0 | byte(n>>16), byte(n >> 8), byte(n)}, b...)
	case n < 0x8000000:
		return append(Program{0xf0 | byte(n>>24), byte(n >> 16), byte(n >> 8), byte(n)}, b...)
	}
	return append(Program{0xf8 | byte(uint64(n)>>32), byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}, b...)
}

// String is an atom holding the bytes of s.
func String(s string) Program { return Atom([]byte(s)) }

// Int is the integer n as an atom.
func Int(n int64) Program { return Atom(clvm.NumberToBytes(big.NewInt(n))) }

// Uint is the integer n as an atom.
func Uint(n uint64) Program { return Atom(clvm.NumberToBytes(new(big.Int).SetUint64(n))) }

// BigInt is the integer n as an atom. A nil n encodes as Nil (0).
func BigInt(n *big.Int) Program {
	if n == nil {
		return Nil
	}
	return Atom(clvm.NumberToBytes(n))
}

// Cons is the pair (first . rest).
func Cons(first, rest Program) Program {
	r := make(Program, 0, 1+len(first)+len(rest))
	r = append(r, 0xff)
	r = append(r, first...)
	return append(r, rest...)
}

// List is the proper list of items.
func List(items ...Program) Program {
	return ListWithTail(Nil, items...)
}

// ListWithTail is items followed by tail instead of ().
func ListWithTail(tail Program, items ...Program) Program {
	size := len(tail) + len(items)
	for _, it := range items {
		size += len(it)
	}
	r := make(Program, 0, size)
	for _, it := range items {
		r = append(r, 0xff)
		r = append(r, it...)
	}
	return append(r, tail...)
}

// Quote is (q . p): a program that returns p.
func Quote(p Program) Program { return Cons(Program{1}, p) }

// IsPair reports whether p is a pair.
func (p Program) IsPair() bool { return len(p) > 0 && p[0] == 0xff }

// IsNil reports whether p is the empty atom.
func (p Program) IsNil() bool { return len(p) == 1 && p[0] == 0x80 }

// AtomBytes returns the bytes of an atom.
func (p Program) AtomBytes() ([]byte, bool) {
	if len(p) == 0 || p.IsPair() {
		return nil, false
	}
	start, size, err := atomHeader(p, 0)
	if err != nil || start+size != len(p) {
		return nil, false
	}
	return p[start : start+size : start+size], true
}

// Pair returns the two halves of a pair.
func (p Program) Pair() (first, rest Program, ok bool) {
	if !p.IsPair() {
		return nil, nil, false
	}
	end, err := skip(p, 1)
	if err != nil || end >= len(p) {
		return nil, nil, false
	}
	return p[1:end:end], p[end:], true
}

// First is the first half of a pair, or nil if p is an atom.
func (p Program) First() Program {
	f, _, _ := p.Pair()
	return f
}

// Rest is the second half of a pair, or nil if p is an atom.
func (p Program) Rest() Program {
	_, r, _ := p.Pair()
	return r
}

// ListItems returns the items of a proper list (one ending in ()).
func (p Program) ListItems() ([]Program, bool) {
	var items []Program
	for p.IsPair() {
		f, r, ok := p.Pair()
		if !ok {
			return nil, false
		}
		items = append(items, f)
		p = r
	}
	if !p.IsNil() {
		return nil, false
	}
	return items, true
}

// AsBigInt reads an atom as a signed integer.
func (p Program) AsBigInt() (*big.Int, bool) {
	b, ok := p.AtomBytes()
	if !ok {
		return nil, false
	}
	return clvm.NumberFromBytes(b), true
}

// AsUint64 reads an atom as an integer from 0 to 2^64-1.
func (p Program) AsUint64() (uint64, bool) {
	n, ok := p.AsBigInt()
	if !ok || n.Sign() < 0 || !n.IsUint64() {
		return 0, false
	}
	return n.Uint64(), true
}

// AsBytes32 reads a 32-byte atom.
func (p Program) AsBytes32() (Bytes32, bool) {
	var r Bytes32
	b, ok := p.AtomBytes()
	if !ok || len(b) != 32 {
		return r, false
	}
	copy(r[:], b)
	return r, true
}

// TreeHash is the sha256 tree hash of p, which for a puzzle is its puzzle
// hash.
func (p Program) TreeHash() Bytes32 {
	a := clvm.NewAllocator()
	n, err := clvm.NodeFromBytes(a, p)
	if err != nil {
		panic(fmt.Sprintf("chia: TreeHash of a malformed program: %v", err))
	}
	return clvm.TreeHash(a, n)
}

// MaxBlockCost is the cost limit of a block, and the default limit for Run.
const MaxBlockCost = 11_000_000_000

// Run runs p with env as its environment (solution) and returns the
// result and its cost. maxCost 0 means MaxBlockCost.
func (p Program) Run(env Program, maxCost uint64) (Program, uint64, error) {
	return p.RunWithFlags(env, maxCost, 0)
}

// RunWithFlags is Run with the given go-clvm dialect flags, such as
// clvm.MempoolMode.
func (p Program) RunWithFlags(env Program, maxCost uint64, flags clvm.Flags) (Program, uint64, error) {
	if maxCost == 0 {
		maxCost = MaxBlockCost
	}
	a := clvm.NewAllocator()
	prog, err := clvm.NodeFromBytes(a, p)
	if err != nil {
		return nil, 0, err
	}
	e, err := clvm.NodeFromBytes(a, env)
	if err != nil {
		return nil, 0, err
	}
	r, err := clvm.RunProgram(a, clvm.NewChiaDialect(flags), prog, e, clvm.Cost(maxCost))
	if err != nil {
		return nil, 0, err
	}
	out, err := clvm.NodeToBytes(a, r.Node)
	if err != nil {
		return nil, 0, err
	}
	return Program(out), uint64(r.Cost), nil
}

var (
	opQ = Program{1}
	opA = Program{2}
	opC = Program{4}
)

// Curry binds args to the leading arguments of the puzzle p, giving
// (a (q . p) (c (q . arg1) (c (q . arg2) ... 1))).
func (p Program) Curry(args ...Program) Program {
	env := Program{1}
	for i := len(args) - 1; i >= 0; i-- {
		env = List(opC, Quote(args[i]), env)
	}
	return List(opA, Quote(p), env)
}

// Uncurry splits a curried puzzle into the puzzle and its curried
// arguments. ok is false if p is not of Curry's form.
func (p Program) Uncurry() (mod Program, args []Program, ok bool) {
	items, ok := p.ListItems()
	if !ok || len(items) != 3 || !items[0].Equal(opA) {
		return nil, nil, false
	}
	q, mod, ok := items[1].Pair()
	if !ok || !q.Equal(opQ) {
		return nil, nil, false
	}
	env := items[2]
	for !env.Equal(Program{1}) {
		e, ok := env.ListItems()
		if !ok || len(e) != 3 || !e[0].Equal(opC) {
			return nil, nil, false
		}
		q, arg, ok := e[1].Pair()
		if !ok || !q.Equal(opQ) {
			return nil, nil, false
		}
		args = append(args, arg)
		env = e[2]
	}
	return mod, args, true
}

// TreeHashAtom is the tree hash of an atom holding b.
func TreeHashAtom(b []byte) Bytes32 {
	h := sha256.New()
	h.Write([]byte{1})
	h.Write(b)
	var r Bytes32
	h.Sum(r[:0])
	return r
}

// TreeHashPair is the tree hash of a pair whose halves hash to first and
// rest.
func TreeHashPair(first, rest Bytes32) Bytes32 {
	h := sha256.New()
	h.Write([]byte{2})
	h.Write(first[:])
	h.Write(rest[:])
	var r Bytes32
	h.Sum(r[:0])
	return r
}

var (
	hashQ   = TreeHashAtom([]byte{1})
	hashA   = TreeHashAtom([]byte{2})
	hashC   = TreeHashAtom([]byte{4})
	hashOne = TreeHashAtom([]byte{1})
	hashNil = TreeHashAtom(nil)
)

// CurryTreeHash is the tree hash of a puzzle with tree hash modHash
// curried with arguments with tree hashes argHashes: Curry's result's
// TreeHash, computed without the puzzle itself.
func CurryTreeHash(modHash Bytes32, argHashes ...Bytes32) Bytes32 {
	list := func(items ...Bytes32) Bytes32 {
		r := hashNil
		for i := len(items) - 1; i >= 0; i-- {
			r = TreeHashPair(items[i], r)
		}
		return r
	}
	env := hashOne
	for i := len(argHashes) - 1; i >= 0; i-- {
		env = list(hashC, TreeHashPair(hashQ, argHashes[i]), env)
	}
	return list(hashA, TreeHashPair(hashQ, modHash), env)
}

var errBadProgram = errors.New("malformed serialized program")

// atomHeader reads the atom header at b[i], returning where the atom's
// bytes start and how many there are.
func atomHeader(b []byte, i int) (start, size int, err error) {
	if i >= len(b) {
		return 0, 0, errBadProgram
	}
	b0 := b[i]
	if b0 <= 0x7f {
		return i, 1, nil
	}
	if b0 == 0x80 {
		return i + 1, 0, nil
	}
	n := 0 // leading one bits
	for mask := byte(0x80); b0&mask != 0; mask >>= 1 {
		n++
	}
	if n > 5 {
		return 0, 0, errBadProgram
	}
	if i+n > len(b) {
		return 0, 0, errBadProgram
	}
	v := uint64(b0 & (0xff >> (n + 1)))
	for k := 1; k < n; k++ {
		v = v<<8 | uint64(b[i+k])
	}
	minLen := uint64(1)
	if n > 1 {
		minLen = uint64(1) << (6 + 7*(n-2))
	}
	start = i + n
	if v < minLen || v > uint64(len(b)-start) {
		return 0, 0, errBadProgram
	}
	if v == 1 && b[start] < 0x80 {
		return 0, 0, errBadProgram
	}
	return start, int(v), nil
}

// skip returns the index just after the value starting at b[i].
func skip(b []byte, i int) (int, error) {
	for pending := 1; pending > 0; pending-- {
		for {
			if i >= len(b) {
				return 0, errBadProgram
			}
			if b[i] != 0xff {
				break
			}
			i++
			pending++
		}
		start, size, err := atomHeader(b, i)
		if err != nil {
			return 0, err
		}
		i = start + size
	}
	return i, nil
}
