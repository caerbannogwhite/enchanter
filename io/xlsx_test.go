package io

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
