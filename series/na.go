package series

import (
	"fmt"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/utils"
)

// NAs represents a series with no data.
type NAs struct {
	size      int
	partition *SeriesNAPartition
	ctx       *enchanter.Context
}

// Return the context of the series.
func (s NAs) Context() *enchanter.Context {
	return s.ctx
}

// Returns the length of the series.
func (s NAs) Len() int {
	return s.size
}

// Returns if the series is grouped.
func (s NAs) IsGrouped() bool {
	return s.partition != nil
}

// Returns if the series admits null values.
func (s NAs) IsNullable() bool {
	return true
}

func (s NAs) SortOrder() enchanter.SeriesSortOrder {
	return enchanter.SORTED_ASC
}

// Err returns the error carried by the series: always nil, an NAs
// series is never in an error state.
func (s NAs) Err() error {
	return nil
}

// Makes the series nullable.
func (s NAs) MakeNullable() Series {
	return s
}

// Make the series non-nullable.
func (s NAs) MakeNonNullable() Series {
	return s
}

// Returns the type of the series.
func (s NAs) Type() meta.BaseType {
	return meta.NullType
}

// Returns the type and cardinality of the series.
func (s NAs) TypeCard() meta.BaseTypeCard {
	return meta.BaseTypeCard{Base: meta.NullType, Card: s.Len()}
}

// Returns if the series has null values.
func (s NAs) HasNull() bool {
	return true
}

// Returns the number of null values in the series.
func (s NAs) NullCount() int {
	return s.size
}

// Returns if the element at index i is null.
func (s NAs) IsNull(i int) bool {
	return true
}

// Returns the null mask of the series.
func (s NAs) NullMask() []bool {
	nullMask := make([]bool, s.size)
	for i := 0; i < s.size; i++ {
		nullMask[i] = true
	}
	return nullMask
}

// Sets the null mask of the series.
func (s NAs) SetNullMask(mask []bool) Series {
	return s
}

// Get the element at index i.
func (s NAs) Get(i int) any {
	return nil
}

func (s NAs) GetAsString(i int) string {
	return enchanter.NA_TEXT
}

// Set the element at index i.
func (s NAs) Set(i int, v any) Series {
	return s
}

// Slice returns the elements in the half-open interval [start, end).
func (s NAs) Slice(start, end int) Series {
	if start < 0 || end < start || end > s.size {
		return Errors{fmt.Sprintf("NAs.Slice: invalid interval [%d, %d) for a series of length %d", start, end, s.size)}
	}
	return NAs{size: end - start, ctx: s.ctx}
}

// TakeIndices returns the elements at the given indices: every element
// is null, so only the count matters.
func (s NAs) TakeIndices(indices []int) Series {
	for _, v := range indices {
		if v < 0 || v >= s.size {
			return Errors{fmt.Sprintf("NAs.TakeIndices: index %d is out of range", v)}
		}
	}
	return NAs{size: len(indices), ctx: s.ctx}
}

// Append returns the series with elements added at the end. The result has the
// type of the elements. nil and another NAs series add nulls.
func (s NAs) Append(v any) Series {
	if s.partition != nil {
		return Errors{"NAs.Append: cannot append values to a grouped series"}
	}

	var t meta.BaseType
	switch v := v.(type) {
	case nil:
		s.size++
		return s
	case NAs:
		s.size += v.size
		return s

	case bool, []bool, enchanter.NullableBool, []enchanter.NullableBool, Bools:
		t = meta.BoolType
	case int, []int, enchanter.NullableInt, []enchanter.NullableInt, Ints:
		t = meta.IntType
	case int64, []int64, enchanter.NullableInt64, []enchanter.NullableInt64, Int64s:
		t = meta.Int64Type
	case float64, []float64, enchanter.NullableFloat64, []enchanter.NullableFloat64, Float64s:
		t = meta.Float64Type
	case string, []string, Strings:
		t = meta.StringType
	case enchanter.NullableString:
		return s.Append([]enchanter.NullableString{v})
	case []enchanter.NullableString:
		// The constructor stores the NA text under the nulls.
		data := make([]string, len(v))
		nulls := make([]bool, len(v))
		for i, e := range v {
			data[i], nulls[i] = e.Value, !e.Valid
		}
		return s.Append(NewSeriesString(data, nulls, false, s.ctx))
	case time.Time, []time.Time, enchanter.NullableTime, []enchanter.NullableTime, Times:
		t = meta.TimeType
	case time.Duration, []time.Duration, enchanter.NullableDuration, []enchanter.NullableDuration, Durations:
		t = meta.DurationType
	default:
		return Errors{fmt.Sprintf("NAs.Append: invalid type %T", v)}
	}
	return s.Cast(t).Append(v)
}

// All-data accessors.

// Returns the actual data of the series.
func (s NAs) Data() any {
	return make([]bool, s.size)
}

// Returns the nullable data of the series.
func (s NAs) DataAsNullable() any {
	return make([]enchanter.NullableBool, s.size)
}

// Returns the data of the series as a slice of strings.
func (s NAs) DataAsString() []string {
	data := make([]string, s.size)
	for i := 0; i < s.size; i++ {
		data[i] = enchanter.NA_TEXT
	}
	return data
}

// Casts the series to a given type.
func (s NAs) Cast(t meta.BaseType) Series {
	switch t {
	case meta.NullType:
		return s

	case meta.BoolType:
		return Bools{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]bool, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.IntType:
		return Ints{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]int, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Int64Type:
		return Int64s{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]int64, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.Float64Type:
		return Float64s{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]float64, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.StringType:
		// Null string elements hold the interned NA text by convention;
		// nil pointers crash the generated operators.
		data := make([]*string, s.size)
		na := s.ctx.StringPool.Put(enchanter.NA_TEXT)
		for i := range data {
			data[i] = na
		}
		return Strings{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       data,
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.TimeType:
		return Times{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]time.Time, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	case meta.DurationType:
		return Durations{
			isNullable: true,
			sorted:     enchanter.SORTED_NONE,
			data:       make([]time.Duration, s.size),
			nullMask:   utils.BinVecInit(s.size, true),
			partition:  nil,
			ctx:        s.ctx,
		}

	default:
		return Errors{fmt.Sprintf("NAs.Cast: invalid type %s", t.String())}
	}
}

// Copies the series.
func (s NAs) Copy() Series {
	return s
}

// Series operations.

// Filters out the elements by the given mask.
// Mask can be a bool series, a slice of bools or a slice of ints.
func (s NAs) Filter(mask any) Series {
	switch mask := mask.(type) {
	case Bools:
		return s.filterBoolSlice(mask.selection())
	case []bool:
		return s.filterBoolSlice(mask)
	case []int:
		return s.filterIntSlice(mask, true)
	default:
		return Errors{fmt.Sprintf("NAs.Filter: invalid type %T", mask)}
	}
}

func (s NAs) filterBoolSlice(mask []bool) Series {
	elementCount := 0
	for _, v := range mask {
		if v {
			elementCount++
		}
	}

	return NAs{size: elementCount, ctx: s.ctx}
}

func (s NAs) filterIntSlice(indexes []int, check bool) Series {
	// check if indexes are in range
	if check {
		for _, v := range indexes {
			if v < 0 || v >= s.size {
				return Errors{fmt.Sprintf("NAs.Filter: index %d is out of range", v)}
			}
		}
	}

	return NAs{size: len(indexes), ctx: s.ctx}
}

func (s NAs) Map(f enchanter.MapFunc) Series {
	return s
}

func (s NAs) MapNull(f enchanter.MapFuncNull) Series {
	return s
}

type SeriesNAPartition struct {
	partition map[int64][]int
}

func (gp *SeriesNAPartition) GetSize() int {
	return len(gp.partition)
}

func (gp *SeriesNAPartition) GetMap() map[int64][]int {
	return gp.partition
}

// Group puts all the rows in one group, because they all have the key null.
func (s NAs) Group() Series {
	groups := make(map[int64][]int)
	if s.size > 0 {
		rows := make([]int, s.size)
		for i := range rows {
			rows[i] = i
		}
		groups[0] = rows
	}
	s.partition = &SeriesNAPartition{partition: groups}
	return s
}

// GroupBy takes over the groups of the partition. The rows all have the key
// null, so no group is split.
func (s NAs) GroupBy(partition SeriesPartition) Series {
	if partition == nil {
		return s
	}

	s.partition = &SeriesNAPartition{partition: partition.GetMap()}
	return s
}

func (s NAs) UnGroup() Series {
	s.partition = nil
	return s
}

// Partition returns the groups of the series, or nil when it is not grouped.
func (s NAs) Partition() SeriesPartition {
	if s.partition == nil {
		return nil
	}
	return s.partition
}

// Sort interface.
func (s NAs) Less(i, j int) bool {
	return false
}

func (s NAs) Equal(i, j int) bool {
	return false
}

func (s NAs) Swap(i, j int) {}

func (s NAs) Sort() Series {
	return s
}

func (s NAs) SortRev() Series {
	return s
}

// ArrowArray returns an all-null Arrow array of the NAs size.
func (s NAs) ArrowArray() arrow.Array {
	builder := array.NewNullBuilder(memory.DefaultAllocator)
	defer builder.Release()
	builder.AppendNulls(s.size)
	return builder.NewNullArray()
}

// Coalesce fills the null elements of the series with the corresponding
// elements of other. Every element of NAs is null, so the result is the
// other operand: broadcast when it is a scalar, a copy when the lengths match.
func (s NAs) Coalesce(other any) Series {
	var otherSeries Series
	if o, ok := other.(Series); ok {
		otherSeries = o
	} else {
		otherSeries = NewSeries(other, nil, false, false, s.ctx)
	}

	if e, ok := otherSeries.(Errors); ok {
		return e
	}

	if s.ctx != otherSeries.Context() {
		return Errors{fmt.Sprintf("Cannot operate on series with different contexts: %v and %v", s.ctx, otherSeries.Context())}
	}

	switch {
	case otherSeries.Len() == s.Len() || s.Len() == 1:
		return otherSeries.Copy()
	case otherSeries.Len() == 1:
		// Broadcast the scalar to the receiver's length.
		indices := make([]int, s.Len())
		return otherSeries.TakeIndices(indices)
	}
	return Errors{fmt.Sprintf("Cannot coalesce %s and %s", s.Type().String(), otherSeries.Type().String())}
}
