package io

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/series"
	"github.com/tealeg/xlsx"
)

func Test_IoXlsx_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)

	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, nil, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToXlsx().
		SetPath("test.xlsx").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.xlsx")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.xlsx")
	if err != nil {
		t.Error(err.Error())
	}
}

// Test_IoXlsx_SetRowsLimitsRows is a regression test for XlsxReader.SetRows.
//
// SetRows(k) is meant to cap how many data rows the reader returns, but it was
// silently ignored: readXlsx passed sh.MaxRow to readRowData instead of the
// user-supplied row cap, so every read returned the whole sheet regardless of
// SetRows. This test writes a sheet with more data rows than the requested cap
// and asserts the reader honours the cap.
//
// It fails against the pre-fix behaviour: with the cap ignored, reading with
// SetRows(rowLimit) returned all totalRows rows, so NRows() == totalRows != rowLimit.
func Test_IoXlsx_SetRowsLimitsRows(t *testing.T) {
	const (
		totalRows = 10
		rowLimit  = 4 // strictly fewer than totalRows, so the cap is observable
	)

	data := make([]int64, totalRows)
	for i := range data {
		data[i] = int64(i)
	}

	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesInt64(data, nil, false, ctx), SeriesMeta{Name: "a"})

	path := filepath.Join(t.TempDir(), "setrows.xlsx")

	if err := iod.ToXlsx().SetPath(path).SetSheet("test").Write(); err != nil {
		t.Fatalf("write failed: %s", err.Error())
	}

	// Control: without a row cap the full sheet is returned. This confirms the
	// fixture actually holds totalRows data rows, so the capped assertion below
	// is meaningful (and not passing simply because the sheet is short).
	full := FromXlsx(ctx).SetPath(path).SetSheet("test").Read()
	if full.Error != nil {
		t.Fatalf("uncapped read failed: %s", full.Error.Error())
	}
	if full.NRows() != totalRows {
		t.Fatalf("uncapped read: expected %d rows, got %d", totalRows, full.NRows())
	}

	// The behaviour under test: SetRows must limit the returned rows to rowLimit.
	limited := FromXlsx(ctx).SetPath(path).SetSheet("test").SetRows(rowLimit).Read()
	if limited.Error != nil {
		t.Fatalf("capped read failed: %s", limited.Error.Error())
	}
	if limited.NRows() != rowLimit {
		t.Errorf("SetRows(%d) not honoured: expected %d rows, got %d", rowLimit, rowLimit, limited.NRows())
	}
}

// xlsxFile writes the rows to a sheet and returns the path of the file.
func xlsxFile(t *testing.T, rows ...[]string) string {
	t.Helper()
	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	for _, cells := range rows {
		row := sheet.AddRow()
		for _, text := range cells {
			row.AddCell().SetString(text)
		}
	}
	path := filepath.Join(t.TempDir(), "in.xlsx")
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

// The table ends at the last column and at the last row that are not empty. A cell that
// only has a format is empty. The size came from the attribute spans, which a file does not
// need to have. Cells with a format were columns without a name and rows without values, and
// a value to the right of the header was an error in some files.
func Test_IoXlsx_ReadSizeOfTheTable(t *testing.T) {
	const (
		header = `<c r="A1" t="inlineStr"><is><t>a</t></is></c><c r="B1" t="inlineStr"><is><t>b</t></is></c>`
		first  = `<c r="A2"><v>1</v></c><c r="B2"><v>2.5</v></c>`
		row1   = `<row r="1">` + header + `</row>`
		row2   = `<row r="2">` + first + `</row>`
		note   = `<row r="4"><c r="A4"><v>3</v></c><c r="D4" t="inlineStr"><is><t>a note</t></is></c></row>`
	)
	a, b, withNote := []any{int64(1)}, []any{2.5}, [][]any{{int64(1), nil, int64(3)}, {2.5, nil, nil}, {"", "", ""}, {"", "", "a note"}}

	for name, c := range map[string]struct {
		sheet string
		rows  int
		names []string
		want  [][]any
	}{
		"no other cells": {row1 + row2, -1, []string{"a", "b"}, [][]any{a, b}},
		"wide spans": {
			`<row r="1" spans="1:9">` + header + `</row><row r="2" spans="1:9">` + first + `</row>`, -1,
			[]string{"a", "b"}, [][]any{a, b},
		},
		"cells with only a format to the right": {
			`<row r="1">` + header + `<c r="C1" s="0"/></row><row r="2">` + first + `<c r="C2" s="0"/><c r="D2" s="0"/></row>`, -1,
			[]string{"a", "b"}, [][]any{a, b},
		},
		"rows with only a format": {
			row1 + row2 + `<row r="3"><c r="A3" s="0"/><c r="B3" s="0"/></row><row r="9" spans="1:2" s="0" customFormat="1"/>`, -1,
			[]string{"a", "b"}, [][]any{a, b},
		},
		"formulas without a result": {
			row1 + row2 + `<row r="3"><c r="A3" t="str"><f>IF(A2=1,"",A2)</f><v></v></c></row>`, -1,
			[]string{"a", "b"}, [][]any{a, b},
		},
		"a note to the right":            {row1 + row2 + note, -1, []string{"a", "b", "", ""}, withNote},
		"a note to the right with spans": {strings.ReplaceAll(row1+row2+note, `<row `, `<row spans="1:4" `), -1, []string{"a", "b", "", ""}, withNote},
		"a note in a row that is not read": {
			strings.ReplaceAll(row1+row2+note, `<row `, `<row spans="1:4" `), 2,
			[]string{"a", "b"}, [][]any{a, b},
		},
		"no rows are read": {row1 + row2 + note, 0, []string{"a", "b"}, [][]any{{}, {}}},
		"nulls of this library at the ends": {
			`<row r="1">` + header + `<c r="C1" s="0" t="s"></c></row>` + row2 + `<row r="3"><c r="A3" s="0" t="s"></c></row>`, -1,
			[]string{"a", "b", ""}, [][]any{{int64(1), nil}, {2.5, nil}, {"", ""}},
		},
		"no names": {`<row r="1"><c r="A1" s="0"/></row>`, -1, []string{}, [][]any{}},
	} {
		path := xlsxSheet(t, worksheet("", c.sheet, ""))
		iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetRows(c.rows).SetNullValues(true).Read()
		if iod.Error != nil {
			t.Errorf("%s: %v", name, iod.Error)
			continue
		}
		names, got := []string{}, [][]any{}
		for j, s := range iod.Series {
			names, got = append(names, iod.SeriesMeta[j].Name), append(got, elements(s))
		}
		if !reflect.DeepEqual(names, c.names) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: expected %q with %v, got %q with %v", name, c.names, c.want, names, got)
		}
	}
}

// The attributes dimension and spans have the size of the sheet and of a row. They are
// optional, and some programs write a wrong size. The cells outside of it were lost, or they
// were in another column. A cell does not need to have its position either.
func Test_IoXlsx_ReadWrongSize(t *testing.T) {
	const rows = `<row r="1"><c r="A1"><v>10</v></c><c r="B1"><v>11</v></c><c r="C1"><v>12</v></c></row>` +
		`<row r="2"><c r="A2"><v>20</v></c><c r="B2"><v>21</v></c><c r="C2"><v>22</v></c></row>` +
		`<row r="4"><c r="A4"><v>40</v></c><c r="C4"><v>42</v></c></row>`
	want := [][]any{{int64(20), nil, int64(40)}, {int64(21), nil, nil}, {int64(22), nil, int64(42)}}

	spans := func(spans string) string { return strings.ReplaceAll(rows, `<row `, `<row spans="`+spans+`" `) }
	dimension := func(ref string) string { return `<dimension ref="` + ref + `"/>` }
	prefix := strings.NewReplacer(`</`, `</x:`, `<`, `<x:`, `xmlns=`, `xmlns:x=`)
	noPositions := strings.NewReplacer(` r="1"`, ``, ` r="2"`, ``, ` r="A1"`, ``, ` r="B1"`, ``, ` r="C1"`, ``, ` r="A2"`, ``, ` r="B2"`, ``, ` r="C2"`, ``)

	for name, sheet := range map[string]string{
		"no size":                worksheet("", rows, ""),
		"the right size":         worksheet(dimension("A1:C4"), spans("1:3"), ""),
		"one cell":               worksheet(dimension("A1:A1"), rows, ""),
		"one cell without range": worksheet(dimension("A1"), rows, ""),
		"too few rows":           worksheet(dimension("A1:C2"), rows, ""),
		"a start that is later":  worksheet(dimension("B2:C4"), rows, ""),
		"two elements":           worksheet(`<dimension ref="A1:A1"></dimension><sheetViews/>`, rows, ""),
		"narrow spans":           worksheet("", spans("1:1"), ""),
		"spans at the end":       worksheet(dimension("A1:C4"), strings.ReplaceAll(rows, `"><c r="A`, `" spans='1:2'><c r="A`), ""),
		"everything wrong":       worksheet(dimension("B1:B2"), spans("2:2"), ""),
		"a prefix":               prefix.Replace(worksheet(dimension("A1:A1"), spans("1:1"), "")),
		"lines":                  strings.ReplaceAll(worksheet(dimension("A1:A1"), spans("1:1"), ""), "><", ">\n  <"),
		"other elements":         worksheet("", rows, `<rowBreaks count="1"><brk id="2"/></rowBreaks><colBreaks><brk id="1"/></colBreaks>`),
		"no positions":           worksheet("", noPositions.Replace(rows), ""),
		"no positions with size": worksheet(dimension("A1:A1"), noPositions.Replace(spans("1:1")), ""),
		"a last row with a format": worksheet(
			dimension("A1:C4"), rows+`<row r="1048575" hidden="1"></row><row r="1048576" hidden="1"/>`, "",
		),
	} {
		iod := FromXlsx(ctx).SetPath(xlsxSheet(t, sheet)).SetSheet("s").SetNullValues(true).Read()
		if iod.Error != nil || len(iod.Series) != 3 {
			t.Errorf("%s: expected 3 columns, got %d, %v", name, len(iod.Series), iod.Error)
			continue
		}
		for j, s := range iod.Series {
			if got := elements(s); iod.SeriesMeta[j].Name != fmt.Sprint(10+j) || !reflect.DeepEqual(got, want[j]) {
				t.Errorf("%s: expected %v in column %d, got %v in %s", name, want[j], 10+j, got, iod.SeriesMeta[j].Name)
			}
		}
	}

	for sheet, size := range map[string][2]int{
		worksheet("", `<row><c><v>10</v></c></row><row><c><v>20</v></c></row><row><c><v>30</v></c></row>`, ""): {2, 1},
		worksheet(dimension("A1"), "", ""):                                                   {0, 0},
		strings.Replace(worksheet("", "", ""), "<sheetData></sheetData>", "<sheetData/>", 1): {0, 0},
	} {
		iod := FromXlsx(ctx).SetPath(xlsxSheet(t, sheet)).SetSheet("s").Read()
		if iod.Error != nil || len(iod.Series) != size[1] || size[1] > 0 && iod.NRows() != size[0] {
			t.Errorf("%s: expected %d columns with %d rows, got %v, %v", sheet, size[1], size[0], iod.Series, iod.Error)
		}
	}
}

// The rows of the library can be shorter or longer than the header. It used to crash.
func Test_IoXlsx_ReadRowsOfAnotherLength(t *testing.T) {
	path := xlsxFile(t, []string{"a", "b"}, []string{"x"}, []string{"y", "z", "", "a note"})
	for _, guessLen := range []int{1, 100} {
		for _, nullValues := range []bool{false, true} {
			iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetGuessDataTypeLen(guessLen).SetNullValues(nullValues).Read()
			if iod.Error != nil {
				t.Fatal(iod.Error)
			}
			for j, want := range [][]any{{"x", "y"}, {"", "z"}, {"", ""}, {"", "a note"}} {
				if got := elements(iod.Series[j]); len(iod.Series) != 4 || !reflect.DeepEqual(got, want) {
					t.Errorf("expected 4 columns and %q in column %d, got %d and %q", want, j, len(iod.Series), got)
				}
			}
		}
	}
}

// A sheet with only a header has columns without rows. It used to crash.
func Test_IoXlsx_ReadOnlyAHeader(t *testing.T) {
	iod := FromXlsx(ctx).SetPath(xlsxFile(t, []string{"a", "b"})).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if len(iod.Series) != 2 || iod.SeriesMeta[1].Name != "b" || iod.NRows() != 0 {
		t.Errorf("expected the columns a and b without rows, got %v", iod.SeriesMeta)
	}
}

func Test_IoXlsx_ReadSchemaOfAnotherLength(t *testing.T) {
	path := xlsxFile(t, []string{"a", "b"}, []string{"1", "2"})
	for _, n := range []int{1, 3} {
		iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetSchema(int64Schema(n)).Read()
		if iod.Error == nil || !strings.Contains(iod.Error.Error(), "schema") {
			t.Errorf("%d types for 2 columns: expected an error about the schema, got %v", n, iod.Error)
		}
	}
}

// xlsxNumbers writes a sheet with a column a. Its cells have the numbers, as they
// are in the file, and the format. It returns the path of the file.
func xlsxNumbers(t *testing.T, date1904 bool, format string, numbers ...string) string {
	t.Helper()
	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	sheet.AddRow().AddCell().SetString("a")
	for _, number := range numbers {
		cell := sheet.AddRow().AddCell()
		cell.SetFloatWithFormat(0, format)
		cell.Value = number
	}

	parts, err := file.MarshallParts()
	if err != nil {
		t.Fatal(err)
	}
	if date1904 {
		const off, on = `date1904="false"`, `date1904="true"`
		if !strings.Contains(parts["xl/workbook.xml"], off) {
			t.Fatalf("no %s in the workbook", off)
		}
		parts["xl/workbook.xml"] = strings.Replace(parts["xl/workbook.xml"], off, on, 1)
	}
	return xlsxParts(t, parts)
}

// worksheet returns the XML of a sheet with these rows, and what comes before and after them.
func worksheet(before, rows, after string) string {
	return `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		before + `<sheetData>` + rows + `</sheetData>` + after + `</worksheet>`
}

// xlsxSheet writes a file with the XML of a sheet and returns the path of the file.
func xlsxSheet(t *testing.T, sheet string) string {
	t.Helper()
	file := xlsx.NewFile()
	if _, err := file.AddSheet("s"); err != nil {
		t.Fatal(err)
	}
	parts, err := file.MarshallParts()
	if err != nil {
		t.Fatal(err)
	}
	parts["xl/worksheets/sheet1.xml"] = `<?xml version="1.0" encoding="UTF-8"?>` + sheet
	return xlsxParts(t, parts)
}

// xlsxParts writes a file with these parts and returns its path.
func xlsxParts(t *testing.T, parts map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range parts {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "in.xlsx")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The reader returns the value of a cell. The format is only about how a spreadsheet
// shows it. With the format 0.00, 12.345 was read as 12.35. A date was read as the
// text that the format makes of it, or as the number of days since 1900.
func Test_IoXlsx_ReadValuesNotFormats(t *testing.T) {
	at := func(y, m, d, h, min, s, ms int) time.Time {
		return time.Date(y, time.Month(m), d, h, min, s, ms*1e6, time.UTC)
	}
	feb1, feb2 := at(2020, 2, 1, 12, 0, 0, 0), at(2020, 2, 2, 0, 0, 0, 0) // 43862.5 and 43863

	type test struct {
		format  string
		numbers []string
		want    []any
	}
	tests := []test{
		// Only this format is about the value.
		{"general", []string{"12.345", "1"}, []any{12.345, 1.0}},
		{"general", []string{"5.9000000000000004", "1E-10", "5.9E+20"}, []any{5.9, 1e-10, 5.9e20}},
		{"general", []string{"9007199254740993", "-9223372036854775808"}, []any{int64(9007199254740993), int64(math.MinInt64)}},

		// A day that is no date.
		{"yyyy-mm-dd", []string{"1E+10", "1E+300", "-1E+300"}, []any{1e10, 1e300, -1e300}},
		{"yyyy-mm-dd", []string{"2958466", "3000000"}, []any{int64(2958466), int64(3000000)}},

		// Dates from 1900 to 9999. Excel has a February 29 in 1900, which is day 60.
		{"yyyy-mm-dd", []string{"1", "59", "61"}, []any{at(1900, 1, 1, 0, 0, 0, 0), at(1900, 2, 28, 0, 0, 0, 0), at(1900, 3, 1, 0, 0, 0, 0)}},
		{"yyyy-mm-dd", []string{"2.25", "2958465.75"}, []any{at(1900, 1, 2, 6, 0, 0, 0), at(9999, 12, 31, 18, 0, 0, 0)}},
		{"yyyy-mm-dd", []string{"-1", "0"}, []any{at(1899, 12, 29, 0, 0, 0, 0), at(1899, 12, 30, 0, 0, 0, 0)}},

		// The time of a date is exact to the millisecond, also when the file has fewer
		// digits.
		{"yyyy-mm-dd", []string{"43862.430902777778", "43862.4309027778", "43862.4309027777", "43862.43090306713"},
			[]any{at(2020, 2, 1, 10, 20, 30, 0), at(2020, 2, 1, 10, 20, 30, 0), at(2020, 2, 1, 10, 20, 30, 0), at(2020, 2, 1, 10, 20, 30, 25)}},

		// The time of day, when the number has no date.
		{"h:mm", []string{"0.5", "0.75034722222222217"}, []any{"12:00:00", "18:00:30"}},
		{"h:mm:ss AM/PM", []string{"0.75", "0.25"}, []any{"18:00:00", "06:00:00"}},
		{"h:mm:ss a/p", []string{"0.75", "0.25"}, []any{"18:00:00", "06:00:00"}},
		{"mm:ss", []string{"0.01042824074074074", "0"}, []any{"00:15:01", "00:00:00"}},
		{"mmss.0", []string{"0.01042824074074074", "0.010429398148148148"}, []any{"00:15:01", "00:15:01.1"}},
		{"h:mm", []string{"43862.5", "43863"}, []any{feb1, feb2}},

		// Hours can be more than 24.
		{"[h]:mm", []string{"1.5", "0.75", "43862.5"}, []any{"36:00:00", "18:00:00", "1052700:00:00"}},
		{"[HH]:mm:ss;@", []string{"1.5", "-0.75"}, []any{"36:00:00", "-18:00:00"}},
		{"[mm]:ss", []string{"1.5", "0.75"}, []any{"36:00:00", "18:00:00"}},
		{"[Red][s]", []string{"1.5", "0.75"}, []any{"36:00:00", "18:00:00"}},
		{"[h]:mm", []string{"2", "1E+300"}, []any{"48:00:00", "1E+300"}},
	}
	for _, format := range []string{
		"0", "0.00", "#,##0", "#,##0.00", "0%", "0.00%", "0.00E+00", "# ?/?", "@", "0.00;[Red]-0.00", "0;-0;;@", ";;;", "0;yyyy",
		`"$"#,##0.00`, `#,##0.00\ [$EUR-407]`, `_("$"* #,##0.00_);_("$"* \(#,##0.00\);_("$"* "-"??_);_(@_)`,
		// These have the letters of a date, but not for a date.
		`0" days"`, `0\d`, `0_d`, `0*d`, "[Yellow]0", "[$USD] 0.00", "General", `0" mm`, "[d 0",
	} {
		tests = append(tests, test{format, []string{"12.345", "0.255", "-2.345"}, []any{12.345, 0.255, -2.345}})
	}
	for _, format := range []string{
		"yyyy-mm-dd", `yyyy\-mm\-dd;@`, "mm-dd-yy", "d-mmm-yy", "d-mmm", "mmm-yy", "m/d/yy h:mm", "dd/mm/yyyy", "YYYY/MM/DD", "dddd",
		`[$-409]d-mmm-yy;@`, `[$-F800]dddd\,\ mmmm\ dd\,\ yyyy`, `[$-409]m/d/yy h:mm AM/PM;@`, "mmmm", "mmm h:mm", "MM", `yyyy"-"mm`, `"0;"yyyy`, "h:mm d",
	} {
		tests = append(tests, test{format, []string{"43862.5", "43863"}, []any{feb1, feb2}})
	}

	for _, c := range tests {
		for _, nullValues := range []bool{false, true} {
			iod := FromXlsx(ctx).SetPath(xlsxNumbers(t, false, c.format, c.numbers...)).SetSheet("s").SetNullValues(nullValues).Read()
			if iod.Error != nil {
				t.Errorf("%s %v: %v", c.format, c.numbers, iod.Error)
			} else if got := elements(iod.Series[0]); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %v: expected %v, got %v", c.format, c.numbers, c.want, got)
			}
		}
	}

	// In some files the days count from 1904.
	iod := FromXlsx(ctx).SetPath(xlsxNumbers(t, true, "yyyy-mm-dd", "0", "1", "42400.5")).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if want, got := []any{at(1904, 1, 1, 0, 0, 0, 0), at(1904, 1, 2, 0, 0, 0, 0), feb1}, elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("days since 1904: expected %v, got %v", want, got)
	}
}

// Numbers and dates in a column of text are written in the short form.
func Test_IoXlsx_ReadMixedCells(t *testing.T) {
	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	// The name of a column is what the spreadsheet shows.
	sheet.AddRow().AddCell().SetFloatWithFormat(0.5, "0%")
	for _, c := range []struct {
		set    func(c *xlsx.Cell)
		format string
	}{
		{func(c *xlsx.Cell) { c.SetString("text") }, `0;0;0;"<"@">"`},
		{func(c *xlsx.Cell) { c.SetString("hidden") }, `;;;`},
		{func(c *xlsx.Cell) { c.SetFloat(1); c.Value = "5.9000000000000004" }, "0"},
		{func(c *xlsx.Cell) { c.SetFloat(43862) }, "d-mmm-yy"},
		{func(c *xlsx.Cell) { c.SetFloat(43862.5) }, "d-mmm-yy"},
		{func(c *xlsx.Cell) { c.SetBool(true) }, "general"},
		{func(c *xlsx.Cell) {}, "0.00"},
	} {
		cell := sheet.AddRow().AddCell()
		c.set(cell)
		cell.NumFmt = c.format
	}
	path := filepath.Join(t.TempDir(), "in.xlsx")
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}

	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if name := iod.SeriesMeta[0].Name; name != "50%" {
		t.Errorf("expected the name 50%%, got %s", name)
	}
	want := []any{"text", "hidden", "5.9", "2020-02-01", "2020-02-01 12:00:00", "TRUE", ""}
	if got := elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// An error about a cell has the name of the cell in the spreadsheet.
func Test_IoXlsx_ReadCellOfAnotherType(t *testing.T) {
	path := xlsxFile(t, []string{"a", "b"}, []string{"x", "1"}, []string{"y", "2.5"})
	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetGuessDataTypeLen(1).Read()
	if iod.Error == nil || !strings.Contains(iod.Error.Error(), `cell B3: "2.5" is not of type Int64`) {
		t.Errorf("expected an error for cell B3, got %v", iod.Error)
	}
}

// The header is one of the rows of the sheet. A negative number crashed the reader,
// and a number that is too high gave a frame without columns.
func Test_IoXlsx_ReadHeaderRow(t *testing.T) {
	path := xlsxFile(t, []string{"title"}, []string{"a", "b"}, []string{"1", "2"})
	for _, header := range []int{-1, 3, 100} {
		iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetHeader(header).Read()
		if iod.Error == nil || !strings.Contains(iod.Error.Error(), fmt.Sprintf("SetHeader(%d)", header)) {
			t.Errorf("SetHeader(%d): expected an error, got %v", header, iod.Error)
		}
	}

	path = xlsxFile(t, []string{"a title", "", "", "and a date"}, []string{"a", "b"}, []string{"1", "2"})
	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetHeader(1).Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if len(iod.Series) != 2 || iod.SeriesMeta[1].Name != "b" || iod.Series[1].Get(0) != int64(2) {
		t.Errorf("SetHeader(1): expected the columns a and b with 1 and 2, got %v", iod.SeriesMeta)
	}

	// An empty sheet has no columns.
	if iod := FromXlsx(ctx).SetPath(xlsxFile(t)).SetSheet("s").Read(); iod.Error != nil || len(iod.Series) != 0 {
		t.Errorf("empty sheet: expected no columns, got %d, error %v", len(iod.Series), iod.Error)
	}
}

// The name of the sheet is checked before the file is replaced.
func Test_IoXlsx_InvalidSheetLeavesFileUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keep.xlsx")
	for _, sheet := range []string{"a/b", "", strings.Repeat("a", 32)} {
		if err := os.WriteFile(path, []byte("previous contents"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := oneCellIoData().ToXlsx().SetPath(path).SetSheet(sheet).Write(); err == nil {
			t.Errorf("sheet %q: expected an error", sheet)
		}
		if got, _ := os.ReadFile(path); string(got) != "previous contents" {
			t.Errorf("sheet %q: the file was replaced", sheet)
		}
	}
}

// writtenXlsx writes one column to the sheet s and returns the path of the file.
func writtenXlsx(t *testing.T, column series.Series) string {
	t.Helper()
	iod := NewIoData(ctx)
	iod.AddSeries(column, SeriesMeta{Name: "a"})
	path := filepath.Join(t.TempDir(), "out.xlsx")
	if err := iod.ToXlsx().SetPath(path).SetSheet("s").Write(); err != nil {
		t.Fatal(err)
	}
	return path
}

// A date is the number of days since 1900, which every spreadsheet can show. Excel has
// no dates before 1900, so they are text. The writer dropped the fraction of a second,
// and January 1, 1900 was January 2 in Excel.
func Test_IoXlsx_WriteTimes(t *testing.T) {
	at := func(y, m, d, h, min, s, ns int) time.Time {
		return time.Date(y, time.Month(m), d, h, min, s, ns, time.UTC)
	}
	rome := time.FixedZone("", 3600)

	var times []time.Time
	var want []any
	tests := []struct {
		time   time.Time
		number bool
		value  string
	}{
		{at(2020, 2, 1, 0, 0, 0, 0), true, "43862"},
		{at(2020, 2, 1, 12, 0, 0, 0), true, "43862.5"},
		{time.Date(2020, 2, 1, 1, 0, 0, 0, rome), true, "43862"},
		{at(1900, 3, 1, 0, 0, 0, 0), true, "61"},
		{at(1900, 2, 28, 12, 0, 0, 0), true, "59.5"},
		{at(1900, 1, 1, 0, 0, 0, 0), true, "1"},
		{at(9999, 12, 31, 0, 0, 0, 0), true, "2958465"},
		{at(1899, 12, 31, 23, 59, 59, 999999999), false, "1899-12-31 23:59:59.999999999"},
		{at(1899, 12, 31, 0, 0, 0, 0), false, "1899-12-31"},
		{time.Date(1900, 1, 1, 0, 0, 0, 0, rome), false, "1899-12-31 23:00:00"},
		{at(1850, 6, 15, 10, 20, 30, 0), false, "1850-06-15 10:20:30"},
		{at(1, 1, 1, 0, 0, 0, 0), false, "0001-01-01"},
	}
	for _, c := range tests {
		times, want = append(times, c.time), append(want, c.time.UTC())
	}
	// These numbers have no exact value in the file. The last time must not become the
	// first one of the year 10000.
	for _, v := range []time.Time{
		at(2020, 2, 1, 10, 20, 30, 123e6), at(2020, 2, 1, 23, 59, 59, 999e6), at(1900, 1, 1, 0, 0, 0, 1e6),
		at(2020, 2, 1, 10, 20, 30, 123456789), at(9999, 12, 31, 23, 59, 59, 999999999),
	} {
		times, want = append(times, v), append(want, v.Truncate(time.Millisecond))
	}

	path := writtenXlsx(t, series.NewSeriesTime(times, nil, false, ctx))
	file, err := xlsx.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range tests {
		cell := file.Sheet["s"].Cell(i+1, 0)
		if cell.Value != c.value || (cell.Type() == xlsx.CellTypeNumeric) != c.number || cell.IsTime() != c.number {
			t.Errorf("%v: expected %q, a number %v, got %q of type %v", c.time, c.value, c.number, cell.Value, cell.Type())
		}
	}

	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if got := elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// What is written can be read again. The file has no NaN, so it is written as a null,
// and a duration is a number of nanoseconds.
func Test_IoXlsx_WriteAndRead(t *testing.T) {
	nulls := []bool{false, true, false}
	texts := []string{"", "  spaces  ", "tab\tand\r\nlines\rand\n", `<a href="x">&amp;</a>`, "=1+1", "caff\u00e8 \u65e5\u672c \U0001f600", "\ufffd"}
	var wantTexts []any
	for _, text := range texts {
		wantTexts = append(wantTexts, text)
	}

	for _, c := range []struct {
		column series.Series
		want   []any
	}{
		{series.NewSeriesBool([]bool{true, true, false}, nulls, false, ctx), []any{true, nil, false}},
		{series.NewSeriesInt([]int{-5, 1, 7}, nulls, false, ctx), []any{int64(-5), nil, int64(7)}},
		{series.NewSeriesInt64([]int64{math.MinInt64, 1, math.MaxInt64}, nulls, false, ctx), []any{int64(math.MinInt64), nil, int64(math.MaxInt64)}},
		{series.NewSeriesFloat64([]float64{0.1, math.NaN(), 1e300}, nil, false, ctx), []any{0.1, nil, 1e300}},
		{series.NewSeriesFloat64([]float64{0.1, math.Inf(1), -1e-300}, nulls, false, ctx), []any{0.1, nil, -1e-300}},
		{series.NewSeriesTime([]time.Time{time.Unix(0, 0).UTC(), {}, time.Unix(86400, 0).UTC()}, nulls, false, ctx),
			[]any{time.Unix(0, 0).UTC(), nil, time.Unix(86400, 0).UTC()}},
		{series.NewSeriesDuration([]time.Duration{90 * time.Minute, 1, math.MinInt64}, nulls, false, ctx), []any{int64(5400e9), nil, int64(math.MinInt64)}},
		{series.NewSeriesNA(2, ctx), []any{"", ""}},
		{series.NewSeriesString(texts, nil, false, ctx), wantTexts},
	} {
		iod := FromXlsx(ctx).SetPath(writtenXlsx(t, c.column)).SetSheet("s").SetNullValues(true).Read()
		if iod.Error != nil {
			t.Errorf("%v: %v", c.column.Type(), iod.Error)
		} else if got := elements(iod.Series[0]); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: expected %q, got %q", c.column.Type(), c.want, got)
		}
	}
}

// A sheet of Excel has 1048576 rows, with the header, and 16384 columns. A cell has 32767
// characters. With more data there was a file that Excel cannot read as a whole.
func Test_IoXlsx_WriteTheLargestSheet(t *testing.T) {
	const rows, columns = 1<<20 - 1, 1 << 14
	for _, c := range []struct {
		rows, columns int
		fits          bool
	}{{rows, 1, true}, {rows + 1, 1, false}, {1, columns, true}, {1, columns + 1, false}} {
		if c.fits && c.rows == rows && testing.Short() {
			continue // this takes seconds
		}
		iod := NewIoData(ctx)
		for j := 0; j < c.columns; j++ {
			iod.AddSeries(series.NewSeriesNA(c.rows, ctx), SeriesMeta{Name: "x"})
		}
		path := filepath.Join(t.TempDir(), "large.xlsx")
		err := iod.ToXlsx().SetPath(path).Write()
		if (err == nil) != c.fits {
			t.Errorf("%d rows and %d columns: expected that it fits: %v, got %v", c.rows, c.columns, c.fits, err)
		}
		if _, err := os.Stat(path); (err == nil) != c.fits {
			t.Errorf("%d rows and %d columns: expected a file: %v, got %v", c.rows, c.columns, c.fits, err)
		}
	}

	for _, text := range []string{strings.Repeat("é", 32767), strings.Repeat("😀", 16383)} {
		path := writtenXlsx(t, series.NewSeriesString([]string{text}, nil, false, ctx))
		if iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read(); iod.Error != nil || iod.NRows() != 1 || iod.At(0).Get(0) != text {
			t.Errorf("a text with %d bytes: got another text, %v", len(text), iod.Error)
		}
	}
}

// In an XLSX file _x000D_ stands for the character with this number in UTF-16. Excel
// writes it for the first character of a line break from Windows. It was read as text.
func Test_IoXlsx_ReadEscapedCharacters(t *testing.T) {
	for inFile, want := range map[string]string{
		"a_x000D_\nb":        "a\r\nb",
		"_x00E9_t_x00e9_":    "été",
		"_xD83D__xDE00_!":    "😀!", // a character with two numbers
		"_x005F_x0041_":      "_x0041_",
		"_x0041_x0042_":      "Ax0042_",
		"_x0041__x0042_":     "AB",
		"_x41_":              "_x41_",
		"_X0041_":            "_X0041_",
		"_x0041":             "_x0041",
		"_x00G1_":            "_x00G1_",
		"max_x and _x_and_y": "max_x and _x_and_y",
	} {
		iod := FromXlsx(ctx).SetPath(xlsxFile(t, []string{inFile}, []string{inFile})).SetSheet("s").Read()
		if iod.Error != nil {
			t.Errorf("%q: %v", inFile, iod.Error)
		} else if name, got := iod.SeriesMeta[0].Name, iod.At(0).Get(0); name != want || got != want {
			t.Errorf("%q: expected %q, got the name %q and the text %q", inFile, want, name, got)
		}
	}
}

// Every text comes back as it was. A text such as _x0041_ was written as it is, which is
// an A for Excel. Control characters were an error.
func Test_IoXlsx_WriteEscapedCharacters(t *testing.T) {
	for text, want := range map[string]string{
		"_x0041_":                  "_x005F_x0041_",
		"_x0041_x0042_":            "_x005F_x0041_x005F_x0042_",
		"_x00e9__x0041":            "_x005F_x00e9__x0041",
		"_x005F_":                  "_x005F_x005F_",
		"_x0041\x01":               "_x005F_x0041_x0001_",
		"\x00\x1f\ufffe":           "_x0000__x001F__xFFFE_",
		"a_x_b _x41_":              "a_x_b _x41_", // these mean nothing
		"_x0041\n_x0041\t_x0041\r": "_x0041\n_x0041\t_x0041\r",
		"a\tb\nc\r\nd":             "a\tb\nc\r\nd",
	} {
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesString([]string{text, "x"}, []bool{false, true}, false, ctx), SeriesMeta{Name: text})
		path := filepath.Join(t.TempDir(), "out.xlsx")
		if err := iod.ToXlsx().SetPath(path).SetSheet("s").SetNaText(text).Write(); err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}

		file, err := xlsx.OpenFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, what := range []string{"the name", "the text", "the NA text"} {
			if got := file.Sheet["s"].Cell(i, 0).Value; got != want {
				t.Errorf("%q: expected %q as %s in the file, got %q", text, want, what, got)
			}
		}
		if iod = FromXlsx(ctx).SetPath(path).SetSheet("s").Read(); iod.SeriesMeta[0].Name != text || iod.At(0).Get(0) != text {
			t.Errorf("%q: got the name %q and the text %q back", text, iod.SeriesMeta[0].Name, iod.At(0).Get(0))
		}
	}

	// Random texts of characters that can look like an escaped one.
	random := rand.New(rand.NewSource(1))
	alphabet := []rune("___xx0041Ff\x01\r\n\uffffé😀")
	texts := make([]string, 20_000)
	for i := range texts {
		text := []rune("|") // a text can look like a number otherwise
		for n := random.Intn(20); n > 0; n-- {
			text = append(text, alphabet[random.Intn(len(alphabet))])
		}
		texts[i] = string(text)
	}
	iod := FromXlsx(ctx).SetPath(writtenXlsx(t, series.NewSeriesString(texts, nil, false, ctx))).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	for i, got := range iod.At(0).(series.Strings).Strings() {
		if got != texts[i] {
			t.Fatalf("expected %q, got %q", texts[i], got)
		}
	}
}

// Excel removes the spaces at the ends of a text if the file does not say that they belong
// to it. The same data gives the same file: the order of its parts was random.
func Test_IoXlsx_WriteSpaces(t *testing.T) {
	var files []string
	for i := 0; i < 10; i++ {
		path := writtenXlsx(t, series.NewSeriesString([]string{" left", "right ", "\tboth\n", "in the middle"}, nil, false, ctx))
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, string(content))
	}
	for _, file := range files[1:] {
		if file != files[0] {
			t.Fatal("the same data gave two different files")
		}
	}

	archive, err := zip.NewReader(strings.NewReader(files[0]), int64(len(files[0])))
	if err != nil {
		t.Fatal(err)
	}
	if first := archive.File[0].Name; first != "[Content_Types].xml" {
		t.Errorf("expected [Content_Types].xml as the first part, got %s", first)
	}
	part, err := archive.Open("xl/sharedStrings.xml")
	if err != nil {
		t.Fatal(err)
	}
	texts, err := io.ReadAll(part)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"> left</t>", ">right </t>", ">&#x9;both&#xA;</t>"} {
		if want = `<t xml:space="preserve"` + want; !strings.Contains(string(texts), want) {
			t.Errorf("expected %s, got %s", want, texts)
		}
	}
}
