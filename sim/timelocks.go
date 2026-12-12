package sim

import (
	"math"

	"github.com/synthlike/go-chia/chia"
	"github.com/synthlike/go-chia/rpc"
)

// CheckTimeLocks checks a bundle's time locks and birth assertions against
// the coin records of its removals, for a block after the one at
// prevHeight with timestamp, as chia_rs's check_time_locks. Relative locks
// wrap around before hard fork 2 and saturate after it (nowrap).
func CheckTimeLocks(records map[chia.Bytes32]rpc.CoinRecord, b *BundleConditions, prevHeight uint32, timestamp uint64, nowrap bool) error {
	if prevHeight < b.HeightAbsolute {
		return fail(AssertHeightAbsoluteFailed)
	}
	if timestamp < b.SecondsAbsolute {
		return fail(AssertSecondsAbsoluteFailed)
	}
	if b.BeforeHeightAbsolute != nil && prevHeight >= *b.BeforeHeightAbsolute {
		return fail(AssertBeforeHeightAbsoluteFailed)
	}
	if b.BeforeSecondsAbsolute != nil && timestamp >= *b.BeforeSecondsAbsolute {
		return fail(AssertBeforeSecondsAbsoluteFailed)
	}
	for _, s := range b.Spends {
		r, ok := records[s.CoinID]
		if !ok {
			return fail(InvalidCoinId)
		}
		if s.BirthHeight != nil && *s.BirthHeight != r.ConfirmedBlockIndex {
			return fail(AssertMyBirthHeightFailed)
		}
		if s.BirthSeconds != nil && *s.BirthSeconds != r.Timestamp {
			return fail(AssertMyBirthSecondsFailed)
		}
		if s.HeightRelative != nil && prevHeight < add32(r.ConfirmedBlockIndex, *s.HeightRelative, nowrap) {
			return fail(AssertHeightRelativeFailed)
		}
		if s.SecondsRelative != nil && timestamp < add64(r.Timestamp, *s.SecondsRelative, nowrap) {
			return fail(AssertSecondsRelativeFailed)
		}
		if s.BeforeHeightRelative != nil && prevHeight >= add32(r.ConfirmedBlockIndex, *s.BeforeHeightRelative, nowrap) {
			return fail(AssertBeforeHeightRelativeFailed)
		}
		if s.BeforeSecondsRelative != nil && timestamp >= add64(r.Timestamp, *s.BeforeSecondsRelative, nowrap) {
			return fail(AssertBeforeSecondsRelativeFailed)
		}
	}
	return nil
}

func add32(a, b uint32, nowrap bool) uint32 {
	if nowrap && a > math.MaxUint32-b {
		return math.MaxUint32
	}
	return a + b
}

func add64(a, b uint64, nowrap bool) uint64 {
	if nowrap && a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}
