package series

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

func TestArrowArrayToSeriesFloat64(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewFloat64Builder(alloc)
	defer builder.Release()
	builder.AppendValues([]float64{1.5, 2.5, 3.5}, nil)
	arr := builder.NewFloat64Array()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	if s.Len() != 3 {
		t.Fatalf("expected len 3, got %d", s.Len())
	}
	if s.Type() != meta.Float64Type {
		t.Fatalf("expected Float64Type, got %v", s.Type())
	}
	f := s.(Float64s)
	if f.data[0] != 1.5 || f.data[1] != 2.5 || f.data[2] != 3.5 {
		t.Errorf("values mismatch: %v", f.data)
	}
	if s.IsNullable() {
		t.Error("should not be nullable")
	}
}

func TestArrowArrayToSeriesFloat64Nullable(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewFloat64Builder(alloc)
	defer builder.Release()
	builder.Append(1.0)
	builder.AppendNull()
	builder.Append(3.0)
	arr := builder.NewFloat64Array()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Len() != 3 {
		t.Fatalf("expected len 3, got %d", s.Len())
	}
	if !s.IsNullable() {
		t.Fatal("should be nullable")
	}
	if s.NullCount() != 1 {
		t.Fatalf("expected 1 null, got %d", s.NullCount())
	}
	if !s.IsNull(1) {
		t.Error("index 1 should be null")
	}
}

func TestArrowArrayToSeriesInt64(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewInt64Builder(alloc)
	defer builder.Release()
	builder.AppendValues([]int64{10, 20, 30}, nil)
	arr := builder.NewInt64Array()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.Int64Type {
		t.Fatalf("expected Int64Type, got %v", s.Type())
	}
	i64 := s.(Int64s)
	if i64.data[0] != 10 || i64.data[1] != 20 || i64.data[2] != 30 {
		t.Errorf("values mismatch: %v", i64.data)
	}
}

func TestArrowArrayToSeriesBool(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewBooleanBuilder(alloc)
	defer builder.Release()
	builder.AppendValues([]bool{true, false, true}, nil)
	arr := builder.NewBooleanArray()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.BoolType {
		t.Fatalf("expected BoolType, got %v", s.Type())
	}
	b := s.(Bools)
	if b.data[0] != true || b.data[1] != false || b.data[2] != true {
		t.Errorf("values mismatch: %v", b.data)
	}
}

func TestArrowArrayToSeriesString(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewStringBuilder(alloc)
	defer builder.Release()
	builder.AppendValues([]string{"hello", "world"}, nil)
	arr := builder.NewStringArray()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.StringType {
		t.Fatalf("expected StringType, got %v", s.Type())
	}
	if s.Len() != 2 {
		t.Fatalf("expected len 2, got %d", s.Len())
	}
	str := s.(Strings)
	if *str.data[0] != "hello" || *str.data[1] != "world" {
		t.Errorf("values mismatch: %v %v", *str.data[0], *str.data[1])
	}
}

func TestArrowArrayToSeriesTimestamp(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	t1 := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2024, 6, 15, 12, 30, 0, 0, time.UTC)

	builder := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
	defer builder.Release()
	builder.Append(arrow.Timestamp(t1.UnixNano()))
	builder.Append(arrow.Timestamp(t2.UnixNano()))
	arr := builder.NewTimestampArray()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.TimeType {
		t.Fatalf("expected TimeType, got %v", s.Type())
	}
	ts := s.(Times)
	if !ts.data[0].Equal(t1) {
		t.Errorf("time 0: expected %v, got %v", t1, ts.data[0])
	}
	if !ts.data[1].Equal(t2) {
		t.Errorf("time 1: expected %v, got %v", t2, ts.data[1])
	}
}

func TestArrowArrayToSeriesDuration(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	d1 := 5 * time.Second
	d2 := 100 * time.Millisecond

	builder := array.NewDurationBuilder(alloc, &arrow.DurationType{Unit: arrow.Nanosecond})
	defer builder.Release()
	builder.Append(arrow.Duration(d1.Nanoseconds()))
	builder.Append(arrow.Duration(d2.Nanoseconds()))
	arr := builder.NewDurationArray()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.DurationType {
		t.Fatalf("expected DurationType, got %v", s.Type())
	}
	ds := s.(Durations)
	if ds.data[0] != d1 {
		t.Errorf("duration 0: expected %v, got %v", d1, ds.data[0])
	}
	if ds.data[1] != d2 {
		t.Errorf("duration 1: expected %v, got %v", d2, ds.data[1])
	}
}

func TestArrowArrayToSeriesNull(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	builder := array.NewNullBuilder(alloc)
	defer builder.Release()
	builder.AppendNull()
	builder.AppendNull()
	builder.AppendNull()
	arr := builder.NewNullArray()
	defer arr.Release()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Type() != meta.NullType {
		t.Fatalf("expected NullType, got %v", s.Type())
	}
	if s.Len() != 3 {
		t.Fatalf("expected len 3, got %d", s.Len())
	}
}

func TestArrowArrayToSeriesRoundTrip(t *testing.T) {
	ctx := enchanter.NewContext()

	// Create a series, convert to Arrow, convert back
	orig := NewSeriesFloat64([]float64{1.1, 2.2, 3.3}, nil, false, ctx)
	arr := orig.ArrowArray()

	s := ArrowArrayToSeries(arr, ctx)
	if s.Len() != 3 {
		t.Fatalf("expected len 3, got %d", s.Len())
	}
	f := s.(Float64s)
	if f.data[0] != 1.1 || f.data[1] != 2.2 || f.data[2] != 3.3 {
		t.Errorf("round-trip values mismatch: %v", f.data)
	}
}

// A number that does not fit in the type of the series is an error. It became another
// number, such as -1 for the largest uint64.
func TestArrowArrayToSeries_NumbersThatDoNotFit(t *testing.T) {
	ctx := enchanter.NewContext()

	// The array has null, 1, v and null. The values below the nulls do not matter.
	uints := func(v uint64) arrow.Array {
		b := array.NewUint64Builder(memory.DefaultAllocator)
		defer b.Release()
		b.AppendValues([]uint64{math.MaxUint64, 1, v, math.MaxUint64}, []bool{false, true, true, false})
		return b.NewArray()
	}
	durations := func(unit arrow.TimeUnit, v arrow.Duration) arrow.Array {
		b := array.NewDurationBuilder(memory.DefaultAllocator, &arrow.DurationType{Unit: unit})
		defer b.Release()
		b.AppendValues([]arrow.Duration{math.MaxInt64, 1, v, math.MinInt64}, []bool{false, true, true, false})
		return b.NewArray()
	}

	for _, c := range []struct {
		arr  arrow.Array
		want any // a string for a part of the error
	}{
		{uints(math.MaxInt64), int64(math.MaxInt64)},
		{uints(math.MaxInt64 + 1), "9223372036854775808"},
		{uints(math.MaxUint64), "18446744073709551615"},

		{durations(arrow.Second, 9223372036), 9223372036 * time.Second},
		{durations(arrow.Second, -9223372036), -9223372036 * time.Second},
		{durations(arrow.Second, 9223372037), "9223372037"},
		{durations(arrow.Second, -9223372037), "-9223372037"},
		{durations(arrow.Second, 200_000*24*60*60), "17280000000"}, // 200,000 days
		{durations(arrow.Second, math.MinInt64), "-9223372036854775808"},
		{durations(arrow.Millisecond, 9223372036854), 9223372036854 * time.Millisecond},
		{durations(arrow.Millisecond, 9223372036855), "9223372036855"},
		{durations(arrow.Microsecond, 9223372036854775), 9223372036854775 * time.Microsecond},
		{durations(arrow.Microsecond, 9223372036854776), "9223372036854776"},
		{durations(arrow.Nanosecond, math.MaxInt64), time.Duration(math.MaxInt64)},
		{durations(arrow.Nanosecond, math.MinInt64), time.Duration(math.MinInt64)},
	} {
		s := ArrowArrayToSeries(c.arr, ctx)
		if part, ok := c.want.(string); ok {
			if s.Err() == nil {
				t.Errorf("%v: expected an error, got %v", c.arr, s.Get(2))
			} else if !strings.Contains(s.Err().Error(), part) {
				t.Errorf("%v: expected %s in the error, got %v", c.arr, part, s.Err())
			}
		} else if s.Err() != nil {
			t.Errorf("%v: %v", c.arr, s.Err())
		} else if s.Get(2) != c.want || !s.IsNull(0) || s.IsNull(1) || !s.IsNull(3) {
			t.Errorf("%v: expected %v, got %v", c.arr, c.want, s.DataAsString())
		}
		c.arr.Release()
	}
}

// overwriting is an allocator that writes over the memory it gets back, as other users of
// the memory do.
type overwriting struct{ memory.Allocator }

func (a overwriting) Free(b []byte) {
	for i := range b {
		b[i] = '#'
	}
	a.Allocator.Free(b)
}

// A series does not depend on the memory of the Arrow array that it was made from. The
// texts did, and changed when the array was released.
func TestArrowArrayToSeries_AfterRelease(t *testing.T) {
	pool := overwriting{memory.NewGoAllocator()}
	stringBuilder, largeBuilder := array.NewStringBuilder(pool), array.NewLargeStringBuilder(pool)
	for _, b := range []interface {
		array.Builder
		Append(string)
	}{stringBuilder, largeBuilder} {
		b.Append("alpha")
		b.AppendNull()
		b.Append("beta")
	}
	intBuilder := array.NewInt64Builder(pool)
	intBuilder.AppendValues([]int64{1, 2, 3}, []bool{true, false, true})

	for want, builders := range map[string][]array.Builder{"[alpha Na beta]": {stringBuilder, largeBuilder}, "[1 Na 3]": {intBuilder}} {
		for _, b := range builders {
			ctx := enchanter.NewContext() // the texts must not be in the pool yet
			arr := b.NewArray()
			s := ArrowArrayToSeries(arr, ctx)
			arr.Release()
			b.Release()
			if got := fmt.Sprint(s.DataAsString()); got != want {
				t.Errorf("%v: expected %s after the release, got %s", b.Type(), want, got)
			}
			if want[1] == 'a' && fmt.Sprint(s.Eq("alpha").(Bools).Bools()) != "[true false false]" {
				t.Errorf("%v: the text is not found after the release", b.Type())
			}
		}
	}
}
