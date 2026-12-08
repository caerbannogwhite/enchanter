package series

import (
	"reflect"
	"testing"
	"time"
)

// A null in the mask drops the element, whatever value is stored under it.
// The mask itself does not change.
func Test_Filter_NullInTheMask(t *testing.T) {
	mask := NewSeriesBool([]bool{true, true, false, false}, []bool{false, true, true, false}, true, ctx)
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	for name, s := range map[string]Series{
		"Bools":     NewSeriesBool([]bool{true, false, false, false}, nil, true, ctx),
		"Ints":      NewSeriesInt([]int{1, 2, 3, 4}, nil, true, ctx),
		"Int64s":    NewSeriesInt64([]int64{1, 2, 3, 4}, nil, true, ctx),
		"Float64s":  NewSeriesFloat64([]float64{1, 2, 3, 4}, nil, true, ctx),
		"Strings":   NewSeriesString([]string{"1", "2", "3", "4"}, nil, true, ctx),
		"Times":     NewSeriesTime([]time.Time{t0, t0.Add(1), t0.Add(2), t0.Add(3)}, nil, true, ctx),
		"Durations": NewSeriesDuration([]time.Duration{1, 2, 3, 4}, nil, true, ctx),
		"NAs":       NewSeriesNA(4, ctx),
	} {
		got := s.Filter(mask)
		if got.Err() != nil {
			t.Errorf("%s: %v", name, got.Err())
			continue
		}
		if got.Len() != 1 || got.GetAsString(0) != s.GetAsString(0) {
			t.Errorf("%s: expected [%s], got %v", name, s.GetAsString(0), got.DataAsString())
		}
	}
	if want, got := []string{"true", "Na", "Na", "false"}, mask.DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("the mask changed: expected %v, got %v", want, got)
	}
}

// A mask of type NA is a condition that is null everywhere, such as a comparison
// with a column of type NA. It drops every element.
func Test_Filter_NAMask(t *testing.T) {
	for name, newSource := range newSources() {
		s := newSource()
		if got := s.Filter(NewSeriesNA(4, ctx)); got.Err() != nil || got.Len() != 0 || got.Type() != s.Type() {
			t.Errorf("%s: expected no elements of type %s, got %v of type %s, error %v", name, s.Type(), got.DataAsString(), got.Type(), got.Err())
		}
	}
}

// A mask needs one element for each element of the series.
func Test_Filter_MaskOfTheWrongLength(t *testing.T) {
	for name, newSource := range newSources() {
		for _, n := range []int{0, 3, 5} {
			for how, mask := range map[string]any{
				"[]bool": make([]bool, n),
				"Bools":  NewSeriesBool(make([]bool, n), nil, true, ctx),
				"NAs":    NewSeriesNA(n, ctx),
			} {
				if got := newSource().Filter(mask); got.Err() == nil {
					t.Errorf("%s, 4 elements and a %s of %d: expected an error, got %v", name, how, n, got.DataAsString())
				}
			}
		}
	}
}

// A mask of ints has the positions to take. A null is no position, whatever
// value is stored under it.
func Test_Filter_NullPosition(t *testing.T) {
	for name, newSource := range newSources() {
		s := newSource()
		for _, stored := range []int{0, 99} {
			mask := NewSeriesInt([]int{3, stored, 2}, []bool{false, true, false}, true, ctx)
			want := []string{s.GetAsString(3), s.GetAsString(2)}
			if got := s.Filter(mask); got.Err() != nil || !reflect.DeepEqual(got.DataAsString(), want) {
				t.Errorf("%s, %d stored under the null: expected %v, got %v, error %v", name, stored, want, got.DataAsString(), got.Err())
			}
		}
		want := []string{s.GetAsString(3), s.GetAsString(2)}
		if got := s.Filter(NewSeriesInt([]int{3, 2}, nil, true, ctx)); got.Err() != nil || !reflect.DeepEqual(got.DataAsString(), want) {
			t.Errorf("%s: expected %v, got %v, error %v", name, want, got.DataAsString(), got.Err())
		}
	}
}
