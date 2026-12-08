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

// SetNullMask has no effect, because the series cannot hold a value. A mask that is longer
// than the series is an error.
func (s NAs) SetNullMask(mask []bool) Series {
	if len(mask) > s.size {
		return Errors{fmt.Sprintf("NAs.SetNullMask: the mask has %d elements, the series has %d", len(mask), s.size)}
	}
	return s
}

// Get the element at index i.
func (s NAs) Get(i int) any {
	return nil
}

func (s NAs) GetAsString(i int) string {
	return enchanter.NA_TEXT
}

// Set returns a series with the type of the value, where the other elements are
// null. The series itself has no room for a value and does not change.
func (s NAs) Set(i int, v any) Series {
	if s.partition != nil {
		return Errors{"NAs.Set: cannot set values on a grouped series"}
	}
	if v == nil {
		_ = make([]struct{}, s.size)[i] // a wrong index panics, as it does for a value
		return s
	}
	t, ok := typeFor(v)
	if !ok {
		return Errors{fmt.Sprintf("NAs.Set: invalid type %T", v)}
	}
	return s.Cast(t).Set(i, v)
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
// type of the elements. nil and another NAs series add nulls. A series without a
// context, such as NAs{}, takes the context of the series that is added.
func (s NAs) Append(v any) Series {
	if s.partition != nil {
		return Errors{"NAs.Append: cannot append values to a grouped series"}
	}
	if other, ok := v.(Series); ok && s.ctx == nil {
		s.ctx = other.Context()
	}

	switch v := v.(type) {
	case nil:
		s.size++
		return s
	case NAs:
		s.size += v.size
		return s
	case Errors:
		return v
	case enchanter.NullableString:
		return s.Append([]enchanter.NullableString{v})
	case []enchanter.NullableString:
		if s.ctx == nil {
			break // Strings.Append returns the error
		}
		// The constructor stores the NA text under the nulls.
		data := make([]string, len(v))
		nulls := make([]bool, len(v))
		for i, e := range v {
			data[i], nulls[i] = e.Value, !e.Valid
		}
		return s.Append(NewSeriesString(data, nulls, false, s.ctx))
	}

	t, ok := typeFor(v)
	if !ok {
		return Errors{fmt.Sprintf("NAs.Append: invalid type %T", v)}
	}
	return s.Cast(t).Append(v)
}

// hasTexts returns true when a series of texts has to store a text to append v. A null has the NA
// text.
func hasTexts(v any) bool {
	switch v := v.(type) {
	case nil, string, enchanter.NullableString:
		return true
	case []string:
		return len(v) > 0
	case []enchanter.NullableString:
		return len(v) > 0
	case NAs:
		return v.size > 0
	}
	return false
}

// typeFor returns the type of the series that holds v: a value, a slice of
// values, a nullable value, a slice of nullable values or a series.
func typeFor(v any) (t meta.BaseType, ok bool) {
	switch v.(type) {
	case bool, []bool, enchanter.NullableBool, []enchanter.NullableBool, Bools:
		return meta.BoolType, true
	case int, []int, enchanter.NullableInt, []enchanter.NullableInt, Ints:
		return meta.IntType, true
	case int64, []int64, enchanter.NullableInt64, []enchanter.NullableInt64, Int64s:
		return meta.Int64Type, true
	case float64, []float64, enchanter.NullableFloat64, []enchanter.NullableFloat64, Float64s:
		return meta.Float64Type, true
	case string, []string, enchanter.NullableString, []enchanter.NullableString, Strings:
		return meta.StringType, true
	case time.Time, []time.Time, enchanter.NullableTime, []enchanter.NullableTime, Times:
		return meta.TimeType, true
	case time.Duration, []time.Duration, enchanter.NullableDuration, []enchanter.NullableDuration, Durations:
		return meta.DurationType, true
	}
	return meta.ErrorType, false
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
		if s.size > 0 {
			if s.ctx == nil {
				return Errors{"NAs.Cast: a text needs a series with a context"}
			}
			na := s.ctx.StringPool.Put(enchanter.NA_TEXT)
			for i := range data {
				data[i] = na
			}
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
	case NAs:
		return s.filterBoolSlice(mask.selection())
	case Ints:
		return s.filterIntSlice(mask.positions(), true)
	case []bool:
		return s.filterBoolSlice(mask)
	case []int:
		return s.filterIntSlice(mask, true)
	case Errors:
		return mask
	default:
		return Errors{fmt.Sprintf("NAs.Filter: invalid type %T", mask)}
	}
}

// selection returns the elements a filter keeps, which are none: a null drops
// the element.
func (s NAs) selection() []bool {
	return make([]bool, s.size)
}

func (s NAs) filterBoolSlice(mask []bool) Series {
	if len(mask) != s.size {
		return Errors{fmt.Sprintf("NAs.Filter: mask length (%d) does not match series length (%d)", len(mask), s.size)}
	}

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

// Map returns the series as it is, because it has no values.
func (s NAs) Map(f enchanter.MapFunc) Series {
	return s
}

// MapNull returns the results of the function, which is called with nil and true for each
// element of the series.
func (s NAs) MapNull(f enchanter.MapFuncNull) Series {
	return mapSeries("NAs.MapNull", s, "", func(int) (any, bool) {
		return f(nil, true)
	})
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
	otherSeries = otherSeries.UnGroup()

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
