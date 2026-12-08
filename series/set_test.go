package series

import (
	"reflect"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
)

// Set with a value makes the element not null, whatever it was before. Set
// with nil, or with a nullable value that is not valid, makes it null. The
// other elements keep their state.
func Test_Set_ValuesAndNulls(t *testing.T) {
	const n = 10
	day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	null := make([]bool, n)
	for i := range null {
		null[i] = true
	}

	for _, c := range []struct {
		name   string
		source func() Series // all its elements are null
		want   any
		values []any // all of them stand for want
		nulls  []any
	}{
		{"Bools", func() Series { return NewSeriesBool(make([]bool, n), null, true, ctx) }, true,
			[]any{true, enchanter.NullableBool{Valid: true, Value: true}},
			[]any{nil, enchanter.NullableBool{}}},
		{"Ints", func() Series { return NewSeriesInt(make([]int, n), null, true, ctx) }, 7,
			[]any{int8(7), int16(7), 7, enchanter.NullableInt8{Valid: true, Value: 7},
				enchanter.NullableInt16{Valid: true, Value: 7}, enchanter.NullableInt{Valid: true, Value: 7}},
			[]any{nil, enchanter.NullableInt8{}, enchanter.NullableInt16{}, enchanter.NullableInt{}}},
		{"Int64s", func() Series { return NewSeriesInt64(make([]int64, n), null, true, ctx) }, int64(7),
			[]any{int8(7), int16(7), 7, int32(7), int64(7), enchanter.NullableInt8{Valid: true, Value: 7},
				enchanter.NullableInt16{Valid: true, Value: 7}, enchanter.NullableInt{Valid: true, Value: 7},
				enchanter.NullableInt64{Valid: true, Value: 7}},
			[]any{nil, enchanter.NullableInt8{}, enchanter.NullableInt16{}, enchanter.NullableInt{}, enchanter.NullableInt64{}}},
		{"Float64s", func() Series { return NewSeriesFloat64(make([]float64, n), null, true, ctx) }, 7.0,
			[]any{int8(7), int16(7), 7, int32(7), int64(7), float32(7), 7.0, enchanter.NullableInt8{Valid: true, Value: 7},
				enchanter.NullableInt16{Valid: true, Value: 7}, enchanter.NullableInt{Valid: true, Value: 7},
				enchanter.NullableInt64{Valid: true, Value: 7}, enchanter.NullableFloat32{Valid: true, Value: 7},
				enchanter.NullableFloat64{Valid: true, Value: 7}},
			[]any{nil, enchanter.NullableInt8{}, enchanter.NullableInt16{}, enchanter.NullableInt{}, enchanter.NullableInt64{},
				enchanter.NullableFloat32{}, enchanter.NullableFloat64{}}},
		{"Strings", func() Series { return NewSeriesString(make([]string, n), null, true, ctx) }, "x",
			[]any{"x", enchanter.NullableString{Valid: true, Value: "x"}},
			[]any{nil, enchanter.NullableString{}}},
		{"Times", func() Series { return NewSeriesTime(make([]time.Time, n), null, true, ctx) }, day,
			[]any{day, enchanter.NullableTime{Valid: true, Value: day}},
			[]any{nil, enchanter.NullableTime{}}},
		{"Durations", func() Series { return NewSeriesDuration(make([]time.Duration, n), null, true, ctx) }, time.Duration(7),
			[]any{time.Duration(7), enchanter.NullableDuration{Valid: true, Value: 7}},
			[]any{nil, enchanter.NullableDuration{}}},
	} {
		for _, i := range []int{0, 7, 8, 9} {
			for _, v := range c.values {
				s := c.source()
				res := s.Set(i, v)
				if res.Err() != nil {
					t.Fatalf("%s.Set(%d, %T): %v", c.name, i, v, res.Err())
				}
				if res.IsNull(i) || res.Get(i) != c.want || res.NullCount() != n-1 {
					t.Errorf("%s.Set(%d, %T) on a null: expected %v and %d other nulls, got %v, null %v, %d nulls in all",
						c.name, i, v, c.want, n-1, res.Get(i), res.IsNull(i), res.NullCount())
				}
				if s.IsNull(i) {
					t.Errorf("%s.Set(%d, %T) works in place, but the element is still null in the source", c.name, i, v)
				}
				for _, v := range c.nulls {
					if res = res.Set(i, c.want).Set(i, v); !res.IsNull(i) || res.NullCount() != n {
						t.Errorf("%s.Set(%d, %T): expected a null, got %v", c.name, i, v, res.Get(i))
					}
				}
			}
		}

		if res := c.source().MakeNonNullable().Set(3, c.want); res.IsNullable() || res.Get(3) != c.want {
			t.Errorf("%s.Set on a series that is not nullable: expected %v, got %v, nullable %v", c.name, c.want, res.Get(3), res.IsNullable())
		}
		for _, v := range c.values {
			if res := c.source().MakeNonNullable().Set(3, v); res.NullCount() != 0 || res.Get(3) != c.want {
				t.Errorf("%s.Set(3, %T) on a series that is not nullable: expected %v, got %v, %d nulls", c.name, v, c.want, res.Get(3), res.NullCount())
			}
		}
		for _, v := range c.nulls {
			if res := c.source().MakeNonNullable().Set(3, v); !res.IsNull(3) || res.NullCount() != 1 {
				t.Errorf("%s.Set(3, %T) on a series that is not nullable: expected a null, got %v, %d nulls", c.name, v, res.Get(3), res.NullCount())
			}
		}
	}
}

// An index past the end panics for a null as it does for a value. The last
// byte of the null mask has room for it, so it would be counted as a null.
func Test_Set_NullPastTheEnd(t *testing.T) {
	for name, newSource := range newSources() {
		s := newSource()
		before := s.NullCount()
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: Set(%d, nil) on %d elements did not panic", name, s.Len()+1, s.Len())
				}
			}()
			s.Set(s.Len()+1, nil)
		}()
		if s.NullCount() != before {
			t.Errorf("%s: expected %d nulls, got %d", name, before, s.NullCount())
		}
	}
}

// A value of another type is an error, also for an index past the end.
func Test_Set_AnotherTypePastTheEnd(t *testing.T) {
	for name, newSource := range newSources() {
		s := newSource()
		if name == "NAs" {
			continue // it has no type of its own
		}
		if res := s.Set(s.Len()+1, struct{}{}); res.Err() == nil {
			t.Errorf("%s: expected an error about the type, got %v", name, res)
		}
	}
}

// A series of type NA has no room for a value. Set returns a series of the type
// of the value, where the other elements are null.
func Test_Set_OnNAs(t *testing.T) {
	for name, kind := range appendKinds() {
		for how, v := range map[string]any{"value": kind.value(7), "nullable": kind.nullable(7, false)} {
			res := NewSeriesNA(3, ctx).Set(1, v)
			want := []string{NA_TEXT, kind.series([]int{7}, nil).GetAsString(0), NA_TEXT}
			if res.Err() != nil || res.Type() != kind.empty().Type() || !reflect.DeepEqual(res.DataAsString(), want) {
				t.Errorf("%s, %s: expected %v, got %v of type %s, error %v", name, how, want, res.DataAsString(), res.Type(), res.Err())
			}
		}
	}

	if res := NewSeriesNA(3, ctx).Set(1, nil); res.Err() != nil || res.Len() != 3 || res.NullCount() != 3 {
		t.Errorf("nil: expected 3 nulls, got %v, error %v", res.DataAsString(), res.Err())
	}
	if res := NewSeriesNA(3, ctx).Set(1, struct{}{}); res.Err() == nil {
		t.Errorf("a value of no series type must be an error, got %v", res.DataAsString())
	}
	if res := NewSeriesNA(3, ctx).Group().Set(1, 7); res.Err() == nil {
		t.Errorf("a grouped series must be an error, got %v", res.DataAsString())
	}
}
