package utils

import "math"

// FloatKey returns a number that identifies a float, for use as the key of a map.
// 0 and -0 have the same key, and so do all NaNs.
//
// A float64 does not work as the key of a map: a NaN is never equal to itself.
func FloatKey(v float64) uint64 {
	switch {
	case v == 0:
		return 0
	case math.IsNaN(v):
		return math.Float64bits(math.NaN())
	}
	return math.Float64bits(v)
}
