package traffic

import "math/rand"

// blindExtraction returns the durations of a binary search over the characters of
// secret, seven requests each: slow when its character is above the middle.
func blindExtraction(secret string, fast, slow func() int64) []int64 {
	var out []int64
	for _, c := range []byte(secret) {
		for low, high := 0, 127; low < high; {
			mid := (low + high) / 2
			if int(c) > mid {
				out, low = append(out, slow()), mid+1
			} else {
				out, high = append(out, fast()), mid
			}
		}
	}
	return out
}

func between(r *rand.Rand, low, high int64) func() int64 {
	return func() int64 { return low + r.Int63n(high-low+1) }
}

func mixed(r *rand.Rand, slowShare float64, n int, fast, slow func() int64) []int64 {
	out := make([]int64, n)
	for i := range out {
		if out[i] = fast(); r.Float64() < slowShare {
			out[i] = slow()
		}
	}
	return out
}
