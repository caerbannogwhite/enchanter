package series

import (
	"math"
	"reflect"
	"sort"
	"testing"
	"time"
)

// groupRows returns the rows of each group, ordered by their first row. The
// keys of the map carry no meaning, so they are left out.
func groupRows(s Series) [][]int {
	groups := make([][]int, 0)
	for _, rows := range s.Partition().GetMap() {
		groups = append(groups, rows)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i][0] < groups[j][0] })
	return groups
}

// GroupBy keeps two rows together only when both their keys are equal. The
// two values of each case are 8192 apart, which an additive hash of the keys
// cannot tell from a first key that is 1 apart.
func Test_GroupBy_ComparesBothKeys(t *testing.T) {
	first := NewSeriesInt64([]int64{0, 1, 1, 0}, nil, false, ctx).Group()
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	next := math.Float64frombits(math.Float64bits(1) + 8192)

	for name, second := range map[string]Series{
		"Ints":      NewSeriesInt([]int{8192, 0, 0, 0}, nil, false, ctx),
		"Int64s":    NewSeriesInt64([]int64{8192, 0, 0, 0}, nil, false, ctx),
		"Float64s":  NewSeriesFloat64([]float64{next, 1, 1, 1}, nil, false, ctx),
		"Times":     NewSeriesTime([]time.Time{t0.Add(8192), t0, t0, t0}, nil, false, ctx),
		"Durations": NewSeriesDuration([]time.Duration{8192, 0, 0, 0}, nil, false, ctx),
		"Bools":     NewSeriesBool([]bool{true, false, false, false}, nil, false, ctx),
		"Strings":   NewSeriesString([]string{"b", "a", "a", "a"}, nil, false, ctx),
	} {
		want := [][]int{{0}, {1, 2}, {3}}
		if got := groupRows(second.GroupBy(first.Partition())); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: expected groups %v, got %v", name, want, got)
		}
	}
}

// A null is a key of its own, also when the value stored under it equals the
// value of a row that is not null.
func Test_GroupBy_NullIsItsOwnKey(t *testing.T) {
	first := NewSeriesInt64([]int64{0, 0, 0, 1}, nil, false, ctx).Group()
	nulls := []bool{false, true, true, true}
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	for name, second := range map[string]Series{
		"Ints":      NewSeriesInt([]int{0, 0, 7, 0}, nulls, false, ctx),
		"Int64s":    NewSeriesInt64([]int64{0, 0, 7, 0}, nulls, false, ctx),
		"Float64s":  NewSeriesFloat64([]float64{0, 0, 7, 0}, nulls, false, ctx),
		"Times":     NewSeriesTime([]time.Time{t0, t0, t0.Add(1), t0}, nulls, false, ctx),
		"Durations": NewSeriesDuration([]time.Duration{0, 0, 7, 0}, nulls, false, ctx),
		"Bools":     NewSeriesBool([]bool{false, false, true, false}, nulls, false, ctx),
		"Strings":   NewSeriesString([]string{"a", "a", "b", "a"}, nulls, false, ctx),
	} {
		want := [][]int{{0}, {1, 2}, {3}}
		if got := groupRows(second.GroupBy(first.Partition())); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: expected groups %v, got %v", name, want, got)
		}
	}
}
