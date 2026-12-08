package series

import (
	"math"
	"math/big"
	"testing"
)

// wholeNumbers returns the series of every type that can hold the number.
func wholeNumbers(v int64) map[string]Series {
	res := map[string]Series{"Int64s": NewSeriesInt64([]int64{v}, nil, true, ctx)}
	if int64(int(v)) == v {
		res["Ints"] = NewSeriesInt([]int{int(v)}, nil, true, ctx)
	}
	if v == 0 || v == 1 {
		res["Bools"] = NewSeriesBool([]bool{v == 1}, nil, true, ctx)
	}
	return res
}

var wholeNumberCases = []int64{
	0, 1, -1, 2, -2, 3, -3, 7, -7, 10, 1000, 2097151, 2097152, 3037000499, 3037000500, -3037000500, 1 << 32, 1<<53 + 1, -1<<53 - 1,
	1234567890123456789, math.MaxInt64, math.MinInt64 + 1, math.MinInt64,
}

// The remainder of two whole numbers is exact. It was computed with floats, which do not
// have every number above 2^53: 1234567890123456789 mod 10 was 8.
func Test_WholeNumbers_Mod(t *testing.T) {
	for _, a := range wholeNumberCases {
		for _, b := range wholeNumberCases {
			want := math.NaN()
			if b != 0 {
				want, _ = new(big.Float).SetInt(new(big.Int).Rem(big.NewInt(a), big.NewInt(b))).Float64()
			}
			for nameA, seriesA := range wholeNumbers(a) {
				for nameB, seriesB := range wholeNumbers(b) {
					got, ok := seriesA.Mod(seriesB).Get(0).(float64)
					if !ok || got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
						t.Errorf("%d mod %d (%s, %s): expected %v, got %v", a, b, nameA, nameB, want, got)
					}
				}
			}
		}
	}
}

// The power of two whole numbers is exact when it fits in an int64. It was computed with
// floats, so x to the power of 1 was not always x. Without an int64 for the result, it
// depended on the processor.
func Test_WholeNumbers_Exp(t *testing.T) {
	exponents := []int64{math.MinInt64, -64, -3, -2, -1, math.MaxInt64 - 1, math.MaxInt64}
	for exp := int64(0); exp < 70; exp++ {
		exponents = append(exponents, exp)
	}

	for _, base := range wholeNumberCases {
		for _, exp := range exponents {
			var want int64
			switch isOdd := exp%2 != 0; {
			case base == 1 || base == -1 && !isOdd || exp == 0:
				want = 1
			case base == -1:
				want = -1
			case exp < 0 && base == 0: // this is infinite
				want = math.MinInt64
			case exp < 0 || base == 0: // this is 1/8, for example
				want = 0
			case exp >= 64:
				want = math.MinInt64
			default:
				want = math.MinInt64
				if power := new(big.Int).Exp(big.NewInt(base), big.NewInt(exp), nil); power.IsInt64() {
					want = power.Int64()
				}
			}
			for nameBase, seriesBase := range wholeNumbers(base) {
				for nameExp, seriesExp := range wholeNumbers(exp) {
					if got := seriesBase.Exp(seriesExp).Get(0); got != want {
						t.Errorf("%d to the power of %d (%s, %s): expected %d, got %v", base, exp, nameBase, nameExp, want, got)
					}
				}
			}
		}
	}
}
