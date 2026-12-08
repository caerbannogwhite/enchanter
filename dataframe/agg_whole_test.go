package dataframe

import (
	"math"
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// The sum, the minimum and the maximum of whole numbers have the type of the column, and
// they are exact. They were floats, which do not have every whole number above 2^53.
func TestAgg_WholeNumbers(t *testing.T) {
	ctx := enchanter.NewContext()
	t.Run("Int64", func(t *testing.T) {
		testWholeNumbers(t, meta.Int64Type, math.MinInt64, math.MaxInt64, func(data []int64, nulls []bool) series.Series {
			return series.NewSeriesInt64(data, nulls, false, ctx)
		})
	})
	t.Run("Int", func(t *testing.T) {
		testWholeNumbers(t, meta.IntType, math.MinInt, math.MaxInt, func(data []int, nulls []bool) series.Series {
			return series.NewSeriesInt(data, nulls, false, ctx)
		})
	})
}

func testWholeNumbers[T int | int64](t *testing.T, type_ meta.BaseType, lowest, highest T, newSeries func([]T, []bool) series.Series) {
	ctx := enchanter.NewContext()
	frame := func(groups string, data []T, nulls []bool) DataFrame {
		return NewDataFrame(ctx).AddSeriesFromStrings("g", strings.Split(groups, ""), nil, false).AddSeries("v", newSeries(data, nulls))
	}
	run := func(df DataFrame, removeNAs bool) DataFrame {
		return df.GroupBy("g").Agg(Sum("v"), Min("v"), Max("v"), Mean("v"), Count()).RemoveNAs(removeNAs).Run()
	}

	// The groups appear in the order f to a. The result has them in the order a to f.
	df := frame("fffffeeddcbbaaa",
		[]T{lowest, 5, lowest, highest, highest, lowest + 1, -1, 1, highest - 1, 0, highest, lowest, 0, -3, highest},
		[]bool{9: true, 12: true, 14: false})
	for _, removeNAs := range []bool{true, false} {
		res := run(df, removeNAs)
		if res.Err() != nil {
			t.Fatal(res.Err())
		}
		a := []any{highest - 3, T(-3), highest}
		if !removeNAs {
			a = []any{nil, nil, nil} // there is no NaN in a column of whole numbers
		}
		for i, want := range [][]any{
			a,
			{T(-1), lowest, highest},
			{nil, nil, nil},
			{highest, T(1), highest - 1},
			{lowest, lowest + 1, T(-1)},
			{T(3), lowest, highest}, // the first three values do not fit together
		} {
			for j, w := range want {
				s := res.ColAt(j + 1)
				got := s.Get(i)
				if s.IsNull(i) {
					got = nil
				}
				if s.Type() != type_ || got != w {
					t.Errorf("RemoveNAs(%v), %s of group %d: expected %s %v, got %s %v", removeNAs, res.NameAt(j+1), i, type_, w, s.Type(), got)
				}
			}
		}
		if got := res.Col("mean(v)").Get(1); got != -0.5 && got != 0.0 {
			t.Errorf("RemoveNAs(%v): expected the mean as a float, got %T %v", removeNAs, got, got)
		}
	}

	// A sum that does not fit is an error. The minimum and the maximum always fit.
	for name, c := range map[string]struct {
		data []T
		fits bool
	}{
		"above": {[]T{1, highest, 1}, false},
		"below": {[]T{1, lowest, -1}, false},
		"far":   {[]T{1, lowest, lowest}, false},
	} {
		df := frame("abb", c.data, nil)
		err := run(df, true).Err()
		if err == nil || !strings.Contains(err.Error(), `"v"`) || !strings.Contains(err.Error(), type_.String()) {
			t.Errorf("%s: expected an error about the sum of v and the type %s, got %v", name, type_, err)
		}
		if res := df.GroupBy("g").Agg(Min("v"), Max("v")).Run(); res.Err() != nil {
			t.Errorf("%s: expected no error for the minimum and the maximum, got %v", name, res.Err())
		}
		// The group b has a null, so its sum is not part of the result.
		df = frame("abbb", append(c.data, 0), []bool{3: true})
		if res := run(df, false); res.Err() != nil || !res.ColAt(1).IsNull(1) {
			t.Errorf("%s: expected a null for a group with a null, got %v, %v", name, res.Records(false), res.Err())
		}
	}

	// Without rows there is one null.
	res := NewDataFrame(ctx).AddSeries("v", newSeries(nil, nil)).Agg(Sum("v"), Min("v"), Max("v")).Run()
	for j := 0; j < 3; j++ {
		if s := res.ColAt(j); res.NRows() != 1 || s.Type() != type_ || !s.IsNull(0) {
			t.Errorf("no rows: expected a null of type %s, got %v of type %s", type_, res.Records(false), s.Type())
		}
	}
}

// The workers of a large frame add up parts of a group. These sums do not fit in an int64
// here, only the sum of all parts does.
func TestAgg_WholeNumbersInParallel(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	ctx := enchanter.NewContext()
	rng := rand.New(rand.NewSource(1))

	const n, nGroups = 4 * aggMinParallel, 10
	keys, values := make([]int64, n), make([]int64, n)
	sums, mins, maxs := make([]int64, nGroups), make([]int64, nGroups), make([]int64, nGroups)
	for i := 0; i < n; i += 2 {
		g, small := rng.Int63n(nGroups), rng.Int63n(1001)-500
		v := int64(rng.Uint64())
		if v < -math.MaxInt64+500 || v > math.MaxInt64-500 {
			v = 0
		}
		keys[i], values[i] = g, v
		keys[i+1], values[i+1] = g, small-v
		sums[g] += small
		for _, v := range values[i : i+2] {
			mins[g], maxs[g] = min(mins[g], v), max(maxs[g], v)
		}
	}
	// Now v and small-v are far apart, so the sums on the way are too large.
	rng.Shuffle(n, func(i, j int) {
		keys[i], keys[j] = keys[j], keys[i]
		values[i], values[j] = values[j], values[i]
	})

	floats := make([]float64, n)
	for i, v := range values {
		floats[i] = float64(v)
	}

	df := NewDataFrame(ctx).AddSeriesFromInt64s("g", keys, nil, false).AddSeriesFromInt64s("v", values, nil, false).
		AddSeriesFromFloat64s("f", floats, nil, false).GroupBy("g")
	aggs := []aggregator{Sum("v"), Min("v"), Max("v"), Min("f"), Max("f")}
	for name, res := range map[string]DataFrame{
		"parallel": aggregate(df, df.buildGroupKeyCols(), aggs, true),
		"serial":   aggregateSerial(df, df.buildGroupKeyCols(), aggs, true),
	} {
		if res.Err() != nil || res.NRows() != nGroups {
			t.Fatalf("%s: expected %d groups, got %d, %v", name, nGroups, res.NRows(), res.Err())
		}
		for g := range sums {
			for j, want := range []any{sums[g], mins[g], maxs[g], float64(mins[g]), float64(maxs[g])} {
				if got := res.ColAt(j + 1).Get(g); got != want {
					t.Errorf("%s, %s of group %d: expected %v, got %v", name, res.NameAt(j+1), g, want, got)
				}
			}
		}
	}
}

// A worker of a large frame can see a group without its values. Its part has no minimum
// and no maximum then.
func TestAgg_NullsInOnePart(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	ctx := enchanter.NewContext()
	const n = 2 * aggMinParallel
	valueOf := func(g int) int64 { return int64(5 - 10*(g%2)) } // 5 or -5

	keys, whole, float, nulls := make([]int64, n), make([]int64, n), make([]float64, n), make([]bool, n)
	for i := range keys {
		g := i % 4
		keys[i], whole[i], float[i] = int64(g), valueOf(g), float64(valueOf(g))
		nulls[i] = (g < 2) == (i < n/2) // the groups 0 and 1 have their values in the second half
	}
	res := NewDataFrame(ctx).AddSeriesFromInt64s("g", keys, nil, false).
		AddSeriesFromInt64s("whole", whole, nulls, false).AddSeriesFromFloat64s("float", float, nulls, false).
		GroupBy("g").Agg(Sum("whole"), Min("whole"), Max("whole"), Sum("float"), Min("float"), Max("float")).Run()
	if res.Err() != nil || res.NRows() != 4 {
		t.Fatalf("expected 4 groups, got %d, %v", res.NRows(), res.Err())
	}
	for g := 0; g < 4; g++ {
		v := valueOf(g)
		sum := v * n / 8
		for j, want := range []any{sum, v, v, float64(sum), float64(v), float64(v)} {
			if got := res.ColAt(j + 1).Get(g); got != want {
				t.Errorf("%s of group %d: expected %T %v, got %T %v", res.NameAt(j+1), g, want, want, got, got)
			}
		}
	}
}

// For the other types the results are floats, and a duration is a number of nanoseconds.
func TestAgg_DurationsAndBoolsAreFloats(t *testing.T) {
	res := NewDataFrame(enchanter.NewContext()).
		AddSeriesFromDurations("d", []time.Duration{time.Second, time.Minute}, nil, false).
		AddSeriesFromBools("b", []bool{true, false}, nil, false).
		Agg(Sum("d"), Min("d"), Max("d"), Sum("b"), Min("b"), Max("b")).Run()
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	for j, want := range []any{61e9, 1e9, 60e9, 1.0, 0.0, 1.0} {
		if got := res.ColAt(j).Get(0); got != want {
			t.Errorf("%s: expected %T %v, got %T %v", res.NameAt(j), want, want, got, got)
		}
	}
}
