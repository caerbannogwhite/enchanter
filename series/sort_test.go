package series

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// Sort and SortRev return a new series. The source keeps its order, and so
// does the slice it was built on. Nulls are last in ascending order and first
// in descending order.
func Test_Sort_LeavesTheSourceAlone(t *testing.T) {
	nulls := []bool{false, false, true, false}
	year := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC) }
	ints := []int64{3, 1, 9, 2}

	for _, c := range []struct {
		name              string
		s                 Series
		source, asc, desc []string
	}{
		{"Bools", NewSeriesBool([]bool{true, false, true, false}, nulls, false, ctx),
			[]string{"true", "false", "Na", "false"}, []string{"false", "false", "true", "Na"}, []string{"Na", "true", "false", "false"}},
		{"Ints", NewSeriesInt([]int{3, 1, 9, 2}, nulls, false, ctx),
			[]string{"3", "1", "Na", "2"}, []string{"1", "2", "3", "Na"}, []string{"Na", "3", "2", "1"}},
		{"Int64s", NewSeriesInt64(ints, nulls, false, ctx),
			[]string{"3", "1", "Na", "2"}, []string{"1", "2", "3", "Na"}, []string{"Na", "3", "2", "1"}},
		{"Float64s", NewSeriesFloat64([]float64{3.5, 1.5, 9, 2.5}, nulls, false, ctx),
			[]string{"3.5", "1.5", "Na", "2.5"}, []string{"1.5", "2.5", "3.5", "Na"}, []string{"Na", "3.5", "2.5", "1.5"}},
		{"Strings", NewSeriesString([]string{"c", "a", "x", "b"}, nulls, false, ctx),
			[]string{"c", "a", "Na", "b"}, []string{"a", "b", "c", "Na"}, []string{"Na", "c", "b", "a"}},
		{"Times", NewSeriesTime([]time.Time{year(2003), year(2001), year(2009), year(2002)}, nulls, false, ctx).SetTimeFormat("2006"),
			[]string{"2003", "2001", "Na", "2002"}, []string{"2001", "2002", "2003", "Na"}, []string{"Na", "2003", "2002", "2001"}},
		{"Durations", NewSeriesDuration([]time.Duration{3, 1, 9, 2}, nulls, false, ctx),
			[]string{"3ns", "1ns", "Na", "2ns"}, []string{"1ns", "2ns", "3ns", "Na"}, []string{"Na", "3ns", "2ns", "1ns"}},
	} {
		if got := c.s.Sort().DataAsString(); !reflect.DeepEqual(got, c.asc) {
			t.Errorf("%s.Sort: expected %v, got %v", c.name, c.asc, got)
		}
		if got := c.s.DataAsString(); !reflect.DeepEqual(got, c.source) {
			t.Errorf("%s.Sort changed its source: expected %v, got %v", c.name, c.source, got)
		}
		if got := c.s.SortRev().DataAsString(); !reflect.DeepEqual(got, c.desc) {
			t.Errorf("%s.SortRev: expected %v, got %v", c.name, c.desc, got)
		}
		if got := c.s.DataAsString(); !reflect.DeepEqual(got, c.source) {
			t.Errorf("%s.SortRev changed its source: expected %v, got %v", c.name, c.source, got)
		}
	}
	if want := []int64{3, 1, 9, 2}; !reflect.DeepEqual(ints, want) {
		t.Errorf("sorting changed the slice given to the constructor: expected %v, got %v", want, ints)
	}
}

// Sorting a sorted series also returns a new one.
func Test_Sort_SortedSourceIsNotShared(t *testing.T) {
	sorted := NewSeriesInt64([]int64{3, 1, 2}, nil, true, ctx).Sort()
	sorted.Sort().Set(0, int64(99))
	if want, got := []int64{1, 2, 3}, sorted.Data(); !reflect.DeepEqual(got, want) {
		t.Errorf("setting an element of the second result changed the first: expected %v, got %v", want, got)
	}
}

// Sort looks at the elements. It does not rely on the series having been
// sorted at some point.
func Test_Sort_AfterTheOrderChanged(t *testing.T) {
	for name, change := range map[string]func(s Series) Series{
		"TakeIndices":      func(s Series) Series { return s.TakeIndices([]int{2, 1, 0}) },
		"Filter":           func(s Series) Series { return s.Filter([]int{2, 1, 0}) },
		"Set in place":     func(s Series) Series { s.Set(0, int64(3)); s.Set(2, int64(1)); return s },
		"write to Data()":  func(s Series) Series { d := s.Data().([]int64); d[0], d[2] = d[2], d[0]; return s },
		"Swap in place":    func(s Series) Series { s.(Int64s).Swap(0, 2); return s },
		"already in order": func(s Series) Series { return s },
	} {
		s := change(NewSeriesInt64([]int64{2, 3, 1}, nil, true, ctx).Sort())
		if want, got := []int64{1, 2, 3}, s.Sort().Data(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s, then Sort: expected %v, got %v", name, want, got)
		}

		s = change(NewSeriesInt64([]int64{2, 3, 1}, nil, true, ctx).SortRev())
		if want, got := []int64{3, 2, 1}, s.SortRev().Data(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s, then SortRev: expected %v, got %v", name, want, got)
		}
	}
}

// SortOrder reports an order only when the elements are in that order.
func Test_SortOrder_FollowsTheElements(t *testing.T) {
	const none, asc, desc = enchanter.SORTED_NONE, enchanter.SORTED_ASC, enchanter.SORTED_DESC
	sorted := NewSeriesInt64([]int64{2, 3, 1, 0}, []bool{false, false, false, true}, true, ctx).Sort()
	spans := NewSeriesDuration([]time.Duration{2 * time.Second, 10 * time.Second}, nil, true, ctx).Sort()
	days := NewSeriesTime([]time.Time{
		time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC), time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC),
	}, nil, true, ctx).SetTimeFormat("02/01/2006").Sort()

	for _, c := range []struct {
		name string
		s    Series
		want enchanter.SeriesSortOrder
	}{
		{"Sort", sorted, asc},
		{"SortRev", sorted.SortRev(), desc},
		{"Copy", sorted.Copy(), asc},
		{"Slice", sorted.Slice(1, 3), asc},
		{"TakeIndices in order", sorted.TakeIndices([]int{0, 0, 2}), asc},
		{"TakeIndices out of order", sorted.TakeIndices([]int{2, 1, 0}), none},
		{"Filter by mask", sorted.Filter([]bool{true, false, true, false}), asc},
		{"Filter by indices out of order", sorted.Filter([]int{1, 0}), none},
		{"SetNullMask", sorted.Copy().SetNullMask([]bool{true, false, false, false}), none},
		{"MakeNonNullable, the null holds a 0", sorted.MakeNonNullable(), none},
		{"Neg", sorted.(Int64s).Neg(), none},
		{"Not", NewSeriesBool([]bool{true, false}, nil, true, ctx).Sort().Not(), none},
		{"ToUpper, B comes before a", NewSeriesString([]string{"a", "B"}, nil, true, ctx).Sort().(Strings).ToUpper(), none},
		{"durations as text, 10s comes before 2s", spans.Cast(meta.StringType), none},
		{"times as text, 01/02/2020 comes before 31/01/2020", days.Cast(meta.StringType), none},
	} {
		if c.s.Err() != nil {
			t.Fatalf("%s: %v", c.name, c.s.Err())
		}
		if got := c.s.SortOrder(); got != c.want {
			t.Errorf("%s: expected sort order %v, got %v for %v", c.name, c.want, got, c.s.DataAsString())
		}
	}
}

// A grouped series that is sorted is no longer grouped: the groups are lists
// of rows, and the rows moved.
func Test_Sort_DropsTheGroups(t *testing.T) {
	s := NewSeriesInt64([]int64{2, 1, 2}, nil, true, ctx).Group()
	for name, res := range map[string]Series{
		"Sort":            s.Sort(),
		"SortRev":         s.SortRev(),
		"TakeIndices":     s.TakeIndices([]int{1, 0}),
		"Slice":           s.Slice(1, 3),
		"Filter, mask":    s.Filter([]bool{false, true, true}),
		"Filter, indices": s.Filter([]int{1, 2}),
		"Filter, nothing": s.Filter([]int{}),
	} {
		if res.IsGrouped() {
			t.Errorf("%s: the result is grouped, by the rows of the source", name)
		}
	}
	if !s.IsGrouped() {
		t.Error("the source must stay grouped")
	}
}

// NaN is after every number and before the nulls. Without a place of its own
// it also breaks the order of the numbers around it.
func Test_Float64s_Sort_NaN(t *testing.T) {
	nan := math.NaN()
	data := []float64{5, nan, 3, 9, nan, 1, 4, 2, 8, 7, 6, 0, nan, -1, 10, 12, 11}
	nulls := make([]bool, len(data))
	nulls[3] = true
	s := NewSeriesFloat64(data, nulls, true, ctx)

	want := []string{"-1", "0", "1", "2", "3", "4", "5", "6", "7", "8", "10", "11", "12", "NaN", "NaN", "NaN", "Na"}
	if got := s.Sort().DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("ascending:\nexpected %v\ngot      %v", want, got)
	}
	want = []string{"Na", "NaN", "NaN", "NaN", "12", "11", "10", "8", "7", "6", "5", "4", "3", "2", "1", "0", "-1"}
	if got := s.SortRev().DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("descending:\nexpected %v\ngot      %v", want, got)
	}
}

// For every pair of elements exactly one of "less", "greater" and "equal"
// holds. Sorting by several keys relies on it.
func Test_LessAndEqual_Agree(t *testing.T) {
	noon := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	elsewhere := noon.In(time.FixedZone("UTC+2", 2*60*60))
	nulls := []bool{false, false, false, true, true}

	for name, s := range map[string]interface {
		Series
		Less(i, j int) bool
		Equal(i, j int) bool
	}{
		"Float64s": NewSeriesFloat64([]float64{1, math.NaN(), math.NaN(), 1, 2}, nulls, true, ctx),
		"Times":    NewSeriesTime([]time.Time{noon.Add(-1), noon, elsewhere, noon, noon}, nulls, true, ctx),
	} {
		for i := 0; i < s.Len(); i++ {
			for j := 0; j < s.Len(); j++ {
				n := 0
				for _, holds := range []bool{s.Less(i, j), s.Less(j, i), s.Equal(i, j)} {
					if holds {
						n++
					}
				}
				if n != 1 {
					t.Errorf("%s: elements %v and %v: less %v, greater %v, equal %v", name,
						s.GetAsString(i), s.GetAsString(j), s.Less(i, j), s.Less(j, i), s.Equal(i, j))
				}
			}
		}
		if !s.Equal(1, 2) {
			t.Errorf("%s: elements 1 and 2 must be equal", name)
		}
	}
}
