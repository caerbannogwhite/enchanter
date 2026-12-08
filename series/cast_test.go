package series

import (
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// castText returns the elements of a series after a cast.
func castText(s Series, t meta.BaseType) string {
	result := s.Cast(t)
	if result.Type() != t {
		return fmt.Sprintf("%v of type %v", result.DataAsString(), result.Type())
	}
	return strings.Join(result.DataAsString(), ", ")
}

// An element that has no value of the new type becomes null, as a text does that is not a
// number. NaN, an infinite number and 1e300 became the integer -9223372036854775808.
func TestCast_FloatsThatDoNotFit(t *testing.T) {
	ctx := enchanter.NewContext()
	s := NewSeriesFloat64([]float64{1.9, math.NaN(), -2.9, math.Inf(1), math.Inf(-1), 1e300, 1 << 63, -1 << 63, 1<<63 - 1024, 0}, nil, true, ctx)
	nulls := NewSeriesFloat64([]float64{1.9, 5, math.NaN(), 7}, []bool{false, true, false, false}, true, ctx)
	nanUnderNull := NewSeriesFloat64([]float64{1.9, math.NaN()}, []bool{false, true}, true, ctx)

	for _, c := range []struct {
		s     Series
		type_ meta.BaseType
		want  string
	}{
		{s, meta.Int64Type, "1, Na, -2, Na, Na, Na, Na, -9223372036854775808, 9223372036854774784, 0"},
		{s, meta.DurationType, "1ns, Na, -2ns, Na, Na, Na, Na, -2562047h47m16.854775808s, 2562047h47m16.854774784s, 0s"},
		{nulls, meta.IntType, "1, Na, Na, 7"},
		{nulls, meta.Int64Type, "1, Na, Na, 7"},
		{nulls, meta.TimeType, "1970-01-01 00:00:00, Na, Na, 1970-01-01 00:00:00"},
		{nanUnderNull, meta.IntType, "1, Na"},
	} {
		if got := castText(c.s, c.type_); got != c.want {
			t.Errorf("%v as %v:\nexpected %s\ngot      %s", c.s.DataAsString(), c.type_, c.want, got)
		}
	}

	// A series without such elements does not get nulls.
	if got := NewSeriesFloat64([]float64{1, 2.5}, nil, true, ctx).Cast(meta.Int64Type); got.IsNullable() || got.HasNull() {
		t.Errorf("the result is nullable, but every number fits")
	}
}

// An Ints series has 32 bits on some systems.
func TestCast_NumbersThatDoNotFitInAnInt(t *testing.T) {
	ctx := enchanter.NewContext()
	numbers := []int64{1, math.MaxInt32, math.MinInt32, math.MaxInt32 + 1, math.MinInt32 - 1, math.MaxInt64, math.MinInt64}
	floats, durations, times := []float64{}, []time.Duration{}, []time.Time{}
	for _, v := range numbers {
		floats, durations, times = append(floats, float64(v)), append(durations, time.Duration(v)), append(times, time.Unix(0, v))
	}

	for _, s := range []Series{
		NewSeriesInt64(numbers, nil, true, ctx), NewSeriesFloat64(floats, nil, true, ctx),
		NewSeriesDuration(durations, nil, true, ctx), NewSeriesTime(times, nil, true, ctx),
	} {
		got := s.Cast(meta.IntType)
		for i, v := range numbers {
			fits := int64(int(v)) == v
			if s.Type() == meta.Float64Type && v == math.MaxInt64 {
				fits = false // the float is 2^63
			}
			if got.IsNull(i) == fits || fits && got.Get(i) != int(v) {
				t.Errorf("%v %d as Int: got %v", s.Type(), v, got.DataAsString()[i])
			}
		}
	}
}

// The letters of true and false can be large or small, and the first one is enough. All other
// texts are null. Two regular expressions were compiled for each text, so 100,000 of them took
// almost a second.
func TestCast_TextsToBools(t *testing.T) {
	texts := []string{"true", "TRUE", "tRuE", "t", "T", "false", "FALSE", "f", "F", "", " true", "true\n", "tr", "yes", "1", "0", "fal\u017fe"}
	s := NewSeriesString(texts, nil, true, enchanter.NewContext())
	if got, want := castText(s, meta.BoolType), strings.Repeat("true, ", 5)+strings.Repeat("false, ", 4)+"Na, Na, Na, Na, Na, Na, Na, Na"; got != want {
		t.Errorf("%q:\nexpected %s\ngot      %s", texts, want, got)
	}

	valid := s.Slice(0, 9)
	if allocs := testing.AllocsPerRun(10, func() { valid.Cast(meta.BoolType) }); allocs > 20 {
		t.Errorf("expected no allocations for each text, got %v for 9 texts", allocs)
	}
}

// An int64 has the nanoseconds since 1970 for the years 1677 to 2262. The dates around them
// became other dates: 9999-12-31 was the number of 1816-03-29.
func TestCast_TimesThatDoNotFit(t *testing.T) {
	ctx := enchanter.NewContext()
	first, last := time.Unix(0, math.MinInt64), time.Unix(0, math.MaxInt64)
	s := NewSeriesTime([]time.Time{
		time.Date(1600, 1, 1, 0, 0, 0, 0, time.UTC), first.Add(-1), first, time.Date(2020, 1, 1, 0, 0, 0, 6, time.UTC), last, last.Add(1),
		time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
	}, nil, true, ctx).Sort()

	for type_, want := range map[meta.BaseType]string{
		meta.Int64Type:    "Na, Na, -9223372036854775808, 1577836800000000006, 9223372036854775807, Na, Na",
		meta.DurationType: "Na, Na, -2562047h47m16.854775808s, 438288h0m0.000000006s, 2562047h47m16.854775807s, Na, Na",
	} {
		if got := castText(s, type_); got != want {
			t.Errorf("as %v:\nexpected %s\ngot      %s", type_, want, got)
		}
		if order := s.Cast(type_).SortOrder(); order != enchanter.SORTED_NONE {
			t.Errorf("as %v: there are nulls at the start, but the order is %v", type_, order)
		}
		if order := s.Slice(2, 5).Cast(type_).SortOrder(); order != enchanter.SORTED_ASC {
			t.Errorf("as %v: the times are sorted, but the order is %v", type_, order)
		}
	}

	// A float can be larger than that.
	floats := s.Cast(meta.Float64Type).(Float64s)
	if want := []float64{-11676096000e9, -(1 << 63), -(1 << 63), 1577836800e9, 1 << 63, 1 << 63, 253402214400e9}; fmt.Sprint(floats.Float64s()) != fmt.Sprint(want) || floats.HasNull() {
		t.Errorf("as floats:\nexpected %v\ngot      %v", want, floats.Float64s())
	}
	if floats.SortOrder() != enchanter.SORTED_ASC {
		t.Errorf("as floats: the order is %v", floats.SortOrder())
	}

	// The float is the closest one to the number of nanoseconds, up to the year 2262.
	for i := int64(0); i < 1000; i++ {
		ns := 1234567890123456789 + i*7987654321987654
		if got := NewSeriesTime([]time.Time{time.Unix(0, ns)}, nil, true, ctx).Cast(meta.Float64Type).Get(0); got != float64(ns) {
			t.Errorf("%d nanoseconds as a float: got %v", ns, got)
		}
	}
}

// For the other years, the number of nanoseconds only fits in a float. This is the closest
// float, which was not the case for a quarter of these times. The way back was null.
func TestCast_FarTimesAsFloats(t *testing.T) {
	ctx := enchanter.NewContext()
	r := rand.New(rand.NewSource(1))
	day := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}
	times := []time.Time{day(9999, 12, 31), day(3000, 2, 28), day(1600, 2, 29), day(1, 1, 1)}
	days := len(times)
	times = append(times, day(100000, 1, 1), day(-5000, 1, 1))
	for i := 0; i < 1000; i++ {
		times = append(times,
			time.Unix(9.3e9+r.Int63n(244e9), r.Int63n(1e9)), // the years 2264 to 9999
			time.Unix(-62e9+r.Int63n(50e9), r.Int63n(1e9)),  // the years 5 to 1589
		)
	}

	second := big.NewInt(1e9)
	floats := NewSeriesTime(times, nil, true, ctx).Cast(meta.Float64Type)
	back := floats.Cast(meta.TimeType)
	for i, v := range times {
		ns := new(big.Int).Mul(big.NewInt(v.Unix()), second)
		ns.Add(ns, big.NewInt(int64(v.Nanosecond())))
		want, _ := new(big.Float).SetInt(ns).Float64()
		if floats.IsNull(i) || floats.Get(i) != want {
			t.Errorf("%v as a float: expected %v, got %v", v, want, floats.Get(i))
		}

		exact, _ := big.NewFloat(want).Int(nil)
		seconds, rest := new(big.Int).DivMod(exact, second, new(big.Int))
		if at := time.Unix(seconds.Int64(), rest.Int64()); back.IsNull(i) || !at.Equal(back.Get(i).(time.Time)) {
			t.Errorf("the float %v as a time: expected %v, got %v", want, at.UTC(), back.Get(i))
		} else if i < days && !at.Equal(v) {
			t.Errorf("%v: the float of a day must be exact, got %v", v, at.UTC())
		}
	}

	part := NewSeriesFloat64([]float64{999999999.9999999}, nil, true, ctx) // of a nanosecond
	if got := part.Cast(meta.TimeType).Get(0); got != time.Unix(0, 999999999).UTC() {
		t.Errorf("999999999.9999999 as a time: got %v", got)
	}

	none := NewSeriesFloat64([]float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e300, -1e300}, nil, true, ctx)
	if got := none.Cast(meta.TimeType); got.NullCount() != 5 {
		t.Errorf("numbers that are no time: expected nulls, got %v", got.DataAsString())
	}
}

// A number is a time in UTC. It was a time in the zone of the computer, and the text of the
// same time was another one.
func TestCast_NumbersAreTimesInUTC(t *testing.T) {
	defer func(zone *time.Location) { time.Local = zone }(time.Local)
	time.Local = time.FixedZone("five hours east", 5*3600)

	ctx := enchanter.NewContext()
	times := NewSeriesTime([]time.Time{time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}, nil, true, ctx)
	for _, type_ := range []meta.BaseType{meta.IntType, meta.Int64Type, meta.Float64Type} {
		numbers := times.Cast(type_)
		if numbers.HasNull() {
			continue // an int of 32 bits
		}
		if got := castText(numbers, meta.TimeType); got != "2020-01-02 03:04:05" {
			t.Errorf("as %v and back: expected 2020-01-02 03:04:05, got %s", type_, got)
		}
	}
}
