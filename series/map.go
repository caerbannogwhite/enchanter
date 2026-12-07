package series

import (
	"fmt"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/utils"
)

// mapSeries returns a series with the results of f, which it calls once for each element
// of s. f returns the value for the element at i, and if it is null. The value of a null
// can be nil. The first other value decides the type of the series. When it is a time, the
// series gets the given format.
func mapSeries(name string, s Series, timeFormat string, f func(i int) (any, bool)) Series {
	n, ctx, isNullable := s.Len(), s.Context(), s.IsNullable()
	if n == 0 {
		return s
	}

	start := 0
	first, isNull := f(0)
	for first == nil && isNull {
		if start++; start == n {
			return NewSeriesNA(n, ctx)
		}
		first, isNull = f(start)
	}

	nullMask := make([]uint8, 0)
	if isNullable {
		nullMask = utils.BinVecInit(n, false)
	}
	for i := 0; i < start; i++ {
		nullMask[i>>3] |= 1 << uint(i%8)
	}

	// fill stores the values in the data of the result. set returns false for a value that
	// has another type.
	fill := func(result Series, set func(i int, v any) bool) Series {
		v := first
		for i := start; ; v, isNull = f(i) {
			if !set(i, v) && (v != nil || !isNull) {
				return Errors{fmt.Sprintf("%s: the result for element %d is of type %T, the first one is of type %T", name, i, v, first)}
			}
			if isNull {
				nullMask[i>>3] |= 1 << uint(i%8)
			}
			if i++; i == n {
				return result
			}
		}
	}

	switch first.(type) {
	case bool:
		data := make([]bool, n)
		return fill(Bools{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, setter(data))

	case int:
		data := make([]int, n)
		return fill(Ints{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, setter(data))

	case int64:
		data := make([]int64, n)
		return fill(Int64s{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, setter(data))

	case float64:
		data := make([]float64, n)
		return fill(Float64s{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, setter(data))

	case string:
		if ctx == nil {
			return Errors{name + ": a text needs a series with a context"}
		}
		data := make([]*string, n)
		na := ctx.StringPool.Put(enchanter.NA_TEXT)
		for i := 0; i < start; i++ {
			data[i] = na
		}
		return fill(Strings{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, func(i int, v any) bool {
			text, ok := v.(string)
			if data[i] = na; ok {
				data[i] = ctx.StringPool.Put(text)
			}
			return ok
		})

	case time.Time:
		data := make([]time.Time, n)
		return fill(Times{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx, timeFormat: timeFormat}, setter(data))

	case time.Duration:
		data := make([]time.Duration, n)
		return fill(Durations{isNullable: isNullable, data: data, nullMask: nullMask, ctx: ctx}, setter(data))
	}
	return Errors{fmt.Sprintf("%s: Unsupported type %T", name, first)}
}

// setter returns a function that stores a value in data if it has the right type.
func setter[T any](data []T) func(i int, v any) bool {
	return func(i int, v any) (ok bool) {
		data[i], ok = v.(T)
		return ok
	}
}
