package dataframe

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/caerbannogwhite/enchanter/series"
)

// numberJoinRows gives every row of the two frames a number from 0 to
// count-1. Two rows, of either frame, get the same number exactly when all
// their key cells are equal. A null equals a null and a NaN equals a NaN.
//
// The numbers come from maps keyed by the cell values themselves. A hash of
// several cells is not enough here: different keys can share a hash, and the
// join would then pair rows that have nothing in common.
func numberJoinRows(left, right DataFrame, on []string) (leftIDs, rightIDs []int, count int, err error) {
	nLeft := left.NRows()
	var ids []int

	for k, name := range on {
		codes, nCodes, err := numberCells(left.Col(name), right.Col(name))
		if err != nil {
			return nil, nil, 0, fmt.Errorf("column \"%s\": %w", name, err)
		}
		if k == 0 {
			ids, count = codes, nCodes
			continue
		}

		// Every code is below nCodes, so this combination of the number so
		// far and the code of the new cell is different for different pairs.
		// Both factors are at most the number of rows, so the product fits
		// an int64. It does not fit an int on a 32-bit system.
		numbers := make(map[int64]int, count)
		for i, code := range codes {
			pair := int64(ids[i])*int64(nCodes) + int64(code)
			id, ok := numbers[pair]
			if !ok {
				id = len(numbers)
				numbers[pair] = id
			}
			ids[i] = id
		}
		count = len(numbers)
	}

	return ids[:nLeft], ids[nLeft:], count, nil
}

// numberCells numbers the cells of a, followed by those of b, from 0 to
// count-1 so that equal cells have equal numbers. Both series must have the
// same type.
func numberCells(a, b series.Series) (codes []int, count int, err error) {
	switch a := a.(type) {
	case series.Bools:
		codes, count = numberValues(a, b, a.Bools(), b.(series.Bools).Bools(), sameValue[bool])
	case series.Ints:
		codes, count = numberValues(a, b, a.Ints(), b.(series.Ints).Ints(), sameValue[int])
	case series.Int64s:
		codes, count = numberValues(a, b, a.Int64s(), b.(series.Int64s).Int64s(), sameValue[int64])
	case series.Float64s:
		codes, count = numberValues(a, b, a.Float64s(), b.(series.Float64s).Float64s(), floatKey)
	case series.Strings:
		// Equal strings share a pointer, but only within one context. A frame
		// can hold a column of another one.
		if a.Context() != b.Context() {
			return nil, 0, fmt.Errorf("the keys have different contexts")
		}
		codes, count = numberValues(a, b, a.Interned(), b.(series.Strings).Interned(), sameValue[*string])
	case series.Times:
		codes, count = numberValues(a, b, a.Times(), b.(series.Times).Times(), instantOf)
	case series.Durations:
		codes, count = numberValues(a, b, a.Durations(), b.(series.Durations).Durations(), sameValue[time.Duration])
	case series.NAs:
		codes, count = make([]int, a.Len()+b.Len()), 1
	default:
		return nil, 0, fmt.Errorf("type %v cannot be a join key", a.Type())
	}
	return codes, count, nil
}

// numberValues is numberCells for one type: key turns a value into the map
// key that identifies it.
func numberValues[T any, K comparable](a, b series.Series, aData, bData []T, key func(T) K) (codes []int, count int) {
	codes = make([]int, 0, len(aData)+len(bData))
	numbers := make(map[K]int)
	null := -1

	add := func(s series.Series, data []T) {
		hasNull := s.HasNull()
		for i, v := range data {
			if hasNull && s.IsNull(i) {
				if null == -1 {
					null = count
					count++
				}
				codes = append(codes, null)
				continue
			}
			k := key(v)
			code, ok := numbers[k]
			if !ok {
				code = count
				count++
				numbers[k] = code
			}
			codes = append(codes, code)
		}
	}
	add(a, aData)
	add(b, bData)
	return codes, count
}

func sameValue[T comparable](v T) T { return v }

// floatKey identifies a float by its bits, after giving 0 and -0 one
// representation and every NaN another. A float64 map key would not do: a NaN
// is never equal to itself.
func floatKey(v float64) uint64 {
	switch {
	case v == 0:
		return 0
	case math.IsNaN(v):
		return math.Float64bits(math.NaN())
	}
	return math.Float64bits(v)
}

// instant identifies a point in time whatever its location. UnixNano would
// not do: it wraps around outside the years 1678 to 2262.
type instant struct {
	sec  int64
	nsec int
}

func instantOf(t time.Time) instant { return instant{t.Unix(), t.Nanosecond()} }

// matchJoinRows pairs the rows with equal numbers. Output row i of the join
// holds row leftRows[i] of the left frame and row rightRows[i] of the right
// one, where -1 means no row. The pairs are in the order Join documents.
// rightOnly counts the unmatched right rows at the end of an outer join.
func matchJoinRows(how JoinType, leftIDs, rightIDs []int, count int) (leftRows, rightRows []int, rightOnly int) {
	if how == JoinRight {
		// A right join is a left join seen from the other side.
		rightRows, leftRows, _ = matchJoinRows(JoinLeft, rightIDs, leftIDs, count)
		return leftRows, rightRows, 0
	}

	// List the right rows by number: the rows with number k are
	// rows[start[k]:start[k+1]], in ascending order.
	start := make([]int, count+1)
	for _, id := range rightIDs {
		start[id+1]++
	}
	for k := 0; k < count; k++ {
		start[k+1] += start[k]
	}
	rows := make([]int, len(rightIDs))
	next := slices.Clone(start)
	for row, id := range rightIDs {
		rows[next[id]] = row
		next[id]++
	}

	leftRows = make([]int, 0, len(leftIDs))
	rightRows = make([]int, 0, len(leftIDs))
	inLeft := make([]bool, count)
	for row, id := range leftIDs {
		inLeft[id] = true
		matches := rows[start[id]:start[id+1]]
		for _, match := range matches {
			leftRows = append(leftRows, row)
			rightRows = append(rightRows, match)
		}
		if len(matches) == 0 && how != JoinInner {
			leftRows = append(leftRows, row)
			rightRows = append(rightRows, -1)
		}
	}

	if how == JoinOuter {
		for row, id := range rightIDs {
			if !inLeft[id] {
				leftRows = append(leftRows, -1)
				rightRows = append(rightRows, row)
				rightOnly++
			}
		}
	}
	return leftRows, rightRows, rightOnly
}
