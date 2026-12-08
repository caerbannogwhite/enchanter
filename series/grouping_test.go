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

// Without a partition there is nothing to split, and GroupBy returns the series
// as it is. A series that is not grouped has no partition.
func Test_GroupBy_NoPartition(t *testing.T) {
	for name, newSource := range newSources() {
		ungrouped := newSource()
		if p := ungrouped.Partition(); p != nil {
			t.Errorf("%s: a series that is not grouped has the partition %#v", name, p)
		}

		for how, partition := range map[string]SeriesPartition{
			"nil":                               nil,
			"partition of an ungrouped series":  ungrouped.Partition(),
			"partition after Group and UnGroup": ungrouped.Group().UnGroup().Partition(),
		} {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s, %s: %v", name, how, r)
					}
				}()
				if want, got := contents(ungrouped), contents(newSource().GroupBy(partition)); got != want {
					t.Errorf("%s, %s: expected %s, got %s", name, how, want, got)
				}
			}()
		}
	}
}

// The rows of an NAs series are one group: they all have the same key, null.
func Test_Group_NAs(t *testing.T) {
	na := NewSeriesNA(4, ctx)
	if got := na.Group(); !got.IsGrouped() || !reflect.DeepEqual(groupRows(got), [][]int{{0, 1, 2, 3}}) {
		t.Errorf("expected one group, got %v, grouped %v", got.Partition(), got.IsGrouped())
	}
	if got := NewSeriesNA(0, ctx).Group(); !got.IsGrouped() || got.Partition().GetSize() != 0 {
		t.Errorf("no rows: expected no groups, got %v, grouped %v", got.Partition(), got.IsGrouped())
	}

	ints := NewSeriesInt64([]int64{7, 8, 7, 8}, nil, false, ctx)
	want := [][]int{{0, 2}, {1, 3}}
	if got := groupRows(ints.GroupBy(na.Group().Partition())); !reflect.DeepEqual(got, want) {
		t.Errorf("NAs, then Int64s: expected %v, got %v", want, got)
	}
	if got := groupRows(na.GroupBy(ints.Group().Partition())); !reflect.DeepEqual(got, want) {
		t.Errorf("Int64s, then NAs: expected %v, got %v", want, got)
	}

	// The groups are lists of rows, so they do not fit a result with other rows.
	for name, res := range map[string]Series{
		"UnGroup":         na.Group().UnGroup(),
		"Slice":           na.Group().Slice(0, 2),
		"TakeIndices":     na.Group().TakeIndices([]int{0, 1}),
		"Filter, []bool":  na.Group().Filter([]bool{true, true, false, false}),
		"Filter, []int":   na.Group().Filter([]int{0, 1}),
		"Filter, a Bools": na.Group().Filter(NewSeriesBool([]bool{true, true, false, false}, nil, false, ctx)),
	} {
		if res.IsGrouped() {
			t.Errorf("%s: the result still has the groups %v", name, groupRows(res))
		}
	}
	if na.Group().Append(nil).Err() == nil {
		t.Error("Append to a grouped series must be an error")
	}
}

// 0 equals -0 and a NaN equals any other NaN, in Group and in GroupBy.
func Test_Group_ZerosAndNaNs(t *testing.T) {
	nan, otherNaN := math.NaN(), math.Float64frombits(math.Float64bits(math.NaN())^1)
	floats := []float64{nan, 0, 1, math.Copysign(0, -1), otherNaN, nan, math.Copysign(nan, -1)}
	want := [][]int{{0, 4, 5, 6}, {1, 3}, {2}}

	for _, nulls := range [][]bool{nil, {false}} {
		s := NewSeriesFloat64(floats, nulls, false, ctx)
		if got := groupRows(s.Group()); !reflect.DeepEqual(got, want) {
			t.Errorf("Group: expected %v, got %v", want, got)
		}
		one := NewSeriesInt(make([]int, len(floats)), nil, false, ctx).Group()
		if got := groupRows(s.GroupBy(one.Partition())); !reflect.DeepEqual(got, want) {
			t.Errorf("GroupBy: expected %v, got %v", want, got)
		}
	}

	withNull := NewSeriesFloat64([]float64{nan, 0, nan}, []bool{true, false, false}, false, ctx)
	if want, got := [][]int{{0}, {1}, {2}}, groupRows(withNull.Group()); !reflect.DeepEqual(got, want) {
		t.Errorf("with a null: expected %v, got %v", want, got)
	}
}
