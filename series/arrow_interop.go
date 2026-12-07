package series

import (
	"fmt"
	"math"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/caerbannogwhite/enchanter"
)

// ArrowArrayToSeries converts an Arrow array into the corresponding enchanter Series
// type. The array's data is materialized (copied) into Go slices; no reference to
// the input array is retained, so the caller keeps ownership and may Release it
// as soon as this function returns.
//
// A number that does not fit in the type of the series is an error. This is a uint64
// above the largest int64, or a duration of more than 292 years.
func ArrowArrayToSeries(arr arrow.Array, ctx *enchanter.Context) Series {
	if arr == nil {
		return Errors{"ArrowArrayToSeries: nil array"}
	}

	n := arr.Len()

	// Build enchanter null mask from Arrow validity bitmap.
	var isNullable bool
	var nullMask []uint8
	if arr.NullN() > 0 {
		isNullable = true
		nbytes := (n + 7) / 8
		nullMask = make([]uint8, nbytes)
		for i := 0; i < n; i++ {
			if arr.IsNull(i) {
				nullMask[i>>3] |= 1 << uint(i%8)
			}
		}
	} else {
		nullMask = make([]uint8, 0)
	}

	switch a := arr.(type) {
	case *array.Boolean:
		data := make([]bool, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = a.Value(i)
			}
		}
		return Bools{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Int64:
		data := make([]int64, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = a.Value(i)
			}
		}
		return Int64s{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Int32:
		data := make([]int, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int(a.Value(i))
			}
		}
		return Ints{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Int16:
		data := make([]int, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int(a.Value(i))
			}
		}
		return Ints{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Int8:
		data := make([]int, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int(a.Value(i))
			}
		}
		return Ints{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Uint64:
		data := make([]int64, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				if a.Value(i) > math.MaxInt64 {
					return Errors{fmt.Sprintf("ArrowArrayToSeries: %d does not fit in an int64", a.Value(i))}
				}
				data[i] = int64(a.Value(i))
			}
		}
		return Int64s{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Uint32:
		data := make([]int64, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int64(a.Value(i))
			}
		}
		return Int64s{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Uint16:
		data := make([]int, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int(a.Value(i))
			}
		}
		return Ints{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Uint8:
		data := make([]int, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = int(a.Value(i))
			}
		}
		return Ints{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Float32:
		data := make([]float64, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = float64(a.Value(i))
			}
		}
		return Float64s{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Float64:
		data := make([]float64, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = a.Value(i)
			}
		}
		return Float64s{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.String:
		data := make([]*string, n)
		for i := 0; i < n; i++ {
			if a.IsNull(i) {
				data[i] = ctx.StringPool.Put(enchanter.NA_TEXT)
			} else {
				data[i] = ctx.StringPool.Put(a.Value(i))
			}
		}
		return Strings{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.LargeString:
		data := make([]*string, n)
		for i := 0; i < n; i++ {
			if a.IsNull(i) {
				data[i] = ctx.StringPool.Put(enchanter.NA_TEXT)
			} else {
				data[i] = ctx.StringPool.Put(a.Value(i))
			}
		}
		return Strings{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Timestamp:
		data := make([]time.Time, n)
		unit := a.DataType().(*arrow.TimestampType).Unit
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = timestampToTime(int64(a.Value(i)), unit)
			}
		}
		return Times{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
			timeFormat: ctx.GetDateTimeFormat(),
		}

	case *array.Duration:
		data := make([]time.Duration, n)
		unit := a.DataType().(*arrow.DurationType).Unit
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				v := time.Duration(a.Value(i))
				data[i] = v * unit.Multiplier()
				if data[i]/unit.Multiplier() != v {
					return Errors{fmt.Sprintf("ArrowArrayToSeries: a duration of %d%v does not fit in nanoseconds", v, unit)}
				}
			}
		}
		return Durations{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
		}

	case *array.Date32:
		data := make([]time.Time, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = a.Value(i).ToTime()
			}
		}
		return Times{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
			timeFormat: ctx.GetDateTimeFormat(),
		}

	case *array.Date64:
		data := make([]time.Time, n)
		for i := 0; i < n; i++ {
			if !a.IsNull(i) {
				data[i] = a.Value(i).ToTime()
			}
		}
		return Times{
			isNullable: isNullable,
			data:       data,
			nullMask:   nullMask,
			ctx:        ctx,
			timeFormat: ctx.GetDateTimeFormat(),
		}

	case *array.Null:
		return NewSeriesNA(n, ctx)

	default:
		return Errors{"ArrowArrayToSeries: unsupported Arrow type " + arr.DataType().Name()}
	}
}

// timestampToTime converts an Arrow timestamp value to time.Time based on the unit.
// The result is in UTC, like the times the other readers return, so it does not
// depend on the time zone of the machine.
func timestampToTime(v int64, unit arrow.TimeUnit) time.Time {
	switch unit {
	case arrow.Second:
		return time.Unix(v, 0).UTC()
	case arrow.Millisecond:
		return time.UnixMilli(v).UTC()
	case arrow.Microsecond:
		return time.UnixMicro(v).UTC()
	default:
		return time.Unix(0, v).UTC()
	}
}
