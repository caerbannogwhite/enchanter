package series

import "math"

// intMod returns the remainder of a divided by b, which has the sign of a. It is NaN when
// b is 0. With floats it would be wrong for numbers above 2^53.
func intMod(a, b int64) float64 {
	if b == 0 {
		return math.NaN()
	}
	return float64(a % b)
}

// intPow returns base to the power of exp, without the digits after the point. It is the
// smallest int64 when the result does not fit in an int64.
func intPow(base, exp int64) int64 {
	switch {
	case exp == 0 || base == 1:
		return 1
	case base == -1:
		return 1 - 2*(exp&1)
	case base == 0 && exp < 0:
		return math.MinInt64
	case base == 0 || exp < 0:
		return 0
	}

	// The result is the product of base^1, base^2, base^4 and so on, one for each bit
	// that is set in exp.
	const maxRoot = 3037000499 // the largest number with a square that fits
	result := int64(1)
	for {
		if exp&1 == 1 {
			product := result * base
			if product/base != result {
				return math.MinInt64
			}
			result = product
		}
		if exp >>= 1; exp == 0 {
			return result
		}
		if base > maxRoot || base < -maxRoot {
			return math.MinInt64
		}
		base *= base
	}
}
