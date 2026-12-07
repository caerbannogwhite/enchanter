package io

import (
	"archive/zip"
	"bytes"
	"fmt"
	"math"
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

// A row can be shorter than the header, and cells without text to the right of
// the table are ignored. Text in such a cell is an error that names the row as
// the spreadsheet counts it. It used to crash.
func Test_IoXlsx_ReadRowsOfAnotherLength(t *testing.T) {
	path := xlsxFile(t, []string{"a", "b"}, []string{"x", "y", "", ""}, []string{"z"})
	iod := FromXlsx(ctx).SetPath(path).SetSheet("s").Read()
	if iod.Error != nil {
		t.Fatal(iod.Error)
	}
	if want, got := []string{"y", ""}, iod.ByName("b").Data(); len(iod.Series) != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("expected 2 columns and b = %q, got %d and %q", want, len(iod.Series), got)
	}

	path = xlsxFile(t, []string{"a", "b"}, []string{"x", "y"}, []string{"z", "w", "", "a note"})
	for _, guessLen := range []int{1, 100} {
		for _, nullValues := range []bool{false, true} {
			iod := FromXlsx(ctx).SetPath(path).SetSheet("s").SetGuessDataTypeLen(guessLen).SetNullValues(nullValues).Read()
			if iod.Error == nil || !strings.Contains(iod.Error.Error(), "row 3") {
				t.Errorf("expected an error for row 3, got %v", iod.Error)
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
