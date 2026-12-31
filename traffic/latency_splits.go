package traffic

import "slices"

const (
	latencyOracleWarmup = 12  // durations needed before two speeds can be told apart
	latencyOracleMinGap = 250 // ms between the two speeds
)

// latencySplits returns the durations that part two speeds, by the rule of the
// two-speed timing anomaly: each speed holds at least a twelfth of the
// durations (three at least), the gap between them is wider than either of
// them by half, and the extreme eighth of each is left out of its width so
// that one timeout does not hide the oracle.
func latencySplits(durations []int64) []int64 {
	n := len(durations)
	if n < latencyOracleWarmup {
		return nil
	}
	sorted := slices.Clone(durations)
	slices.Sort(sorted)
	least := max(3, n/12)
	var middles []int64
	for i := least; i <= n-least; i++ {
		if sorted[i]-sorted[i-1] < latencyOracleMinGap {
			continue
		}
		fastWidth, fastEnd := latencyWidth(sorted[:i])
		slowWidth, slowEnd := latencyWidth(sorted[i:])
		if gap := slowEnd - slowWidth - fastEnd; 2*gap < 3*max(fastWidth, slowWidth) {
			continue
		}
		middles = append(middles, (sorted[i-1]+sorted[i])/2)
	}
	return middles
}

// latencyWidth returns how wide the sorted durations of one speed spread and where
// they end, without the extreme eighth on each side.
func latencyWidth(speed []int64) (width, end int64) {
	cut := len(speed) / 8
	end = speed[len(speed)-1-cut]
	return end - speed[cut], end
}
