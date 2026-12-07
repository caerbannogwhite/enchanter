package dataframe

import (
	"reflect"
	"sync"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// threeColumns returns a frame with room for a fourth column behind its list
// of columns, which is where two frames built on it could meet.
func threeColumns(ctx *enchanter.Context) DataFrame {
	return NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{1, 2}, nil, false).
		AddSeriesFromStrings("name", []string{"a", "b"}, nil, false).
		AddSeriesFromFloat64s("v", []float64{10, 20}, nil, false)
}

// Replace returns a new frame and leaves its source as it was.
func TestReplace_LeavesTheSourceAlone(t *testing.T) {
	ctx := enchanter.NewContext()
	df := threeColumns(ctx)

	res := df.Replace("v", series.NewSeriesFloat64([]float64{-1, -2}, nil, false, ctx))
	if want, got := [][]string{{"1", "a", "-1"}, {"2", "b", "-2"}}, res.Records(false); !reflect.DeepEqual(got, want) {
		t.Errorf("result: expected %v, got %v", want, got)
	}
	if want, got := [][]string{{"1", "a", "10"}, {"2", "b", "20"}}, df.Records(false); !reflect.DeepEqual(got, want) {
		t.Errorf("Replace changed its source: expected %v, got %v", want, got)
	}
}

// Two frames extended from the same one each keep their own column.
func TestAddSeries_FramesWithTheSameSource(t *testing.T) {
	ctx := enchanter.NewContext()
	for name, parent := range map[string]DataFrame{
		"built by AddSeries": threeColumns(ctx),
		"Select":             threeColumns(ctx).Select("id", "name", "v"),
		"SelectMatching":     threeColumns(ctx).SelectMatching("id", "name", "v"),
		"SelectAt":           threeColumns(ctx).SelectAt(0, 1, 2),
		"OrderBy":            threeColumns(ctx).OrderBy(Asc("id")),
	} {
		one := parent.AddSeriesFromInt64s("one", []int64{1, 1}, nil, false)
		two := parent.AddSeriesFromInt64s("two", []int64{2, 2}, nil, false)
		if want, got := [][]string{{"id", "name", "v", "one"}, {"1", "a", "10", "1"}, {"2", "b", "20", "1"}}, one.Records(true); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: first frame: expected %v, got %v", name, want, got)
		}
		if want, got := [][]string{{"id", "name", "v", "two"}, {"1", "a", "10", "2"}, {"2", "b", "20", "2"}}, two.Records(true); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: second frame: expected %v, got %v", name, want, got)
		}
	}
}

// A filtered frame and its source can both be extended.
func TestFilter_ThenAddSeriesToBoth(t *testing.T) {
	ctx := enchanter.NewContext()
	df := threeColumns(ctx)

	filtered := df.Filter([]bool{true, false}).AddSeriesFromBools("flag", []bool{true}, nil, false)
	df.AddSeriesFromInt64s("other", []int64{7, 7}, nil, false)
	if want, got := [][]string{{"id", "name", "v", "flag"}, {"1", "a", "10", "true"}}, filtered.Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// The slice Names returns belongs to the caller.
func TestNames_IsACopy(t *testing.T) {
	df := threeColumns(enchanter.NewContext())

	names := df.Names()
	names[0] = "changed"
	if want, got := []string{"id", "name", "v"}, df.Names(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// GroupBy and Agg read their arguments when they are called, not when the
// aggregation runs.
func TestGroupBy_KeepsItsOwnArguments(t *testing.T) {
	df := threeColumns(enchanter.NewContext())

	by := []string{"id"}
	grouped := df.GroupBy(by...)
	by[0] = "name"

	aggs := []aggregator{Sum("v")}
	agg := grouped.Agg(aggs...)
	aggs[0] = Sum("id")

	if want, got := [][]string{{"id", "sum(v)"}, {"1", "10"}, {"2", "20"}}, agg.Run().Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// Goroutines that extend the same frame each get their own column.
func TestAddSeries_FromGoroutines(t *testing.T) {
	ctx := enchanter.NewContext()
	for round := 0; round < 200; round++ {
		parent := threeColumns(ctx)
		frames := make([]DataFrame, 8)
		var wg sync.WaitGroup
		for g := range frames {
			wg.Add(1)
			go func() {
				defer wg.Done()
				v := int64(g)
				frames[g] = parent.AddSeriesFromInt64s(string(rune('a'+g)), []int64{v, v}, nil, false)
			}()
		}
		wg.Wait()
		for g, df := range frames {
			if name, v := df.NameAt(3), df.ColAt(3).Get(0).(int64); name != string(rune('a'+g)) || v != int64(g) {
				t.Fatalf("frame %d has the column %q with the value %d", g, name, v)
			}
		}
	}
}
