package series

import (
	"math"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/utils"
)

// castElements converts each element for a cast. convert returns false for an element that
// has no value of the new type, which becomes null. The other results are for the fields of
// the new series. The given order only stays when there is no new null.
func castElements[F, T any](
	from []F, isNullable bool, nullMask []uint8, sorted enchanter.SeriesSortOrder, convert func(v F) (T, bool),
) ([]T, bool, []uint8, enchanter.SeriesSortOrder) {
	data := make([]T, len(from))
	nullMask = copyMask(nullMask)
	for i, v := range from {
		var ok bool
		if data[i], ok = convert(v); ok {
			continue
		}
		if !isNullable {
			isNullable, nullMask = true, utils.BinVecInit(len(from), false)
		}
		nullMask[i>>3] |= 1 << uint(i%8)
		sorted = enchanter.SORTED_NONE
	}
	return data, isNullable, nullMask, sorted
}

func int64ToInt(v int64) (int, bool) {
	return int(v), int64(int(v)) == v
}

// int64ToTime returns the time with the given number of nanoseconds since 1970.
func int64ToTime(v int64) time.Time {
	return time.Unix(0, v).UTC()
}

func floatToInt64(v float64) (int64, bool) {
	if !(v >= math.MinInt64 && v < -math.MinInt64) { // also for NaN
		return 0, false
	}
	return int64(v), true
}

func floatToInt(v float64) (int, bool) {
	n, ok := floatToInt64(v)
	i, fits := int64ToInt(n)
	return i, ok && fits
}

// floatToTime returns the time with the given number of nanoseconds since 1970.
func floatToTime(v float64) (time.Time, bool) {
	seconds := math.Trunc(v / 1e9)
	if !(math.Abs(seconds) < 1<<62) { // also for NaN
		return time.Time{}, false
	}
	return time.Unix(int64(seconds), int64(math.FMA(seconds, -1e9, v))).UTC(), true
}

func floatToDuration(v float64) (time.Duration, bool) {
	n, ok := floatToInt64(v)
	return time.Duration(n), ok
}

// timeToInt64 returns the nanoseconds since 1970. They fit for the years 1677 to 2262.
func timeToInt64(v time.Time) (int64, bool) {
	n := v.UnixNano()
	if !time.Unix(0, n).Equal(v) {
		return 0, false
	}
	return n, true
}

func timeToInt(v time.Time) (int, bool) {
	n, ok := timeToInt64(v)
	i, fits := int64ToInt(n)
	return i, ok && fits
}

func timeToFloat(v time.Time) (float64, bool) {
	if n, ok := timeToInt64(v); ok {
		return float64(n), true
	}
	return math.FMA(float64(v.Unix()), 1e9, float64(v.Nanosecond())), true // rounds only once
}

func timeToDuration(v time.Time) (time.Duration, bool) {
	n, ok := timeToInt64(v)
	return time.Duration(n), ok
}

func durationToInt(v time.Duration) (int, bool) {
	return int64ToInt(int64(v))
}
