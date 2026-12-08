package dataframe

import (
	"math"
	"testing"

	"github.com/caerbannogwhite/enchanter"
)

func TestQuantileOf(t *testing.T) {
	s := []float64{1, 2, 3, 4} // ranks 0..3
	cases := []struct {
		p      float64
		interp Interpolation
		want   float64
	}{
		{0.5, Linear, 2.5}, // 0.5*(n-1)=1.5 -> between 2 and 3
		{0.5, Lower, 2},
		{0.5, Higher, 3},
		{0.5, Nearest, 3}, // rank 1.5 rounds half-to-even to 2 -> sorted[2]=3
		{0.5, Midpoint, 2.5},
		{0.0, Linear, 1},
		{1.0, Linear, 4},
		{0.25, Linear, 1.75},
	}
	for _, c := range cases {
		if got := quantileOf(s, c.p, c.interp); math.Abs(got-c.want) > 1e-9 {
			t.Fatalf("quantileOf(p=%v,%v) = %v, want %v", c.p, c.interp, got, c.want)
		}
	}
	// odd count: median is the middle element (input must already be sorted)
	if got := quantileOf([]float64{1, 3, 5}, 0.5, Linear); got != 3 {
		t.Fatalf("odd-count median = %v, want 3", got)
	}
}

// The quantile at NaN is NaN. A group with one value returned this value.
func TestQuantileOf_NaN(t *testing.T) {
	for _, sorted := range [][]float64{{5}, {5, 6}, {1, 2, 3}} {
		for _, interp := range []Interpolation{Linear, Lower, Higher, Nearest, Midpoint} {
			if got := quantileOf(sorted, math.NaN(), interp); !math.IsNaN(got) {
				t.Errorf("%v, interpolation %v: expected NaN, got %v", sorted, interp, got)
			}
		}
	}
}

// The distance or the sum of two values can be too large for a float64. The result was infinite.
func TestQuantileOf_LargeValues(t *testing.T) {
	for _, c := range []struct {
		sorted []float64
		p      float64
		interp Interpolation
		want   float64
	}{
		{[]float64{-1e308, 1e308}, 0.5, Linear, 0},
		{[]float64{-1e308, 1e308}, 0.25, Linear, -5e307},
		{[]float64{-1e308, 1.5e308}, 0.5, Linear, 2.5e307},
		{[]float64{-1e308, 1e308}, 0.5, Midpoint, 0},
		{[]float64{1e308, 1.5e308}, 0.5, Linear, 1.25e308},
		{[]float64{1e308, 1.5e308}, 0.5, Midpoint, 1.25e308},
		{[]float64{-1.5e308, -1e308}, 0.5, Midpoint, -1.25e308},
		{[]float64{5e-324, 5e-324}, 0.5, Midpoint, 5e-324},
	} {
		if got := quantileOf(c.sorted, c.p, c.interp); math.Abs(got-c.want) > 1e-15*math.Abs(c.want) {
			t.Errorf("%v at %v, interpolation %v: expected %v, got %v", c.sorted, c.p, c.interp, c.want, got)
		}
	}
}

func TestQuantileCollector(t *testing.T) {
	c := newQuantileCollector(0.5, Linear)
	for _, v := range []float64{4, 1, 3, 2} { // unsorted on purpose
		c.collect(v)
	}
	v, null := c.result()
	if null || math.Abs(v-2.5) > 1e-9 {
		t.Fatalf("median = %v null=%v, want 2.5", v, null)
	}
	// merge two halves, result independent of split
	a := newQuantileCollector(0.5, Linear)
	b := newQuantileCollector(0.5, Linear)
	a.collect(4)
	a.collect(1)
	b.collect(3)
	b.collect(2)
	a.merge(b)
	av, _ := a.result()
	if math.Abs(av-2.5) > 1e-9 {
		t.Fatalf("merged median = %v, want 2.5", av)
	}
	// empty -> null
	if _, n := newQuantileCollector(0.5, Linear).result(); !n {
		t.Fatalf("empty collector should be null")
	}
}

// The quantile at NaN is NaN. It was a crash.
func TestQuantile_AtNaN(t *testing.T) {
	df := NewDataFrame(enchanter.NewContext()).AddSeriesFromFloat64s("x", []float64{1, 2, 3}, nil, false).Agg(Quantile("x", math.NaN())).Run()
	if df.Err() != nil || df.NRows() != 1 {
		t.Fatalf("expected one row, got %d, %v", df.NRows(), df.Err())
	}
	if got, ok := df.ColAt(0).Get(0).(float64); !ok || !math.IsNaN(got) {
		t.Errorf("expected NaN, got %v", df.ColAt(0).Get(0))
	}
}

// Between two equal values there is nothing to compute. Inf - Inf is NaN, so the median of 1,
// +Inf and +Inf was NaN.
func TestQuantileOf_InfiniteValues(t *testing.T) {
	inf := math.Inf(1)
	for _, c := range []struct {
		sorted  []float64
		p, want float64
	}{
		{[]float64{1, inf, inf}, 0.5, inf},
		{[]float64{1, inf, inf}, 0.75, inf},
		{[]float64{1, inf, inf}, 0.25, inf},
		{[]float64{-inf, -inf, 5}, 0.5, -inf},
		{[]float64{-inf, -inf, 5}, 0.25, -inf},
		{[]float64{-inf, -inf, 5}, 0.75, -inf},
		{[]float64{-inf, 1, inf}, 0.5, 1},
		{[]float64{1, 2, 3, inf}, 0.5, 2.5},
		{[]float64{-inf, inf}, 0.5, math.NaN()}, // there is no value in the middle
	} {
		if got := quantileOf(c.sorted, c.p, Linear); got != c.want && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("the quantile %v of %v: expected %v, got %v", c.p, c.sorted, c.want, got)
		}
	}
}
