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
