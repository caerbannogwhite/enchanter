package series

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/utils"
)

// Times represents a datetime series.
type Times struct {
	isNullable bool
	sorted     enchanter.SeriesSortOrder
	data       []time.Time
	nullMask   []uint8
	tail       *utils.Tail // guards the room behind data and nullMask
	partition  *SeriesTimePartition
	ctx        *enchanter.Context
	timeFormat string
}

// ArrowArray builds and returns a fresh Arrow array from the series data.
// The caller owns the returned array; releasing it is optional under
// GC-backed allocators (see enchanter.Context.Allocator).
func (s Times) ArrowArray() arrow.Array {
	return buildArrowTimestamp(s.ctx.Allocator, s.data, s.isNullable, s.nullMask)
}

// GetTimeFormat returns the format the elements are printed with. A series
// without a format of its own uses the one of the context.
func (s Times) GetTimeFormat() string {
	switch {
	case s.timeFormat != "":
		return s.timeFormat
	case s.ctx == nil:
		return enchanter.DATE_TIME_FORMAT
	}
	return s.ctx.GetDateTimeFormat()
}

// SetTimeFormat returns the series with another format to print the elements
// with. Operations on the result keep the format.
func (s Times) SetTimeFormat(format string) Series {
	s.timeFormat = format
	return s
}

// Get the element at index i as a string.
func (s Times) GetAsString(i int) string {
	if s.isNullable && s.nullMask[i>>3]&(1<<uint(i%8)) != 0 {
		return enchanter.NA_TEXT
	}
	return s.data[i].Format(s.GetTimeFormat())
}

// Set the element at index i. The value v must be of type time.Time or NullableTime.
func (s Times) Set(i int, v any) Series {
	if s.partition != nil {
		return Errors{"Times.Set: cannot set values on a grouped Series"}
	}

	null := false
	switch v := v.(type) {
	case nil:
		s = s.MakeNullable().(Times)
		_ = s.data[i] // a wrong index panics, as it does for a value
		null = true

	case time.Time:
		s.data[i] = v

	case enchanter.NullableTime:
		s = s.MakeNullable().(Times)
		if v.Valid {
			s.data[i] = v.Value
		} else {
			s.data[i] = time.Time{}
			null = true
		}

	default:
		return Errors{fmt.Sprintf("Times.Set: invalid type %T", v)}
	}

	markNull(s.nullMask, i, null)
	s.sorted = enchanter.SORTED_NONE
	return s
}

////////////////////////			ALL DATA ACCESSORS

// Return the underlying data as a slice of time.Time.
func (s Times) Times() []time.Time {
	return slices.Clip(s.data)
}

// Return the underlying data as a slice of NullableTime.
func (s Times) DataAsNullable() any {
	data := make([]enchanter.NullableTime, len(s.data))
	for i, v := range s.data {
		data[i] = enchanter.NullableTime{Valid: !s.IsNull(i), Value: v}
	}
	return data
}

// Return the underlying data as a slice of strings.
func (s Times) DataAsString() []string {
	format := s.GetTimeFormat()
	data := make([]string, len(s.data))
	if s.isNullable {
		for i, v := range s.data {
			if s.IsNull(i) {
				data[i] = enchanter.NA_TEXT
			} else {
				data[i] = v.Format(format)
			}
		}
	} else {
		for i, v := range s.data {
			data[i] = v.Format(format)
		}
	}
	return data
}

// Casts the series to a given type.
func (s Times) Cast(t meta.BaseType) Series {
	switch t {
	case meta.BoolType:
		return Errors{fmt.Sprintf("Times.Cast: cannot cast to %s", t.String())}

	case meta.IntType:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, s.sorted, timeToInt)
		return Ints{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Int64Type:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, s.sorted, timeToInt64)
		return Int64s{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Float64Type:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, s.sorted, timeToFloat)
		return Float64s{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.StringType:
		if s.ctx == nil && len(s.data) > 0 {
			return Errors{"Times.Cast: a text needs a series with a context"}
		}
		format := s.GetTimeFormat()
		data := make([]*string, len(s.data))
		if s.isNullable {
			for i, v := range s.data {
				if s.IsNull(i) {
					data[i] = s.ctx.StringPool.Put(enchanter.NA_TEXT)
				} else {
					data[i] = s.ctx.StringPool.Put(v.Format(format))
				}
			}
		} else {
			for i, v := range s.data {
				data[i] = s.ctx.StringPool.Put(v.Format(format))
			}
		}

		// The text is not in the order of the values.
		return Strings{
			isNullable: s.isNullable,
			sorted:     enchanter.SORTED_NONE,
			data:       data,
			nullMask:   copyMask(s.nullMask),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.TimeType:
		return s.Copy()

	case meta.DurationType:
		data, isNullable, nullMask, sorted := castElements(s.data, s.isNullable, s.nullMask, s.sorted, timeToDuration)
		return Durations{
			isNullable: isNullable,
			sorted:     sorted,
			data:       data,
			nullMask:   nullMask,
			partition:  nil,
			ctx:        s.ctx,
		}

	default:
		return Errors{fmt.Sprintf("Times.Cast: invalid type %T", t)}
	}
}

////////////////////////			GROUPING OPERATIONS

// A SeriesTimePartition is a partition of a Times.
// Each key is a hash of a bool value, and each value is a slice of indices
// of the original series that are set to that value.
type SeriesTimePartition struct {
	partition map[int64][]int
}

func (gp *SeriesTimePartition) GetSize() int {
	return len(gp.partition)
}

func (gp *SeriesTimePartition) GetMap() map[int64][]int {
	return gp.partition
}

func (s Times) Group() Series {

	// Define the worker callback
	worker := func(threadNum, start, end int, map_ map[int64][]int) {
		for i := start; i < end; i++ {
			map_[s.data[i].UnixNano()] = append(map_[s.data[i].UnixNano()], i)
		}
	}

	// Define the worker callback for nulls
	workerNulls := func(threadNum, start, end int, map_ map[int64][]int, nulls *[]int) {
		for i := start; i < end; i++ {
			if s.IsNull(i) {
				(*nulls) = append((*nulls), i)
			} else {
				map_[s.data[i].UnixNano()] = append(map_[s.data[i].UnixNano()], i)
			}
		}
	}

	partition := SeriesTimePartition{
		partition: seriesGroupBy(
			enchanter.THREADS_NUMBER, enchanter.MINIMUM_PARALLEL_SIZE_1, s.Len(), s.HasNull(),
			worker, workerNulls),
	}

	s.partition = &partition

	return s
}

func (s Times) GroupBy(partition SeriesPartition) Series {
	if partition == nil {
		return s
	}

	s.partition = &SeriesTimePartition{
		partition: splitGroups(partition.GetMap(), s.IsNull, func(i int) int64 { return s.data[i].UnixNano() }),
	}
	return s
}

////////////////////////			SORTING OPERATIONS

func (s Times) Less(i, j int) bool {
	if s.isNullable {
		if s.nullMask[i>>3]&(1<<uint(i%8)) > 0 {
			return false
		}
		if s.nullMask[j>>3]&(1<<uint(j%8)) > 0 {
			return true
		}
	}
	return s.data[i].Compare(s.data[j]) < 0
}

func (s Times) Equal(i, j int) bool {
	if s.isNullable {
		if (s.nullMask[i>>3] & (1 << uint(i%8))) > 0 {
			return (s.nullMask[j>>3] & (1 << uint(j%8))) > 0
		}
		if (s.nullMask[j>>3] & (1 << uint(j%8))) > 0 {
			return false
		}
	}

	// Not ==, which also compares the locations.
	return s.data[i].Equal(s.data[j])
}

func (s Times) Swap(i, j int) {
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
func (s Times) Sort() Series {
	s = s.Copy().(Times)
	s.partition = nil
	sort.Sort(s)
	s.sorted = enchanter.SORTED_ASC
	return s
}

// SortRev returns a new series with the elements in descending order, nulls
// first.
func (s Times) SortRev() Series {
	s = s.Copy().(Times)
	s.partition = nil
	sort.Sort(sort.Reverse(s))
	s.sorted = enchanter.SORTED_DESC
	return s
}
