package series

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/utils"
)

// Float64s represents a series of floats.
type Float64s struct {
	isNullable bool
	sorted     enchanter.SeriesSortOrder
	data       []float64
	nullMask   []uint8
	tail       *utils.Tail // guards the room behind data and nullMask
	partition  *SeriesFloat64Partition
	ctx        *enchanter.Context
}

// ArrowArray builds and returns a fresh Arrow array from the series data.
// The caller owns the returned array; releasing it is optional under
// GC-backed allocators (see enchanter.Context.Allocator).
func (s Float64s) ArrowArray() arrow.Array {
	return buildArrowFloat64(s.ctx.Allocator, s.data, s.isNullable, s.nullMask)
}

// Get the element at index i as a string.
func (s Float64s) GetAsString(i int) string {
	if s.isNullable && s.IsNull(i) {
		return enchanter.NA_TEXT
	}
	return floatToString(s.data[i])
}

// Set the element at index i. The value v can be any belonging to types:
// int8, int16, int32, int, int64, float32, float64 and the nullable versions of all but
// int32.
func (s Float64s) Set(i int, v any) Series {
	if s.partition != nil {
		return Errors{"Float64s.Set: cannot set values in a grouped series"}
	}

	null := false
	switch val := v.(type) {
	case nil:
		s = s.MakeNullable().(Float64s)
		_ = s.data[i] // a wrong index panics, as it does for a value
		null = true

	case int8:
		s.data[i] = float64(val)

	case int16:
		s.data[i] = float64(val)

	case int:
		s.data[i] = float64(val)

	case int32:
		s.data[i] = float64(val)

	case int64:
		s.data[i] = float64(val)

	case float32:
		s.data[i] = float64(val)

	case float64:
		s.data[i] = val

	case enchanter.NullableInt8:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableInt8).Valid {
			s.data[i] = float64(val.Value)
		} else {
			s.data[i] = 0
			null = true
		}

	case enchanter.NullableInt16:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableInt16).Valid {
			s.data[i] = float64(val.Value)
		} else {
			s.data[i] = 0
			null = true
		}

	case enchanter.NullableInt:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableInt).Valid {
			s.data[i] = float64(val.Value)
		} else {
			s.data[i] = 0
			null = true
		}

	case enchanter.NullableInt64:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableInt64).Valid {
			s.data[i] = float64(val.Value)
		} else {
			s.data[i] = 0
			null = true
		}

	case enchanter.NullableFloat32:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableFloat32).Valid {
			s.data[i] = float64(val.Value)
		} else {
			s.data[i] = 0
			null = true
		}

	case enchanter.NullableFloat64:
		s = s.MakeNullable().(Float64s)
		if v.(enchanter.NullableFloat64).Valid {
			s.data[i] = val.Value
		} else {
			s.data[i] = 0
			null = true
		}

	default:
		return Errors{fmt.Sprintf("Float64s.Set: invalid type %T", v)}
	}

	markNull(s.nullMask, i, null)
	s.sorted = enchanter.SORTED_NONE
	return s
}

////////////////////////			ALL DATA ACCESSORS

// Return the underlying data as a slice of float64.
func (s Float64s) Float64s() []float64 {
	return slices.Clip(s.data)
}

// Return the underlying data as a slice of NullableFloat64.
func (s Float64s) DataAsNullable() any {
	data := make([]enchanter.NullableFloat64, len(s.data))
	for i, v := range s.data {
		data[i] = enchanter.NullableFloat64{Valid: !s.IsNull(i), Value: v}
	}
	return data
}

// Return the underlying data as a slice of strings.
func (s Float64s) DataAsString() []string {
	data := make([]string, len(s.data))
	if s.isNullable {
		for i, v := range s.data {
			if s.IsNull(i) {
				data[i] = enchanter.NA_TEXT
			} else {
				data[i] = floatToString(v)
			}
		}
	} else {
		for i, v := range s.data {
			data[i] = floatToString(v)
		}
	}
	return data
}

// Casts the series to a given type.
func (s Float64s) Cast(t meta.BaseType) Series {
	switch t {
	case meta.BoolType:
		data := make([]bool, len(s.data))
		for i, v := range s.data {
			data[i] = v != 0
		}

		return Bools{
			isNullable: s.isNullable,
			sorted:     enchanter.SORTED_NONE,
			data:       data,
			nullMask:   copyMask(s.nullMask),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.IntType:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, enchanter.SORTED_NONE, floatToInt)
		return Ints{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Int64Type:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, enchanter.SORTED_NONE, floatToInt64)
		return Int64s{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Float64Type:
		return s.Copy()

	case meta.StringType:
		if s.ctx == nil && len(s.data) > 0 {
			return Errors{"Float64s.Cast: a text needs a series with a context"}
		}
		data := make([]*string, len(s.data))
		if s.isNullable {
			for i, v := range s.data {
				if s.IsNull(i) {
					data[i] = s.ctx.StringPool.Put(enchanter.NA_TEXT)
				} else {
					data[i] = s.ctx.StringPool.Put(floatToString(v))
				}
			}
		} else {
			for i, v := range s.data {
				data[i] = s.ctx.StringPool.Put(floatToString(v))
			}
		}

		return Strings{
			isNullable: s.isNullable,
			sorted:     enchanter.SORTED_NONE,
			data:       data,
			nullMask:   copyMask(s.nullMask),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.TimeType:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, enchanter.SORTED_NONE, floatToTime)
		return Times{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.DurationType:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, enchanter.SORTED_NONE, floatToDuration)
		return Durations{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	default:
		return Errors{fmt.Sprintf("Float64s.Cast: invalid type %s", t.String())}
	}
}

////////////////////////			GROUPING OPERATIONS

// A SeriesFloat64Partition is a partition of a Float64s.
// Each key is a hash of a bool value, and each value is a slice of indices
// of the original series that are set to that value.
type SeriesFloat64Partition struct {
	partition    map[int64][]int
	indexToGroup []int
}

func (gp *SeriesFloat64Partition) GetSize() int {
	return len(gp.partition)
}

func (gp *SeriesFloat64Partition) GetMap() map[int64][]int {
	return gp.partition
}

func (s Float64s) Group() Series {

	// Define the worker callback
	worker := func(threadNum, start, end int, map_ map[int64][]int) {
		for i := start; i < end; i++ {
			key := int64(utils.FloatKey(s.data[i]))
			map_[key] = append(map_[key], i)
		}
	}

	// Define the worker callback for nulls
	workerNulls := func(threadNum, start, end int, map_ map[int64][]int, nulls *[]int) {
		for i := start; i < end; i++ {
			if s.IsNull(i) {
				(*nulls) = append((*nulls), i)
			} else {
				key := int64(utils.FloatKey(s.data[i]))
				map_[key] = append(map_[key], i)
			}
		}
	}

	partition := SeriesFloat64Partition{
		partition: seriesGroupBy(
			enchanter.THREADS_NUMBER, enchanter.MINIMUM_PARALLEL_SIZE_2, len(s.data), s.HasNull(),
			worker, workerNulls),
	}

	s.partition = &partition

	return s
}

func (s Float64s) GroupBy(partition SeriesPartition) Series {
	if partition == nil {
		return s
	}

	s.partition = &SeriesFloat64Partition{
		partition: splitGroups(partition.GetMap(), s.IsNull, func(i int) uint64 { return utils.FloatKey(s.data[i]) }),
	}
	return s
}

////////////////////////			SORTING OPERATIONS

func (s Float64s) Less(i, j int) bool {
	if s.isNullable {
		if s.nullMask[i>>3]&(1<<uint(i%8)) > 0 {
			return false
		}
		if s.nullMask[j>>3]&(1<<uint(j%8)) > 0 {
			return true
		}
	}

	// NaN comes after every number.
	a, b := s.data[i], s.data[j]
	return a < b || (math.IsNaN(b) && !math.IsNaN(a))
}

func (s Float64s) Equal(i, j int) bool {
	if s.isNullable {
		if (s.nullMask[i>>3] & (1 << uint(i%8))) > 0 {
			return (s.nullMask[j>>3] & (1 << uint(j%8))) > 0
		}
		if (s.nullMask[j>>3] & (1 << uint(j%8))) > 0 {
			return false
		}
	}

	// In the sort order a NaN equals a NaN, like a null equals a null.
	a, b := s.data[i], s.data[j]
	return a == b || (math.IsNaN(a) && math.IsNaN(b))
}

func (s Float64s) Swap(i, j int) {
	if s.isNullable {
		// i is null, j is not null
		if s.nullMask[i>>3]&(1<<uint(i%8)) > 0 && s.nullMask[j>>3]&(1<<uint(j%8)) == 0 {
			s.nullMask[i>>3] &= ^(1 << uint(i%8))
			s.nullMask[j>>3] |= 1 << uint(j%8)
		} else

		// i is not null, j is null
		if s.nullMask[i>>3]&(1<<uint(i%8)) == 0 && s.nullMask[j>>3]&(1<<uint(j%8)) > 0 {
			s.nullMask[i>>3] |= 1 << uint(i%8)
			s.nullMask[j>>3] &= ^(1 << uint(j%8))
		}
	}

	s.data[i], s.data[j] = s.data[j], s.data[i]
}

// Sort returns a new series with the elements in ascending order, nulls last.
func (s Float64s) Sort() Series {
	s = s.Copy().(Float64s)
	s.partition = nil
	sort.Sort(s)
	s.sorted = enchanter.SORTED_ASC
	return s
}

// SortRev returns a new series with the elements in descending order, nulls
// first.
func (s Float64s) SortRev() Series {
	s = s.Copy().(Float64s)
	s.partition = nil
	sort.Sort(sort.Reverse(s))
	s.sorted = enchanter.SORTED_DESC
	return s
}
