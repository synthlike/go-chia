package wallet

import (
	"context"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/rpc"
)

// CoinSource is where Discover looks for coins: an *rpc.Client, for a
// full node or the simulator's handler.
type CoinSource interface {
	CoinRecordsByPuzzleHashes(ctx context.Context, phs []chia.Bytes32, q rpc.CoinQuery) ([]rpc.CoinRecord, error)
	CoinRecordsByHint(ctx context.Context, hint chia.Bytes32, q rpc.CoinQuery) ([]rpc.CoinRecord, error)
}

// Discover finds how many of the wallet's indices are in use, as a wallet
// restored from a mnemonic must: an index is in use if a coin, spent or
// not, has the puzzle hash of its unhardened or hardened key, or is
// hinted with it, as the CATs, NFTs and DIDs a wallet holds are. It
// checks indices in batches and stops after gap unused indices in a row,
// and returns the number of indices up to the last one in use (0 for an
// unused wallet). The keys are derived to at least that plus gap.
//
// Hints are looked up one puzzle hash at a time, so a batch costs a
// request per puzzle hash; a gap of 100, chia's usual, is a few hundred
// requests for a new wallet.
func Discover(ctx context.Context, src CoinSource, k *Keys, gap uint32) (uint32, error) {
	if gap == 0 {
		gap = 1
	}
	var used, next uint32
	q := rpc.CoinQuery{IncludeSpent: true}
	for next < used+gap {
		end := used + gap
		k.Derive(end)
		var phs []chia.Bytes32
		for i := next; i < end; i++ {
			phs = append(phs, k.Key(i).PuzzleHash)
			if h, ok := k.Hardened(i); ok {
				phs = append(phs, h.PuzzleHash)
			}
		}
		mark := func(ph chia.Bytes32) {
			if key, ok := k.Lookup(ph); ok && key.Index+1 > used {
				used = key.Index + 1
			}
		}
		records, err := src.CoinRecordsByPuzzleHashes(ctx, phs, q)
		if err != nil {
			return 0, err
		}
		for _, r := range records {
			mark(r.Coin.PuzzleHash)
		}
		for i := len(phs) - 1; i >= 0; i-- {
			ph := phs[i]
			if key, ok := k.Lookup(ph); ok && key.Index+1 <= used {
				continue
			}
			records, err := src.CoinRecordsByHint(ctx, ph, q)
			if err != nil {
				return 0, err
			}
			if len(records) > 0 {
				mark(ph)
			}
		}
		next = end
	}
	k.Derive(used + gap)
	return used, nil
}
