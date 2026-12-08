package series

// The *_base.go and *_ops.go files in this package are produced by the code
// generator in ../generators (its own Go module). Regenerate them with:
//go:generate go -C ../generators run .

import (
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// Series is a column: elements of one type, some of which can be null.
//
// A method that returns a series returns a new one. It does not change the
// series it is called on or its arguments, and nothing done to the result
// later shows in them. These are the exceptions:
//
//   - Set, SetNullMask and Swap change the series in place. So does writing to
//     a slice that comes from Data, GetData, PackedNullMask, Strings.Interned
//     or a method such as Ints.Ints. Everything that shares the elements shows
//     the change. Continue with the series that Set and SetNullMask return: it
//     can have a null mask the other one does not have.
//   - Group, GroupBy, UnGroup, MakeNullable, MakeNonNullable and
//     Times.SetTimeFormat return a series that shares the elements of the
//     source.
//   - Append does not copy a series that was itself made by Append. The two
//     share the elements they have in common.
//   - A constructor that is called with makeCopy false uses the slice it is
//     given. A DataFrame uses the series it is given. AddSeries, Replace,
//     Select, SelectAt, SelectMatching, GroupBy and Ungroup return a frame
//     that shares columns with its source.
//
// Copy returns a series that shares nothing.
//
// Several goroutines can use a series at the same time. None of them may change
// it in place, or change a series that shares elements with it.
type Series interface {
	// Basic accessors.

	// Return the context of the series.
	Context() *enchanter.Context
	// Return the number of elements in the series.
	Len() int
	// Return the type of the series.
	Type() meta.BaseType
	// Return the type and cardinality of the series.
	TypeCard() meta.BaseTypeCard
	// Return if the series is grouped.
	IsGrouped() bool
	// Return if the series admits null values.
	IsNullable() bool
	// SortOrder reports whether and how the series is sorted. It does not
	// look at the elements: it knows about Sort and SortRev and about the
	// methods that keep the order. It cannot know about a change made in
	// place through another copy of the series.
	SortOrder() enchanter.SeriesSortOrder
	// Err returns the error carried by the series; nil when the series is
	// healthy. Only the Errors type carries one.
	Err() error

	// Nullability operations.

	// Return if the series has null values.
	HasNull() bool
	// Return the number of null values in the series.
	NullCount() int
	// Return if the element at index i is null.
	IsNull(i int) bool
	// NullMask returns the null positions as a freshly built []bool. The
	// mask is stored bit-packed, so every call allocates and walks the
	// series: this is not a cheap getter.
	NullMask() []bool
	// SetNullMask sets which elements are null, in place when the series is
	// nullable. Elements behind the end of the mask stay as they are. A mask
	// that is longer than the series is an error.
	SetNullMask(mask []bool) Series
	// Make the series nullable.
	MakeNullable() Series
	// Make the series non-nullable.
	MakeNonNullable() Series

	// Get the element at index i.
	Get(i int) any
	// Get the element at index i as a string, or the NA text when it is null.
	GetAsString(i int) string
	// Set sets the element at index i, in place. nil makes it null, and so does
	// a nullable value that is not valid. An NAs series cannot hold a value.
	// Set then returns a new series that has the type of the value.
	Set(i int, v any) Series
	// Slice returns the elements in the half-open interval [start, end).
	Slice(start, end int) Series
	// TakeIndices returns the elements at the given indices, in the
	// given order. An index may repeat.
	TakeIndices(indices []int) Series

	// Append returns the series with elements added at the end. The argument
	// can be a single value, a slice of values, a nullable value, a slice of
	// nullable values or a series. nil adds a null.
	//
	// Adding a null on its own copies the null mask. To add many of them, put
	// the values in a slice and append that.
	Append(v any) Series

	// All-data accessors.

	// Data returns the series values as a slice: the backing storage (a
	// view, not a copy) for every type except Strings, which builds a
	// fresh []string. What it holds at a null position has no meaning.
	// Appending to the slice makes a copy of it.
	Data() any
	// Return the nullable data of the series.
	DataAsNullable() any
	// Return the data of the series as a slice of strings, with the NA text at
	// null positions.
	DataAsString() []string

	// Cast converts the series to a given type. An element that has no value of that
	// type becomes null, such as the text "x" or a NaN for an integer. A float loses
	// the digits after the point. As a number or a duration, a time is the number of
	// nanoseconds since 1970 in UTC. Before 1677 and after 2262, this number only
	// fits in a float. The cast of a text to a time is an error, because it needs a
	// layout: see Strings.ParseTime.
	Cast(t meta.BaseType) Series
	// Copy returns a series that shares nothing with this one.
	Copy() Series

	// Series operations.

	// Filter returns the elements selected by the mask. The mask is a Bools
	// series or a slice of bools with one element for each element of the
	// series, or an Ints series or a slice of ints with the positions to take.
	// A null in the mask selects nothing. An NAs series counts as bools that
	// are all null.
	Filter(mask any) Series

	// Map calls the function once for each element, in their order, and returns a
	// series with its results. The first result decides the type of the series, and
	// a result of another type is an error. The nulls stay null. The function is
	// also called for them, with the value that is stored there. An NAs series has
	// no values and stays as it is, without a call.
	Map(f enchanter.MapFunc) Series

	// MapNull is like Map, but the function also gets if the element is null, and
	// returns if its result is null. The result for a null can be nil. The series
	// must be nullable. The function gets nil for each element of an NAs series.
	MapNull(f enchanter.MapFuncNull) Series

	// Group the elements in the series.
	Group() Series
	// GroupBy splits every group of gp by the values of the series: two rows
	// are together when they are together in gp and have equal values here.
	// The keys of the resulting map only tell the groups apart. When gp is nil,
	// GroupBy returns the series as it is.
	GroupBy(gp SeriesPartition) Series
	UnGroup() Series

	// Partition returns the groups of the series, or nil when it is not
	// grouped.
	Partition() SeriesPartition

	// Sort returns a new series with the elements in ascending order: the
	// values, then NaN, then the nulls.
	Sort() Series
	// SortRev returns a new series with the elements in descending order:
	// the nulls, then NaN, then the values.
	SortRev() Series

	// Boolean operations.
	And(other any) Series
	Or(other any) Series

	// Not negates a boolean series element-wise. Only Bools and NAs
	// support it; every other type returns an error series.
	Not() Series

	// Coalesce fills the null elements with the corresponding elements of
	// other. A result element is null only when both operands are null there.
	Coalesce(other any) Series

	// Arithmetic operations. For two whole numbers, Add, Sub and Mul return whole numbers,
	// and a result that does not fit wraps around, as in Go. Div and Mod return floats.
	Mul(other any) Series
	Div(other any) Series
	// Mod returns the remainder of a division, which has the sign of the first number.
	// It is NaN when the second number is 0.
	Mod(other any) Series
	// Exp returns the series to the power of other. For two whole numbers the result is
	// a whole number: the digits after the point are cut off, and a result that does not
	// fit in an int64 is the smallest int64.
	Exp(other any) Series
	Add(other any) Series
	Sub(other any) Series

	// Logical operations.
	Eq(other any) Series
	Ne(other any) Series
	Gt(other any) Series
	Ge(other any) Series
	Lt(other any) Series
	Le(other any) Series

	// Arrow interop.
	// Return the underlying Arrow array. May build it lazily from Go slices.
	ArrowArray() arrow.Array
}

type SeriesPartition interface {
	// Return the number partitions.
	GetSize() int

	// Return the indices of the groups.
	GetMap() map[int64][]int
}
