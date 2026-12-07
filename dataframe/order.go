package dataframe

import (
	"cmp"
	"math"

	"github.com/caerbannogwhite/enchanter/series"
)

// rowComparer returns a function that compares the cells of col at two rows.
// The result is negative when row i comes first in ascending order, positive
// when row j does, and 0 when the cells are equal. The values come first, then
// NaN, then the nulls. OrderBy and the order of the groups both use it.
func rowComparer(col series.Series) func(i, j int) int {
	switch c := col.(type) {
	case series.Bools:
		data := c.Bools()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return compareBool(data[i], data[j]) })
	case series.Ints:
		data := c.Ints()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return cmp.Compare(data[i], data[j]) })
	case series.Int64s:
		data := c.Int64s()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return cmp.Compare(data[i], data[j]) })
	case series.Float64s:
		data := c.Float64s()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return compareFloat(data[i], data[j]) })
	case series.Strings:
		data := c.Interned()
		return nullsLast(c.PackedNullMask(), func(i, j int) int {
			if data[i] == data[j] {
				return 0 // equal strings share a pointer
			}
			return cmp.Compare(*data[i], *data[j])
		})
	case series.Times:
		data := c.Times()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return data[i].Compare(data[j]) })
	case series.Durations:
		data := c.Durations()
		return nullsLast(c.PackedNullMask(), func(i, j int) int { return cmp.Compare(data[i], data[j]) })
	default:
		// NAs: every cell is null.
		return func(i, j int) int { return 0 }
	}
}

// nullsLast extends a comparison of values to the nulls of a bit-packed mask.
// The mask is empty when the column is not nullable.
func nullsLast(mask []uint8, values func(i, j int) int) func(i, j int) int {
	if len(mask) == 0 {
		return values
	}
	return func(i, j int) int {
		iNull := mask[i>>3]&(1<<uint(i%8)) != 0
		jNull := mask[j>>3]&(1<<uint(j%8)) != 0
		if iNull || jNull {
			return compareBool(iNull, jNull)
		}
		return values(i, j)
	}
}

// compareFloat orders NaN after every number. cmp.Compare puts it first.
func compareFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	case a == b:
		return 0
	}
	return compareBool(math.IsNaN(a), math.IsNaN(b))
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	default:
		return 1
	}
}
