package sim

import (
	"math"
	"math/big"

	"github.com/synthlike/go-clvm"

	"github.com/synthlike/go-chia/chia"
)

// internedCost is the cost of a bundle's bytes under hard fork 2
// (InternedSpendList), as chia_rs's calculate_base_cost: the spend list
// the block would hold, ((parent puzzle amount solution) ...), is
// interned, so that equal atoms and equal pairs count once, and each
// unique atom costs its length plus 2 bytes and each unique pair 3.
func internedCost(spends []chia.CoinSpend) (uint64, error) {
	a := clvm.NewLimitedAllocator(math.MaxUint32)
	list := clvm.Nil
	for _, cs := range spends {
		item := clvm.Nil
		sol, err := clvm.NodeFromBytesBackrefs(a, cs.Solution)
		if err != nil {
			return 0, err
		}
		if item, err = a.NewPair(sol, item); err != nil {
			return 0, err
		}
		amount, err := a.NewNumber(new(big.Int).SetUint64(cs.Coin.Amount))
		if err != nil {
			return 0, err
		}
		if item, err = a.NewPair(amount, item); err != nil {
			return 0, err
		}
		puz, err := clvm.NodeFromBytesBackrefs(a, cs.PuzzleReveal)
		if err != nil {
			return 0, err
		}
		if item, err = a.NewPair(puz, item); err != nil {
			return 0, err
		}
		parent, err := a.NewAtom(cs.Coin.ParentCoinInfo[:])
		if err != nil {
			return 0, err
		}
		if item, err = a.NewPair(parent, item); err != nil {
			return 0, err
		}
		if list, err = a.NewPair(item, list); err != nil {
			return 0, err
		}
	}
	root, err := a.NewPair(list, clvm.Nil)
	if err != nil {
		return 0, err
	}
	return internedVBytes(a, root) * CostPerByte, nil
}

// internedVBytes is the size chia_rs's interned_vbytes gives the tree
// at root once interned: the length of each unique atom, plus 2 for each
// unique atom and 3 for each unique pair. Atoms are equal when their
// bytes are; pairs when their interned halves are.
func internedVBytes(a *clvm.Allocator, root clvm.NodePtr) uint64 {
	interned := map[clvm.NodePtr]int{} // node to its interned id
	atoms := map[string]int{}
	pairs := map[[2]int]int{}
	var atomBytes uint64
	next := 0
	stack := []clvm.NodePtr{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, done := interned[n]; done {
			continue
		}
		first, rest, isPair := a.Pair(n)
		if !isPair {
			b := a.Atom(n)
			id, ok := atoms[string(b)]
			if !ok {
				id, next = next, next+1
				atoms[string(b)] = id
				atomBytes += uint64(len(b))
			}
			interned[n] = id
			continue
		}
		l, lok := interned[first]
		r, rok := interned[rest]
		if lok && rok {
			id, ok := pairs[[2]int{l, r}]
			if !ok {
				id, next = next, next+1
				pairs[[2]int{l, r}] = id
			}
			interned[n] = id
			continue
		}
		stack = append(stack, n)
		if !rok {
			stack = append(stack, rest)
		}
		if !lok {
			stack = append(stack, first)
		}
	}
	return atomBytes + 2*uint64(len(atoms)) + 3*uint64(len(pairs))
}
