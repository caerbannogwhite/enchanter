package io

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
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
		"empty texts": {
			`<row r="1">` + header + `<c r="C1" t="s"><v>0</v></c></row><row r="2">` + first + `<c r="C2" t="s"><v>0</v></c><c r="D2" t="inlineStr"><is><t/></is></c></row>` +
				`<row r="3"><c r="A3" t="s"><v>0</v></c><c r="B3" t="inlineStr"/><c r="C3" t="str"><v></v></c></row>`, -1,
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
		path := xlsxSheet(t, worksheet("", c.sheet, ""), "")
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
	lastRow := strings.Index(rows, `<row r="4">`)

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
		"small letters":          worksheet("", strings.NewReplacer(`"A`, `"a`, `"B`, `"b`, `"C`, `"c`).Replace(rows), ""),
		"a last row with a format": worksheet(
			dimension("A1:C4"), rows+`<row r="1048575" hidden="1"></row><row r="1048576" hidden="1"/>`, "",
		),
		"a prefix in one row": worksheet("", rows[:lastRow]+
			`<x:row r="4" xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><x:c r="A4"><x:v>40</x:v></x:c><x:c r="C4"><x:v>42</x:v></x:c></x:row>`, ""),
		"comments":                   worksheet("", strings.ReplaceAll(rows, `<row `, `<!-- <row r="9"><c r="Z9"><v>1</v></c></row> --><row `), ""),
		"CDATA":                      worksheet("", strings.ReplaceAll(strings.ReplaceAll(rows, `<v>`, `<v><![CDATA[`), `</v>`, `]]></v>`), ""),
		"the strict form":            strings.Replace(worksheet("", rows, ""), "http://schemas.openxmlformats.org/spreadsheetml/2006/main", "http://purl.oclc.org/ooxml/spreadsheetml/main", 1),
		"rows in another order":      worksheet("", rows[lastRow:]+rows[:lastRow], ""),
		"a row in two elements":      worksheet("", strings.Replace(rows, `<c r="C4">`, `</row><row r="4"><c r="A4"/><c r="C4">`, 1), ""),
		"a list for a whole column":  worksheet("", rows, `<dataValidations count="1"><dataValidation type="list" sqref="C:C"><formula1>"a,b"</formula1></dataValidation></dataValidations>`),
		"a list for the last cell":   worksheet("", rows, `<dataValidations count="1"><dataValidation type="list" sqref="XFD1048576"><formula1>"a,b"</formula1></dataValidation></dataValidations>`),
		"an element that is not row": worksheet("", rows, `<controls><control><anchor><from><xdr:row xmlns:xdr="x">1</xdr:row></from></anchor></control></controls>`),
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

// xlsxSheet writes a file with the XML of a sheet and returns the path of the file. The cells
// of the sheet can refer to the texts.
func xlsxSheet(t *testing.T, sheet string, texts ...string) string {
	t.Helper()
	parts := sheetParts(t, sheet)
	parts["xl/sharedStrings.xml"] = `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	for _, text := range texts {
		parts["xl/sharedStrings.xml"] += `<si><t>` + text + `</t></si>`
	}
	parts["xl/sharedStrings.xml"] += `</sst>`
	return xlsxParts(t, parts)
}

// sheetParts returns the parts of a file with the XML of a sheet.
func sheetParts(t *testing.T, sheet string) map[string]string {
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
	return parts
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
		{"h:mm", []string{"1", "1.5"}, []any{at(1900, 1, 1, 0, 0, 0, 0), at(1900, 1, 1, 12, 0, 0, 0)}},

		// Hours can be more than 24.
		{"[h]:mm", []string{"1.5", "0.75", "43862.5"}, []any{"36:00:00", "18:00:00", "1052700:00:00"}},
		{"[HH]:mm:ss;@", []string{"1.5", "-0.75", "-1.52083333333333"}, []any{"36:00:00", "-18:00:00", "-36:30:00"}},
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

// A file can use some formats by their number, without a definition. The formats of Chinese,
// Japanese, Korean and Thai were not known, and their dates were numbers.
func Test_IoXlsx_ReadFormatsWithoutDefinition(t *testing.T) {
	const dates, times, numbers, hours = "date", "time", "number", "hours"
	var ids []int
	kinds := map[int]string{}
	for kind, formats := range map[string][]int{
		dates:   {14, 15, 16, 17, 22, 27, 28, 29, 30, 31, 36, 50, 51, 54, 57, 58, 71, 72, 73, 74, 77, 81},
		times:   {18, 19, 20, 21, 45, 47, 32, 33, 34, 35, 52, 53, 55, 56, 75, 76, 78, 80},
		hours:   {46, 79},
		numbers: {0, 1, 2, 3, 4, 9, 10, 11, 12, 13, 37, 38, 39, 40, 41, 42, 43, 44, 48, 49, 5, 23, 59, 70, 82, 163, 1000, 200},
	} {
		for _, id := range formats {
			ids, kinds[id] = append(ids, id), kind
		}
	}

	names, days, parts, styles := "", "", "", ""
	for i, id := range ids {
		names += fmt.Sprintf(`<c t="str"><v>%d</v></c>`, id)
		days += fmt.Sprintf(`<c s="%d"><v>43862.5</v></c>`, i)
		parts += fmt.Sprintf(`<c s="%d"><v>0.75</v></c>`, i)
		styles += fmt.Sprintf(`<xf numFmtId="%d"/>`, id)
	}
	file := sheetParts(t, worksheet("", `<row>`+names+`</row><row>`+days+`</row><row>`+parts+`</row>`, ""))
	day := time.Date(2020, 2, 1, 12, 0, 0, 0, time.UTC)

	// The file can define every number. The definition counts for this file, not for the next one.
	for _, defined := range []map[int]string{{200: "0.0", 21: "[h]:mm", 1000: "yyyy"}, {}} {
		definitions := ""
		for id, code := range defined {
			definitions += fmt.Sprintf(`<numFmt numFmtId="%d" formatCode="%s"/>`, id, code)
		}
		file["xl/styles.xml"] = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
			`<numFmts>` + definitions + `</numFmts><cellXfs>` + styles + `</cellXfs></styleSheet>`
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, file)).SetSheet("s").Read()
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		for i, id := range ids {
			kind := kinds[id]
			switch defined[id] {
			case "[h]:mm":
				kind = hours
			case "yyyy":
				kind = dates
			}
			want := map[string][]any{
				dates:   {day, time.Date(1899, 12, 30, 18, 0, 0, 0, time.UTC)},
				times:   {"2020-02-01 12:00:00", "18:00:00"},
				hours:   {"1052700:00:00", "18:00:00"},
				numbers: {43862.5, 0.75},
			}[kind]
			if got := elements(iod.At(i)); !reflect.DeepEqual(got, want) {
				t.Errorf("format %d with the definitions %v: expected %v, got %v", id, defined, want, got)
			}
		}
	}

	// The names follow the formats. But what the formats of Chinese, Japanese, Korean and Thai
	// show is not in the file.
	known := map[int][2]string{
		14: {"02-01-20", "12-30-99"}, 15: {"1-Feb-20", "30-Dec-99"}, 16: {"1-Feb", "30-Dec"}, 17: {"Feb-20", "Dec-99"}, 22: {"2/1/20 12:00", "12/30/99 18:00"},
		18: {"12:00 PM", "6:00 PM"}, 19: {"12:00:00 PM", "6:00:00 PM"}, 20: {"12:00", "18:00"}, 21: {"12:00:00", "18:00:00"}, 45: {"00:00", "00:00"}, 47: {"00:00.0", "00:00.0"},
		46: {"1052700:00:00", "18:00:00"}, 79: {"1052700:00:00", "18:00:00"},
	}
	for k := range 2 {
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, file)).SetSheet("s").SetHeader(1 + k).Read()
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		for i, id := range ids {
			want, ok := known[id]
			if kinds[id] == numbers {
				continue
			} else if !ok && kinds[id] == dates {
				want = [2]string{"2020-02-01 12:00:00", "1899-12-30 18:00:00"}
			} else if !ok {
				want = [2]string{"2020-02-01 12:00:00", "18:00:00"}
			}
			if got := iod.SeriesMeta[i].Name; got != want[k] {
				t.Errorf("format %d: expected the name %s, got %s", id, want[k], got)
			}
		}
	}
}

// Numbers and dates in a column of text are written in the short form.
func Test_IoXlsx_ReadMixedCells(t *testing.T) {
	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	sheet.AddRow().AddCell().SetString("a")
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
	want := []any{"text", "hidden", "5.9", "2020-02-01", "2020-02-01 12:00:00", "TRUE", ""}
	if got := elements(iod.Series[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// The name of a column follows the format of its cell. With many formats that Excel writes, the
// name of a date was the number of days since 1900, 2020\-02\-01 or the format itself. The time
// 12:30 was the name 12:29. A text that the spreadsheet does not show was an empty name.
func Test_IoXlsx_ReadNames(t *testing.T) {
	for _, c := range []struct {
		value, format, want string
		want1904            string // when the days count from 1904
	}{
		{"43862", "mmm-yy", "Feb-20", "Feb-24"},
		{"43862", "d-mmm", "1-Feb", "2-Feb"},
		{"43862", "mm-dd-yy", "02-01-20", "02-02-24"},
		{"43862", "m/d/yyyy", "2/1/2020", "2/2/2024"},
		{"43862", "DD/MM/YYYY", "01/02/2020", "02/02/2024"},
		{"43862", "dddd dd mmmm", "Saturday 01 February", "Friday 02 February"},
		{"45351.520833333336", "m/d/yy h:mm", "2/29/24 12:30", "3/1/28 12:30"},
		{"43862.75", "yyyy-mm-dd hh:mm:ss", "2020-02-01 18:00:00", "2024-02-02 18:00:00"},
		{"43862", "yyyymmdd", "20200201", "20240202"},
		{"43862", "mmmm d, yyyy", "February 1, 2020", "February 2, 2024"},
		{"43862", "dddd, dd mmmm yyyy", "Saturday, 01 February 2020", "Friday, 02 February 2024"},
		{"43862.750005787", "yyyy-mm-dd hh:mm:ss.000", "2020-02-01 18:00:00.500", "2024-02-02 18:00:00.500"},
		{"0.375", "h:mm", "09:00", "09:00"},
		{"0.375", "h:mm:ss", "09:00:00", "09:00:00"},
		{"0.75", "hh:mm am/pm", "06:00 PM", "06:00 PM"},
		{"0.25", "h am/pm", "6 AM", "6 AM"},
		{"0.760416666666667", "mm:ss", "15:00", "15:00"},
		{"0.760416666666667", "mm:ss.0", "15:00.0", "15:00.0"},
		{"43862", "mmm-yy ", "Feb-20 ", "Feb-24 "},

		// The number 60 is February 29 in a spreadsheet, but 1900 did not have this day.
		{"1", "yyyy-mm-dd", "1900-01-01", "1904-01-02"},
		{"59", "yyyy-mm-dd", "1900-02-28", "1904-02-29"},
		{"60", "yyyy-mm-dd", "1900-02-28", "1904-03-01"},
		{"61", "yyyy-mm-dd", "1900-03-01", "1904-03-02"},

		// These were the names that did not follow the format.
		{"43862", "dd.mm.yyyy", "01.02.2020", "02.02.2024"},
		{"43862", `[$-409]mmm\-yy;@`, "Feb-20", "Feb-24"},
		{"43862", `[$-F800]dddd\,\ mmmm\ dd\,\ yyyy`, "Saturday, February 01, 2020", "Friday, February 02, 2024"},
		{"43862.75", `yyyy\-mm\-dd`, "2020-02-01", "2024-02-02"},
		{"43862", "m-d-yyyy", "2-1-2020", "2-2-2024"},
		{"43862", "ddd d mmm", "Sat 1 Feb", "Fri 2 Feb"},
		{"43862", "d+m(yy)!^&'~{}<>=$,.:/-", "1+2(20)!^&'~{}<>=$,.:/-", "2+2(24)!^&'~{}<>=$,.:/-"},
		{"43862", `_("Day"\ d" of "MMMM_)*-`, "Day 1 of February", "Day 2 of February"},
		{"43862.75", "dd/mm/yyyy\nhh:mm", "01/02/2020\n18:00", "02/02/2024\n18:00"},
		{"43862", `yyyy"年"m"月"d"日"`, "2020年2月1日", "2024年2月2日"},
		{"0.75", "h:mm AM/PM", "6:00 PM", "6:00 PM"},
		{"0.25", "h:mm AM/PM", "6:00 AM", "6:00 AM"},
		{"0.75", "h:mm;h:mm AM/PM", "18:00", "18:00"},
		{"0.754224537037037", "h.m.s", "18.6.5", "18.6.5"},
		{"0.754224537037037", "HH:MM:SS", "18:06:05", "18:06:05"},
		{"0.754224537037037", "MM:SS HH:MM", "06:05 18:06", "06:05 18:06"},
		{"0.754224537037037", `h" hours and "mm" minutes"`, "18 hours and 06 minutes", "18 hours and 06 minutes"},
		{"43862.754224537037", "mm/dd hh:mm mm:ss", "02/01 18:06 06:05", "02/02 18:06 06:05"},

		// The number of hours, minutes or seconds can be larger than on a clock.
		{"0.4375", "[h]:mm", "10:30", "10:30"},
		{"0", "[h]:mm", "00:00", "00:00"},
		{"0.375", "[h]:mm", "09:00", "09:00"},
		{"0.375", "[HH]:MM:SS", "09:00:00", "09:00:00"},
		{"0.4375", "[hhh]:mm", "010:30", "010:30"},
		{"1.52083333333333", "[h]:mm", "36:30", "36:30"},
		{"0.99999999999", "[h]:mm", "24:00", "24:00"},
		{"0.754224537037037", "[h]:mm:ss.0", "18:06:05.0", "18:06:05.0"},
		{"0.754224537037037", `[h]"h "m"m"`, "18h 6m", "18h 6m"},
		{"0.754224537037037", "[h]", "18", "18"},
		{"1.52083333333333", "[m]", "2190", "2190"},
		{"0.00347222222222222", "[m]:ss", "5:00", "5:00"},
		{"0.00347222222222222", "[mm]:ss", "05:00", "05:00"},
		{"0.754224537037037", "[s].00", "65165.00", "65165.00"},
		{"0.0000578703703703704", "[sss]", "005", "005"},
		{"43862.75", "d [h]", "1 1052706", "2 1052706"},
		{"-1.52083333333333", "[h]:mm", "-36:30:00", "-36:30:00"},

		// A date or a time with another format is read as below the header.
		{"43862", "[$-411]ge.m.d", "2020-02-01", "2024-02-02"},
		{"43862.75", "mmmmm", "2020-02-01 18:00:00", "2024-02-02 18:00:00"},
		{"0.75", `上午/下午h"时"`, "18:00:00", "18:00:00"},
		{"0.75", "h a/p", "18:00:00", "18:00:00"},
		{"1.5", `[h]"时"e`, "36:00:00", "36:00:00"},
		{"3000000", "yyyy-mm-dd", "3000000", "3000000"},
		{"-700000", "yyyy-mm-dd", "-700000", "-700000"},

		{"2020", "general", "2020", "2020"},
		{"12345678901234567", "@", "12345678901234567", "12345678901234567"},
		{"12345678901234567", "0000", "12345678901234567", "12345678901234567"},
		{"1.50", "general", "1.5", "1.5"},
		{"1", `"Q"0`, "Q1", "Q1"},
		{"0.5", "0%", "50%", "50%"},
		{"1.256", "0.00", "1.26", "1.26"},
		{"1234.5", `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`, " 1234.50", " 1234.50"},
		{"1234.5", `_-* #,##0.00\ "€"_-;\-* #,##0.00\ "€"_-`, " 1234.50 €", " 1234.50 €"},
	} {
		for date1904, want := range map[bool]string{false: c.want, true: c.want1904} {
			path := xlsxNumbers(t, date1904, c.format, c.value, "1")
			if iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetHeader(1).Read(); iod.Error != nil || iod.SeriesMeta[0].Name != want {
				t.Errorf("%s with the format %s, days from 1904 %v: expected %s, got %v, %v", c.value, c.format, date1904, want, iod.SeriesMeta, iod.Error)
			}
		}
	}

	// A date can be a text in the file (d). An empty text is no name, also when the format adds
	// something to it. A name does not follow a format with more than 255 characters, because the
	// time for such a name is quadratic.
	for _, c := range [][4]string{
		{"d", "<v>2020-02-01T00:00:00.000</v>", "mmm-yy", "Feb-20"},
		{"d", "<v>2020-02-01</v>", "mmm-yy", "Feb-20"},
		{"d", "<v>2020-02-01T18:05:06Z</v>", "h:mm AM/PM", "6:05 PM"},
		{"d", "<v>2020-02-01T00:00:00.000</v>", "general", "2020-02-01"},
		{"d", "<v>2020-02-01T00:00:00.000</v>", "[$-411]ge.m.d", "2020-02-01"},
		{"d", "<v>2020-02-01T18:05:06.5</v>", "", "2020-02-01 18:05:06.5"},
		{"d", "<v>18:05:06</v>", "h:mm", "18:05"},
		{"d", "<v>18:05:06</v>", "general", "18:05:06"},
		{"d", "<v>18:05:06</v>", "[h]:mm", "18:05"},
		{"d", "<v>09:30:00.000</v>", `[$-409]h:mm\ AM/PM;@`, "9:30 AM"},
		{"d", "<v>00:15:01.100</v>", "mm:ss.0", "15:01.1"},
		{"d", "<v>PT36H30M0S</v>", "[h]:mm", "36:30"},
		{"d", "<v>PT36H30M0S</v>", `d" days "h:mm`, "1 days 12:30"},
		{"d", "<v>PT36H30M0S</v>", "yyyy-mm-dd", "1900-01-01"},
		{"d", "<v>1900-01-01T12:30:00.000Z</v>", "[h]:mm", "1900-01-01 12:30:00"},
		{"d", "<v>1900-01-01T12:30:00.000Z</v>", "d [h]:mm", "1900-01-01 12:30:00"},
		{"d", "<v>1899-12-30T12:30:00.000Z</v>", "[h]:mm", "1899-12-30 12:30:00"},
		{"d", "<v>1899-12-30T12:30:00.000Z</v>", "h:mm", "12:30"},
		{"inlineStr", "<is><t>a</t></is>", `@" (kg)"`, "a (kg)"},
		{"str", "<v>a</v>", `@" (kg)"`, "a (kg)"},
		{"str", "<v></v>", `@" (kg)"`, ""},
		{"str", "<v>a</v>", "@" + strings.Repeat("-", 254), "a" + strings.Repeat("-", 254)},
		{"str", "<v>a</v>", "@" + strings.Repeat("-", 255), "a"},
		{"n", "<v>1.5</v>", "0.00" + strings.Repeat("-", 251), "1.50" + strings.Repeat("-", 251)},
		{"n", "<v>1.5</v>", "0.00" + strings.Repeat("-", 252), "1.5"},
		{"n", "<v>43862</v>", `yyyy"` + strings.Repeat("é", 249) + `"`, "2020" + strings.Repeat("é", 249)},
		{"n", "<v>43862</v>", `yyyy"` + strings.Repeat("é", 250) + `"`, "2020-02-01"},
	} {
		parts := sheetParts(t, worksheet("", `<row><c s="0" t="`+c[0]+`">`+c[1]+`</c></row>`, ""))
		parts["xl/styles.xml"] = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts><numFmt numFmtId="200" formatCode='` + c[2] + `'/></numFmts>` +
			`<cellXfs><xf numFmtId="200"/></cellXfs></styleSheet>`
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, parts)).SetSheet("s").Read()
		got := ""
		if len(iod.Series) == 1 {
			got = iod.SeriesMeta[0].Name
		}
		if iod.Error != nil || got != c[3] || (got == "") != (len(iod.Series) == 0) {
			t.Errorf("%s of the type %s with the format %s: expected %q, got %v, %v", c[1], c[0], c[2], c[3], iod.SeriesMeta, iod.Error)
		}
	}

	// The formats 41 and 43 are for numbers with separators. Their definition depends on the
	// country, but the name does not.
	for _, c := range [][3]string{
		{"41", `_-* #,##0\ _€_-;\-* #,##0\ _€_-;_-* "-"\ _€_-;_-@_-`, " 1234"},
		{"43", `_-* #,##0.00\ _€_-;\-* #,##0.00\ _€_-;_-* "-"??\ _€_-;_-@_-`, " 1234.40"},
		{"43", `_ * #,##0.00_ ;_ * \-#,##0.00_ ;_ * "-"??_ ;_ @_ `, " 1234.40"},
		{"43", "yyyy", "1903"},
		{"44", `_-* #,##0.00\ "€"_-;\-* #,##0.00\ "€"_-;_-* "-"??\ "€"_-;_-@_-`, " 1234.40 €"},
		{"200", `_-* #,##0.00\ _€_-;\-* #,##0.00\ _€_-;_-* "-"??\ _€_-;_-@_-`, "1234.4"},
	} {
		parts := sheetParts(t, worksheet("", `<row><c s="0"><v>1234.4</v></c></row>`, ""))
		parts["xl/styles.xml"] = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts><numFmt numFmtId="` + c[0] + `" formatCode='` + c[1] + `'/></numFmts>` +
			`<cellXfs><xf numFmtId="` + c[0] + `"/></cellXfs></styleSheet>`
		if iod := FromXlsx(ctx).SetPath(xlsxParts(t, parts)).SetSheet("s").Read(); iod.Error != nil || len(iod.Series) != 1 || iod.SeriesMeta[0].Name != c[2] {
			t.Errorf("the format %s with the definition %s: expected %q, got %v, %v", c[0], c[1], c[2], iod.SeriesMeta, iod.Error)
		}
	}

	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	row := sheet.AddRow()
	row.AddCell().SetBool(true)
	// The format of a text can add something to it. Some of them hide the text.
	texts := [][2]string{{`@" (kg)"`, "a  (kg)"}, {`0;-0;0;"in "@`, "in a "}, {`_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`, "a "}, {"0.00", "a "}, {`;;;""`, "a "}, {`0;0;0;"x"`, "a "}}
	for _, c := range texts {
		cell := row.AddCell()
		cell.SetString("a ")
		cell.NumFmt = c[0]
	}
	path := filepath.Join(t.TempDir(), "in.xlsx")
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read()
	if iod.Error != nil || len(iod.Series) != 1+len(texts) || iod.SeriesMeta[0].Name != "TRUE" {
		t.Fatalf("expected %d columns and the name TRUE, got %v, %v", 1+len(texts), iod.SeriesMeta, iod.Error)
	}
	for i, c := range texts {
		if got := iod.SeriesMeta[1+i].Name; got != c[1] {
			t.Errorf("a text with the format %s: expected %q, got %q", c[0], c[1], got)
		}
	}
}

// Every kind of text is read as it is in the file. An inline text and the text of a formula
// lost the spaces at their ends, and <row spans="1:2"> in a text was changed.
func Test_IoXlsx_ReadTexts(t *testing.T) {
	const text = `<t>  two_x001F_spaces, <![CDATA[<row spans="1:2"> & ]]>&lt;v&gt;&#10;</t>`
	const want = "  two\x1fspaces, <row spans=\"1:2\"> & <v>\n"
	parts := `<r><rPr><b/></rPr><t>  two_x001F_spaces, </t></r><r><t>&lt;row spans="1:2"&gt; &amp; &lt;v&gt;` + "\n" + `</t></r><rPh sb="0" eb="1"><t>how to say it</t></rPh>`

	cells := []string{
		`<c t="inlineStr"><is>` + text + `</is></c>`,
		`<c t="inlineStr"><is>` + parts + `</is></c>`,
		`<c t="str"><f>A1</f>` + strings.ReplaceAll(text, "t>", "v>") + `</c>`,
		`<c t="s"><v> 0 </v></c>`,
		`<c t="s"><v>1</v></c>`,
	}
	sheet := worksheet("", `<row>`+strings.Join(cells, "")+`</row><row>`+strings.Join(cells, "")+`</row>`, "")
	path := xlsxSheet(t, sheet, strings.TrimSuffix(strings.TrimPrefix(text, "<t>"), "</t>"), `</t>`+parts+`<t>`)

	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if len(iod.Series) != len(cells) {
		t.Fatalf("expected %d columns, got %d", len(cells), len(iod.Series))
	}
	for j, cell := range cells {
		if name, got := iod.SeriesMeta[j].Name, iod.At(j).Get(0); name != want || got != want {
			t.Errorf("%s: expected %q, got the name %q and the text %q", cell, want, name, got)
		}
	}
}

// Some programs write a date as text. Other cells have a type, too.
func Test_IoXlsx_ReadTypesOfCells(t *testing.T) {
	day := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	at := time.Date(2020, 1, 31, 10, 20, 30, 5e8, time.UTC)
	for _, c := range []struct {
		type_  string
		values []string
		want   []any
	}{
		{"d", []string{"2020-01-31T10:20:30.5Z", "2020-01-31T10:20:30.5", "2020-01-31", "2020-01-31T00:00", "2020-01-31T00:00Z"}, []any{at, at, day, day, day}},
		{"d", []string{"10:20:30", "10:20:30.500", "PT36H30M0S", "PT0.5S", "PT", "0", "xZ"}, []any{"10:20:30", "10:20:30.5", "36:30:00", "00:00:00.5", "PT", "0", "xZ"}},
		{"b", []string{"1", "0", " 1 "}, []any{true, false, true}},
		{"n", []string{"1", " 2\n", "-3"}, []any{int64(1), int64(2), int64(-3)}},
		{"e", []string{"#N/A", "#DIV/0!"}, []any{"#N/A", "#DIV/0!"}},
	} {
		rows := `<row><c t="inlineStr"><is><t>a</t></is></c></row>`
		for _, value := range c.values {
			rows += `<row><c t="` + c.type_ + `"><v>` + value + `</v></c></row>`
		}
		iod := FromXlsx(ctx).SetPath(xlsxSheet(t, worksheet("", rows, ""))).SetSheet("s").Read()
		if iod.Error != nil {
			t.Errorf("type %s: %v", c.type_, iod.Error)
		} else if got := elements(iod.At(0)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("type %s: expected %v, got %v", c.type_, c.want, got)
		}
	}

	// Some programs write a time of day with the date of the number 0. Other dates are dates, also
	// with a format for hours: SheetJS 0.18 writes 1900-01-01T12:30 for 60:30, and SheetJS 0.20
	// writes it for 36:30.
	for _, c := range []struct {
		value, format, date1904 string
		want                    any
	}{
		{"1899-12-30T18:05:06.500", "h:mm", "false", "18:05:06.5"},
		{"1904-01-01T18:05:06.500", "h:mm", "true", "18:05:06.5"},
		{"1899-12-30T00:00:00.000", "h:mm", "false", "00:00:00"},
		{"1899-12-30T18:00:00.000", "yyyy", "false", time.Date(1899, 12, 30, 18, 0, 0, 0, time.UTC)},
		{"1899-12-31T18:00:00.000", "h:mm", "false", time.Date(1899, 12, 31, 18, 0, 0, 0, time.UTC)},
		{"2020-01-31T18:00:00.000", "h:mm", "false", time.Date(2020, 1, 31, 18, 0, 0, 0, time.UTC)},
		{"1850-01-31T18:00:00.000", "h:mm", "false", time.Date(1850, 1, 31, 18, 0, 0, 0, time.UTC)},
		{"1899-12-30T18:00:00.000", "[h]:mm", "false", time.Date(1899, 12, 30, 18, 0, 0, 0, time.UTC)},
		{"1900-01-01T12:30:00.000", "[h]:mm", "false", time.Date(1900, 1, 1, 12, 30, 0, 0, time.UTC)},
		{"1904-01-01T18:00:00.000", "[h]:mm", "true", time.Date(1904, 1, 1, 18, 0, 0, 0, time.UTC)},
		{"2020-01-31T18:00:00.000", "[h]:mm", "false", time.Date(2020, 1, 31, 18, 0, 0, 0, time.UTC)},
		{"18:00:00.000", "h:mm", "false", "18:00:00"},
		{"18:00:00.000", "[h]:mm", "true", "18:00:00"},
		{"18:00:00.000", "yyyy", "false", "18:00:00"},
		{"PT36H30M0S", "h:mm", "false", "36:30:00"},
	} {
		parts := sheetParts(t, worksheet("", `<row><c t="str"><v>a</v></c></row><row><c t="d" s="0"><v>`+c.value+`</v></c></row>`, ""))
		parts["xl/styles.xml"] = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts><numFmt numFmtId="200" formatCode="` + c.format + `"/></numFmts>` +
			`<cellXfs><xf numFmtId="200"/></cellXfs></styleSheet>`
		parts["xl/workbook.xml"] = strings.Replace(parts["xl/workbook.xml"], `date1904="false"`, `date1904="`+c.date1904+`"`, 1)
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, parts)).SetSheet("s").Read()
		if iod.Error != nil {
			t.Errorf("%s with the format %s: %v", c.value, c.format, iod.Error)
		} else if got := elements(iod.At(0)); !reflect.DeepEqual(got, []any{c.want}) {
			t.Errorf("%s with the format %s: expected %v, got %v", c.value, c.format, c.want, got)
		}
	}
}

// A cell that cannot be read is an error with the name of the cell. A position far outside of
// a sheet used all memory.
func Test_IoXlsx_ReadInvalidCells(t *testing.T) {
	for rows, want := range map[string]string{
		`<row r="3"><c r="C3" t="s"><v>1</v></c></row>`:           "cell C3: the file has no text 1",
		`<row r="3"><c r="C3" t="s"><v>-1</v></c></row>`:          "cell C3: the file has no text -1",
		`<row r="3"><c r="C3" t="s"><v>x</v></c></row>`:           "cell C3: the file has no text x",
		`<row r="3"><c r="C3" t="x"><v>1</v></c></row>`:           "cell C3: the type x is not known",
		`<row r="3"><c r="ZZZZ3"><v>1</v></c></row>`:              `row 3: a sheet has no cell "ZZZZ3"`,
		`<row r="3"><c r="MWLQKWY3"><v>1</v></c></row>`:           `row 3: a sheet has no cell "MWLQKWY3"`,        // column 2^32+3
		`<row r="3"><c r="GKGWBYLWRXTLPS3"><v>1</v></c></row>`:    `row 3: a sheet has no cell "GKGWBYLWRXTLPS3"`, // column 2^64+3
		`<row r="3"><c r="3"><v>1</v></c></row>`:                  `row 3: a sheet has no cell "3"`,
		`<row r="999999999"><c r="A999999999"><v>1</v></c></row>`: "a sheet has no row 999999999",
		`<row r="-1"><c r="A1"><v>1</v></c></row>`:                "a sheet has no row -1",
		`<row r="0"><c r="A1"><v>1</v></c></row>`:                 "a sheet has no row 0",

		// These values replaced each other.
		`<row r="3"><c r="C3"><v>1</v></c></row><row r="3"><c r="C3"><v>2</v></c></row>`: "cell C3: the sheet has two values for it",
		`<row r="3"><c r="C3"><v>1</v></c><c r="C3"><v>2</v></c></row>`:                  "cell C3: the sheet has two values for it",
		`<row r="2"><c><v>1</v></c></row><row r="1"/><row><c><v>2</v></c></row>`:         "cell A2: the sheet has two values for it",
		`<row r="3"><c r="C3"><v>1</v></c>`:                                              "xl/worksheets/sheet1.xml",
	} {
		iod := FromXlsx(ctx).SetPath(xlsxSheet(t, worksheet("", rows, ""), "text 0")).SetSheet("s").Read()
		if iod.Error == nil || !strings.Contains(iod.Error.Error(), want) {
			t.Errorf("%s: expected an error with %q, got %v", rows, want, iod.Error)
		}
	}

	// The last cell of Excel is XFD1048576. This package could write larger sheets before.
	large := `<row r="1048577"><c r="XFE1048577"><v>5</v></c></row>`
	iod := FromXlsx(ctx).SetPath(xlsxSheet(t, worksheet("", large, ""))).SetSheet("s").SetHeader(1048576).Read()
	if iod.Error != nil || len(iod.Series) != 16385 || iod.SeriesMeta[16384].Name != "5" {
		t.Errorf("expected 16385 columns, got %d, %v", len(iod.Series), iod.Error)
	}
}

// The relations of a file give the names of its parts. Most files use the same names for the
// texts and the formats, and some files do not have their relations.
func Test_IoXlsx_ReadWithoutRelations(t *testing.T) {
	file := xlsx.NewFile()
	sheet, err := file.AddSheet("s")
	if err != nil {
		t.Fatal(err)
	}
	header, row := sheet.AddRow(), sheet.AddRow()
	header.AddCell().SetString("text")
	header.AddCell().SetString("day")
	row.AddCell().SetString("x")
	row.AddCell().SetFloatWithFormat(43862, "yyyy-mm-dd")
	parts, err := file.MarshallParts()
	if err != nil {
		t.Fatal(err)
	}

	const name = "xl/_rels/workbook.xml.rels"
	relation := regexp.MustCompile(`<Relationship [^>]*/(sharedStrings|styles)"[^>]*></Relationship>`)
	if found := relation.FindAllString(parts[name], -1); len(found) != 2 {
		t.Fatalf("expected two relations, got %v in %s", found, parts[name])
	}
	for what, text := range map[string]string{
		"without the relations":       "",
		"with relations to no part":   `<Relationship Id="x" Target="no.xml" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/$1"/>`,
		"with relations to the parts": "$0",
	} {
		changed := maps.Clone(parts)
		changed[name] = relation.ReplaceAllString(parts[name], text)
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, changed)).SetSheet("s").Read()
		if iod.Error != nil || len(iod.Series) != 2 {
			t.Errorf("%s: expected two columns, got %v, %v", what, iod.SeriesMeta, iod.Error)
		} else if text, day := iod.At(0).Get(0), iod.At(1).Get(0); text != "x" || day != time.Date(2020, 2, 1, 0, 0, 0, 0, time.UTC) {
			t.Errorf("%s: expected x and 2020-02-01, got %v and %v", what, text, day)
		}
	}

	// A file does not need to have these parts. A cell without a valid format is a number.
	rows := `<row><c t="inlineStr"><is><t>a</t></is></c></row><row><c s="0"><v>1.5</v></c></row><row><c s="-1"><v>2.5</v></c></row><row><c s="9"><v>3.5</v></c></row>`
	parts = sheetParts(t, worksheet("", rows, ""))
	delete(parts, "xl/sharedStrings.xml")
	delete(parts, "xl/styles.xml")
	iod := FromXlsx(ctx).SetPath(xlsxParts(t, parts)).SetSheet("s").Read()
	if iod.Error != nil || len(iod.Series) != 1 || iod.SeriesMeta[0].Name != "a" || !reflect.DeepEqual(elements(iod.At(0)), []any{1.5, 2.5, 3.5}) {
		t.Errorf("without the parts: expected the column a with 1.5, 2.5 and 3.5, got %v, %v, %v", iod.SeriesMeta, iod.Series, iod.Error)
	}
}

// The name of a part can start at the folder xl or at the root of the file. Some programs write
// a name from the root without the slash at the start.
func Test_IoXlsx_ReadTargets(t *testing.T) {
	parts := sheetParts(t, worksheet("", `<row><c><v>10</v></c></row><row><c><v>1</v></c></row>`, ""))
	const name, target = "xl/_rels/workbook.xml.rels", `Target="worksheets/sheet1.xml"`
	if strings.Count(parts[name], target) != 1 {
		t.Fatalf("expected the target of a sheet in %s", parts[name])
	}
	for other, found := range map[string]bool{
		"worksheets/sheet1.xml": true, "/xl/worksheets/sheet1.xml": true, "xl/worksheets/sheet1.xml": true,
		"./worksheets/sheet1.xml": true, "../xl/worksheets/sheet1.xml": true, "Worksheets/Sheet1.xml": true,
		"worksheets/sheet2.xml": false, "/worksheets/sheet1.xml": false, "sheet1.xml": false, "": false,
	} {
		changed := maps.Clone(parts)
		changed[name] = strings.Replace(parts[name], target, `Target="`+other+`"`, 1)
		iod := FromXlsx(ctx).SetPath(xlsxParts(t, changed)).SetSheet("s").Read()
		if found && (iod.Error != nil || len(iod.Series) != 1 || iod.SeriesMeta[0].Name != "10") {
			t.Errorf("target %q: expected the column 10, got %v, %v", other, iod.SeriesMeta, iod.Error)
		} else if !found && (iod.Error == nil || iod.Error.Error() != "Sheet s not found") {
			t.Errorf("target %q: expected that the sheet is not found, got %v, %v", other, iod.SeriesMeta, iod.Error)
		}
	}
}

// The file can have other sheets and other parts. They were all copied to memory, and a
// folder with compressed data was an error.
func Test_IoXlsx_ReadOtherParts(t *testing.T) {
	const main = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	const relation = `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
	const empty = `<row r="1048576" hidden="1"/>` // Excel does not need a row for every number
	parts := [][2]string{
		{"xl/workbook.xml", `<workbook ` + main + `><sheets><sheet name="Chart1" sheetId="1" r:id="rId9"/><sheet name="data" sheetId="3" r:id="rId1"/>` +
			`<sheet name="other" sheetId="2" r:id="rId2"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1` + relation + `worksheet" Target="/xl/worksheets/first.xml"/>` +
			`<Relationship Id="rId2` + relation + `worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId3` + relation + `sharedStrings" Target="texts/all.xml"/>` +
			`<Relationship Id="rId4` + relation + `styles" Target="/xl/Formats.xml"/>` +
			`<Relationship Id="rId9` + relation + `chartsheet" Target="chartsheets/sheet1.xml"/></Relationships>`},
		{"xl/texts/all.xml", `<sst ` + main + `><si><t>a</t></si></sst>`},
		{"xl/formats.xml", `<styleSheet ` + main + `><numFmts count="1"><numFmt numFmtId="170" formatCode="yyyy\-mm"/></numFmts>` +
			`<cellStyleXfs><xf numFmtId="2"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0"/><xf numFmtId="170"/><xf numFmtId="14"/></cellXfs></styleSheet>`},
		{"xl/worksheets/first.xml", `<worksheet ` + main + `><sheetData><row><c t="s"><v>0</v></c><c s="1"><v>43862</v></c></row>` +
			`<row><c s="1"><v>43861</v></c><c s="2"><v>43862</v></c></row>` + empty + `</sheetData></worksheet>`},
		{"xl/worksheets/sheet1.xml", `<worksheet ` + main + `><sheetData><row><c><v>7</v></c></row>` + empty + `</sheetData></worksheet>`},
		{"xl/chartsheets/sheet1.xml", `<chartsheet ` + main + `/>`},
		{"xl/media/picture.png", strings.Repeat("\x00", 30<<20)},
		{"xl/folder_", ""},
	}

	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, part := range parts {
		w, err := z.Create(part[0])
		if err == nil {
			_, err = io.WriteString(w, part[1])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	unknown, err := z.CreateRaw(&zip.FileHeader{Name: "xl/worksheets/old.xml", Method: 99, CompressedSize64: 3, UncompressedSize64: 3})
	if err == nil {
		_, err = unknown.Write([]byte("???"))
	}
	if err == nil {
		err = z.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "in.xlsx")
	// The package zip does not write the data of a folder.
	if err := os.WriteFile(path, bytes.ReplaceAll(b.Bytes(), []byte("xl/folder_"), []byte("xl/folder/")), 0600); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	iod := FromXlsx(ctx).SetPath(path).SetSheet("data").Read()
	runtime.ReadMemStats(&after)
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	day := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	if len(iod.Series) != 2 || iod.SeriesMeta[0].Name != "a" || iod.SeriesMeta[1].Name != "2020-02" ||
		!reflect.DeepEqual(elements(iod.At(0)), []any{day}) || !reflect.DeepEqual(elements(iod.At(1)), []any{day.AddDate(0, 0, 1)}) {
		t.Errorf("expected the columns a and 2020-02 with one date, got %v %v", iod.SeriesMeta, iod.Series)
	}
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 5 {
		t.Errorf("expected less than 5 MB for 4 cells, got %d", used)
	}

	// A sheet with a chart has no cells. It was the sheet of another part, when the number was the same.
	for _, name := range []string{"Chart1", "", "Data"} {
		if iod := FromXlsx(ctx).SetPath(path).SetSheet(name).Read(); iod.Error == nil || iod.Error.Error() != "Sheet "+name+" not found" {
			t.Errorf("%q: expected that the sheet is not found, got %d columns, %v", name, len(iod.Series), iod.Error)
		}
	}
}

// A part that has something else in it is an error. Without a check, such a sheet is a table
// without columns.
func Test_IoXlsx_ReadPartsWithOtherContent(t *testing.T) {
	parts := sheetParts(t, worksheet("", `<row><c><v>1</v></c></row>`, ""))
	for _, name := range []string{"xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml", "xl/sharedStrings.xml", "xl/styles.xml"} {
		if iod := FromXlsx(ctx).SetPath(xlsxParts(t, parts)).SetSheet("s").Read(); iod.Error != nil || len(iod.Series) != 1 {
			t.Fatalf("expected one column, got %v, %v", iod.SeriesMeta, iod.Error)
		}
		for _, content := range []string{
			"", `<?xml version="1.0" encoding="UTF-8"?>`, "no XML", `<html><body><table><tr><td>1</td></tr></table></body></html>`,
			`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"></worksheet>`,
		} {
			changed := maps.Clone(parts)
			changed[name] = content
			iod := FromXlsx(ctx).SetPath(xlsxParts(t, changed)).SetSheet("s").Read()
			if iod.Error == nil || !strings.Contains(iod.Error.Error(), name) {
				t.Errorf("%s with the content %q: expected an error with its name, got %v, %v", name, content, iod.SeriesMeta, iod.Error)
			}
		}
	}
}

// A damaged file is an error, also when the damage is after the last row.
func Test_IoXlsx_ReadDamagedFile(t *testing.T) {
	for _, damaged := range []string{"<v>1</v>", "after the rows"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		in, err := zip.OpenReader(xlsxSheet(t, worksheet("", `<row><c><v>1</v></c></row>`, strings.Repeat(" ", 10_000)+"<!-- after the rows -->")))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range in.File {
			content, err := part.Open()
			if err != nil {
				t.Fatal(err)
			}
			w, err := z.CreateHeader(&zip.FileHeader{Name: part.Name, Method: zip.Store})
			if err == nil {
				_, err = io.Copy(w, content)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		in.Close()
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "in.xlsx")
		other := strings.NewReplacer("1", "2", "after", "other").Replace(damaged)
		if err := os.WriteFile(path, bytes.Replace(b.Bytes(), []byte(damaged), []byte(other), 1), 0600); err != nil {
			t.Fatal(err)
		}
		if iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read(); !errors.Is(iod.Error, zip.ErrChecksum) {
			t.Errorf("%s: expected an error about the checksum, got %v", damaged, iod.Error)
		}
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
	withFormats := xlsxSheet(t, worksheet("", `<row r="1"><c><v>1</v></c></row><row r="3"><c><v>2</v></c></row><row r="4"><c s="0"/></row><row r="5"/>`,
		`<rowBreaks count="2"><brk id="4"/><brk id="5"/></rowBreaks>`))
	lastRowFirst := xlsxSheet(t, worksheet("", `<row r="3"><c r="A3"><v>2</v></c></row><row r="1"><c r="A1"><v>1</v></c></row>`, ""))
	for _, path := range []string{path, withFormats, lastRowFirst} {
		for _, header := range []int{-1, 3, 4, 100} {
			iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetHeader(header).Read()
			if iod.Error == nil || !strings.Contains(iod.Error.Error(), fmt.Sprintf("SetHeader(%d): the sheet has 3 rows", header)) {
				t.Errorf("SetHeader(%d): expected an error, got %v", header, iod.Error)
			}
		}
	}

	path = xlsxFile(t, []string{"a title", "", "", "and a date"}, []string{"a", "b"}, []string{"1", "2"})
	for _, rows := range []int{-1, 1, math.MaxInt} {
		iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetHeader(1).SetRows(rows).Read()
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		if len(iod.Series) != 2 || iod.SeriesMeta[1].Name != "b" || iod.NRows() != 1 || iod.Series[1].Get(0) != int64(2) {
			t.Errorf("SetHeader(1), SetRows(%d): expected the columns a and b with 1 and 2, got %v", rows, iod.SeriesMeta)
		}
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
