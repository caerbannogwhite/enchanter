package io

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// guessed reads a CSV file with one column and these cells.
func guessed(cells []string, nullValues bool, guessLen int) *IoData {
	text := "a,n\n"
	for i, cell := range cells {
		text += fmt.Sprintf("%s,%d\n", cell, i)
	}
	return FromCsv(ctx).SetReader(strings.NewReader(text)).SetNullValues(nullValues).SetGuessDataTypeLen(guessLen).Read()
}

// elements returns the elements of a series, with nil for a null.
func elements(s series.Series) []any {
	all := make([]any, s.Len())
	for i := range all {
		if !s.IsNull(i) {
			all[i] = s.Get(i)
		}
	}
	return all
}

// The type of a column must not lose data. With SetNullValues, cells could become
// null because most of the column had another type: 30.5 between whole numbers,
// or every date with a year of two digits.
func Test_Guess_NoDataIsLost(t *testing.T) {
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

	for _, c := range []struct {
		cells     []string
		type_     meta.BaseType // without and with SetNullValues
		typeNulls meta.BaseType
		want      []any // with SetNullValues
	}{
		// Numbers.
		{[]string{"10", "20", "30"}, meta.Int64Type, meta.Int64Type, []any{int64(10), int64(20), int64(30)}},
		{[]string{"10", "20", "30.5"}, meta.Float64Type, meta.Float64Type, []any{10.0, 20.0, 30.5}},
		{[]string{"10.5", "20", "30"}, meta.Float64Type, meta.Float64Type, []any{10.5, 20.0, 30.0}},
		{[]string{"10", "20", "", "30.5"}, meta.StringType, meta.Float64Type, []any{10.0, 20.0, nil, 30.5}},
		{[]string{"10", "-", "20", "missing"}, meta.StringType, meta.StringType, []any{"10", "-", "20", "missing"}},
		{[]string{"10", "-", "20", "30"}, meta.StringType, meta.Int64Type, []any{int64(10), nil, int64(20), int64(30)}},
		{[]string{"950", "1.234.567", "800", "720"}, meta.StringType, meta.StringType, []any{"950", "1.234.567", "800", "720"}},
		{[]string{"1", "2", "3", "99999999999999999999"}, meta.StringType, meta.StringType, []any{"1", "2", "3", "99999999999999999999"}},
		{[]string{"1.5", "99999999999999999999"}, meta.Float64Type, meta.Float64Type, []any{1.5, 1e20}},
		{[]string{"1.5", "2.5", "3 %"}, meta.StringType, meta.StringType, []any{"1.5", "2.5", "3 %"}},
		{[]string{"1.5", "#DIV/0!", "2"}, meta.StringType, meta.Float64Type, []any{1.5, nil, 2.0}}, // an error in a spreadsheet

		// Infinite numbers, as Go, Python, R and Java write them.
		{[]string{"10", "+Inf", "20"}, meta.Float64Type, meta.Float64Type, []any{10.0, math.Inf(1), 20.0}},
		{[]string{"1.5", "-inf", "Inf", "-Infinity"}, meta.Float64Type, meta.Float64Type, []any{1.5, math.Inf(-1), math.Inf(1), math.Inf(-1)}},
		{[]string{"inf", "info"}, meta.StringType, meta.StringType, []any{"inf", "info"}},
		{[]string{"10", "20", "info"}, meta.StringType, meta.Int64Type, []any{int64(10), int64(20), nil}},

		// Bools.
		{[]string{"true", "F", "t", "NA"}, meta.StringType, meta.BoolType, []any{true, false, true, nil}},
		{[]string{"true", "false", "true", "1"}, meta.StringType, meta.StringType, []any{"true", "false", "true", "1"}},

		// Times.
		{[]string{"01/31/20", "02/28/69", "12/01/68"}, meta.TimeType, meta.TimeType, []any{day(2020, 1, 31), day(1969, 2, 28), day(2068, 12, 1)}},
		{[]string{"31-01-20", "28-02-20"}, meta.TimeType, meta.TimeType, []any{day(2020, 1, 31), day(2020, 2, 28)}},
		{[]string{"01/31/20 10:20", "02/28/20 23:20:30"}, meta.TimeType, meta.TimeType, []any{day(2020, 1, 31).Add(620 * time.Minute), day(2020, 2, 28).Add(84030 * time.Second)}},
		{[]string{"2020-01-31", "9999-12-31", "0001-01-01"}, meta.TimeType, meta.TimeType, []any{day(2020, 1, 31), day(9999, 12, 31), day(1, 1, 1)}},
		{[]string{"31/01/2020", "31/12/9999"}, meta.TimeType, meta.TimeType, []any{day(2020, 1, 31), day(9999, 12, 31)}},
		{[]string{"2020-01-31 10:20:30.123456789", "2020-01-31 10:20:30.5"}, meta.TimeType, meta.TimeType,
			[]any{day(2020, 1, 31).Add(37230123456789), day(2020, 1, 31).Add(37230500000000)}},
		{[]string{"2020-01-31  10:20", "01/31/2020 02:30PM", "31/01/20 02:30:15.5 AM"}, meta.TimeType, meta.TimeType,
			[]any{day(2020, 1, 31).Add(620 * time.Minute), day(2020, 1, 31).Add(870 * time.Minute), day(2020, 1, 31).Add(9015500 * time.Millisecond)}},
		{[]string{"2020-01-31", "na", "2020-02-01"}, meta.StringType, meta.TimeType, []any{day(2020, 1, 31), nil, day(2020, 2, 1)}},
		{[]string{"2020-01-31", "2020-02-30", "2020-03-01"}, meta.StringType, meta.StringType, []any{"2020-01-31", "2020-02-30", "2020-03-01"}},
		{[]string{"12/25/2020", "12/5/2020", "12/26/2020"}, meta.StringType, meta.StringType, []any{"12/25/2020", "12/5/2020", "12/26/2020"}},
		{[]string{"2020-01-31", "2020-02-01", "20200202"}, meta.StringType, meta.StringType, []any{"2020-01-31", "2020-02-01", "20200202"}},
	} {
		for _, nullValues := range []bool{false, true} {
			iod := guessed(c.cells, nullValues, 100)
			if iod.Error != nil {
				t.Errorf("%q, nulls %v: %v", c.cells, nullValues, iod.Error)
				continue
			}
			want := c.type_
			if nullValues {
				want = c.typeNulls
			}
			s := iod.Series[0]
			if s.Type() != want {
				t.Errorf("%q, nulls %v: expected the type %v, got %v", c.cells, nullValues, want, s.Type())
			} else if got := elements(s); nullValues && !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q: expected %v, got %v", c.cells, c.want, got)
			}
		}
	}
}

// A row that is not read does not change the types.
func Test_Guess_OnlyRowsThatAreRead(t *testing.T) {
	for rows, want := range map[int]meta.BaseType{0: meta.StringType, 2: meta.Int64Type, 3: meta.Float64Type, 4: meta.StringType, -1: meta.StringType} {
		iod := FromCsv(ctx).SetReader(strings.NewReader("a\n1\n2\n2.5\nx\n")).SetRows(rows).Read()
		if iod.Error != nil {
			t.Errorf("%d rows: %v", rows, iod.Error)
		} else if got := iod.Series[0].Type(); got != want {
			t.Errorf("%d rows: expected the type %v, got %v", rows, want, got)
		}
	}
}

// The slice with the data of a Float64 column has NaN where the series has a null.
func Test_Guess_NaNUnderNulls(t *testing.T) {
	iod := guessed([]string{"1.5", "", "2.5"}, true, 100)
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if data := iod.Series[0].(series.Float64s).Float64s(); data[0] != 1.5 || !math.IsNaN(data[1]) || data[2] != 2.5 {
		t.Errorf("expected [1.5 NaN 2.5], got %v", data)
	}
}

// A cell behind the rows that the type was guessed from can have another type. It
// is an error that says where the cell is. With SetNullValues it became null, also
// when it was a number.
func Test_Guess_CellsOfAnotherTypeLater(t *testing.T) {
	for _, c := range []struct{ first, later string }{
		{"10", "30.5"}, {"10", "+Inf"}, {"true", "-infinity"}, {"10", "99999999999999999999"}, {"1.5", "1.234,5"}, {"1.5", "1e999"},
		{"true", "1"}, {"2020-01-31", "31 Jan 2020"}, {"2020-01-31", "2020-02-30"},
	} {
		for _, nullValues := range []bool{false, true} {
			iod := guessed([]string{c.first, c.first, `"` + c.later + `"`}, nullValues, 2)
			if iod.Error == nil {
				t.Errorf("%s after %s, nulls %v: expected an error, got %v", c.later, c.first, nullValues, elements(iod.Series[0]))
				continue
			}
			for _, part := range []string{"line 4", "column 1", fmt.Sprintf("%q", c.later), "SetSchema"} {
				if !strings.Contains(iod.Error.Error(), part) {
					t.Errorf("%s after %s: expected %s in the error, got %v", c.later, c.first, part, iod.Error)
				}
			}
		}
	}

	// The line is the one of the cell. The row starts in line 3.
	iod := FromCsv(ctx).SetReader(strings.NewReader("a,b\nx,1\n\"x\ny\",2.5\n")).SetGuessDataTypeLen(1).Read()
	if iod.Error == nil || !strings.Contains(iod.Error.Error(), "line 4, column 2") {
		t.Errorf("expected an error for line 4, column 2, got %v", iod.Error)
	}

	// Text that is no data is a null, as in the first rows.
	iod = guessed([]string{"10", "20", "missing", "", "#DIV/0!", "30"}, true, 2)
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if want, got := []any{int64(10), int64(20), nil, nil, nil, int64(30)}, elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// 03/04/2020 can be March 4 or April 3. All dates of a column have the same order,
// so a date such as 25/04/2020 decides it for the others, wherever it is. Each date
// used to be read on its own: March 4 and April 25.
func Test_Guess_OrderOfDayAndMonth(t *testing.T) {
	const layout = "2006-01-02"
	for _, c := range []struct{ cells, want []string }{
		{[]string{"03/04/2020", "25/04/2020"}, []string{"2020-04-03", "2020-04-25"}},
		{[]string{"25/04/2020", "03/04/2020", "05/05/2020"}, []string{"2020-04-25", "2020-04-03", "2020-05-05"}},
		{[]string{"03/04/2020", "04/25/2020"}, []string{"2020-03-04", "2020-04-25"}},
		{[]string{"03/12/2020", "13/12/2020"}, []string{"2020-12-03", "2020-12-13"}},
		{[]string{"12/03/2020", "12/13/2020"}, []string{"2020-12-03", "2020-12-13"}},
		{[]string{"12/03/2020", "03/12/2020"}, []string{"2020-12-03", "2020-03-12"}},
		{[]string{"03-04-20", "25-04-20"}, []string{"2020-04-03", "2020-04-25"}},
		{[]string{"03/04/2020", "05/06/2020"}, []string{"2020-03-04", "2020-05-06"}}, // nothing says so, the month is first
		{[]string{"2020-03-04", "03/04/2020", "25/04/2020"}, []string{"2020-03-04", "2020-04-03", "2020-04-25"}},
		{[]string{"04/25/2020", "25/04/2020"}, []string{"2020-04-25", "2020-04-25"}}, // each of them has one meaning
		{[]string{"04/25/2020", "25/04/2020", "05/05/2020"}, []string{"2020-04-25", "2020-04-25", "2020-05-05"}},
	} {
		for _, nullValues := range []bool{false, true} {
			for _, guessLen := range []int{1, 2, 100} {
				for _, schema := range []*meta.Schema{nil, schemaOf(meta.TimeType, meta.Int64Type)} {
					text := "t,n\n"
					for i, cell := range c.cells {
						text += fmt.Sprintf("%s,%d\n", cell, i)
					}
					iod := FromCsv(ctx).SetReader(strings.NewReader(text)).SetNullValues(nullValues).SetGuessDataTypeLen(guessLen).SetSchema(schema).Read()
					if iod.Error != nil {
						t.Errorf("%v: %v", c.cells, iod.Error)
						continue
					}
					for i, v := range iod.Series[0].(series.Times).Times() {
						if got := v.Format(layout); got != c.want[i] {
							t.Errorf("%v, row %d: expected %s, got %s", c.cells, i, c.want[i], got)
						}
					}
				}
			}
		}
	}

	// With dates in both orders, there is no way to tell what 03/04/2020 is. The
	// column is text, or it is an error when the type is already set.
	both := []string{"04/13/2020", "13/04/2020", "03/04/2020"}
	for _, nullValues := range []bool{false, true} {
		iod := guessed(both, nullValues, 100)
		if iod.Error != nil {
			t.Errorf("both orders: %v", iod.Error)
		} else if got := iod.Series[0].DataAsString(); iod.Series[0].Type() != meta.StringType || !reflect.DeepEqual(got, both) {
			t.Errorf("both orders: expected the text of the file, got %v of type %v", got, iod.Series[0].Type())
		}

		schema := FromCsv(ctx).SetReader(strings.NewReader("a\n" + strings.Join(both, "\n"))).SetNullValues(nullValues).SetSchema(schemaOf(meta.TimeType))
		for name, iod := range map[string]*IoData{"after the first rows": guessed(both, nullValues, 2), "with a schema": schema.Read()} {
			if iod.Error == nil {
				t.Errorf("both orders, %s: expected an error, got %v", name, iod.Series[0].DataAsString())
				continue
			}
			for _, part := range []string{"column 1", `"04/13/2020"`, `"13/04/2020"`, `"03/04/2020"`} {
				if !strings.Contains(iod.Error.Error(), part) {
					t.Errorf("both orders, %s: expected %s in the error, got %v", name, part, iod.Error)
				}
			}
		}
	}

	// The time of day and the nulls stay where they are.
	iod := guessed([]string{"03/04/2020 10:20:30.5", "NA", "25/04/2020 02:30 PM"}, true, 100)
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	want := []any{time.Date(2020, 4, 3, 10, 20, 30, 5e8, time.UTC), nil, time.Date(2020, 4, 25, 14, 30, 0, 0, time.UTC)}
	if got := elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// Every type can be in a schema, or it is an error. A column of durations crashed.
func Test_Guess_TypesInASchema(t *testing.T) {
	for _, c := range []struct {
		type_ meta.BaseType
		cell  string
		want  any // nil for a type that is not supported
	}{
		{meta.BoolType, "t", true},
		{meta.IntType, "-5", -5},
		{meta.Int64Type, "-5", int64(-5)},
		{meta.Float64Type, "-5", -5.0},
		{meta.StringType, "-5", "-5"},
		{meta.TimeType, "2020-01-31", time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)},
		{meta.DurationType, "1h30m0s", 90 * time.Minute},
		{meta.NullType, "", nil},
		{meta.ErrorType, "x", nil},
	} {
		for _, nullValues := range []bool{false, true} {
			iod := FromCsv(ctx).SetReader(strings.NewReader("a\n\"" + c.cell + "\"\n")).SetNullValues(nullValues).
				SetSchema(schemaOf(c.type_)).Read()
			if c.want == nil {
				if iod.Error == nil || !strings.Contains(iod.Error.Error(), "schema") {
					t.Errorf("%v: expected an error about the schema, got %v", c.type_, iod.Error)
				}
				continue
			}
			if iod.Error != nil {
				t.Errorf("%v: %v", c.type_, iod.Error)
			} else if got := elements(iod.Series[0]); iod.Series[0].Type() != c.type_ || !reflect.DeepEqual(got, []any{c.want}) {
				t.Errorf("%v: expected %v, got %v of type %v", c.type_, c.want, got, iod.Series[0].Type())
			}
		}
	}
}
