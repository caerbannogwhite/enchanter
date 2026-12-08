package io

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

func Test_FromCsv(t *testing.T) {

	data := `name,age,weight,junior
Alice C,29,75.0,F
John Doe,30,80.5,true
Bob,31,85.0,T
Jane H,25,60.0,false
Mary,28,70.0,false
Oliver,32,90.0,true
Ursula,27,65.0,f
Charlie,33,95.0,t
`

	// Create a new dataframe from the CSV data.
	iod := FromCsv(ctx).
		SetReader(strings.NewReader(data)).
		SetDelimiter(',').
		SetHeader(true).
		SetGuessDataTypeLen(3).
		Read()

	if iod.Error != nil {
		t.Error(iod.Error)
	}

	// Check the number of rows.
	if iod.NRows() != 8 {
		t.Error("Expected 8 rows, got", iod.NRows())
	}

	// Check the number of columns.
	if iod.NCols() != 4 {
		t.Error("Expected 4 columns, got", iod.NCols())
	}

	// Check the column names.
	if iod.SeriesMetaAt(0).Name != "name" {
		t.Error("Expected 'name', got", iod.SeriesMetaAt(0).Name)
	}

	if iod.SeriesMetaAt(1).Name != "age" {
		t.Error("Expected 'age', got", iod.SeriesMetaAt(1).Name)
	}

	if iod.SeriesMetaAt(2).Name != "weight" {
		t.Error("Expected 'weight', got", iod.SeriesMetaAt(2).Name)
	}

	if iod.SeriesMetaAt(3).Name != "junior" {
		t.Error("Expected 'junior', got", iod.SeriesMetaAt(3).Name)
	}

	// Check the column types.
	if iod.Types()[0] != meta.StringType {
		t.Error("Expected String, got", iod.Types()[0].String())
	}

	if iod.Types()[1] != meta.Int64Type {
		t.Error("Expected Int64, got", iod.Types()[1].String())
	}

	if iod.Types()[2] != meta.Float64Type {
		t.Error("Expected Float64, got", iod.Types()[2].String())
	}

	if iod.Types()[3] != meta.BoolType {
		t.Error("Expected Bool, got", iod.Types()[3].String())
	}

	// Check the values.
	if iod.At(0).Data().([]string)[0] != "Alice C" {
		t.Error("Expected 'Alice C', got", iod.At(0).Data().([]string)[0])
	}

	if iod.At(0).Data().([]string)[1] != "John Doe" {
		t.Error("Expected 'John Doe', got", iod.At(0).Data().([]string)[1])
	}

	if iod.At(0).Data().([]string)[2] != "Bob" {
		t.Error("Expected 'Bob', got", iod.At(0).Data().([]string)[2])
	}

	if iod.At(0).Data().([]string)[3] != "Jane H" {
		t.Error("Expected 'Jane H', got", iod.At(0).Data().([]string)[3])
	}

	if iod.At(1).Data().([]int64)[4] != 28 {
		t.Error("Expected 28, got", iod.At(1).Data().([]int64)[4])
	}

	if iod.At(1).Data().([]int64)[5] != 32 {
		t.Error("Expected 32, got", iod.At(1).Data().([]int64)[5])
	}

	if iod.At(1).Data().([]int64)[6] != 27 {
		t.Error("Expected 27, got", iod.At(1).Data().([]int64)[6])
	}

	if iod.At(1).Data().([]int64)[7] != 33 {
		t.Error("Expected 33, got", iod.At(1).Data().([]int64)[7])
	}

	if iod.At(2).Data().([]float64)[0] != 75.0 {
		t.Error("Expected 75.0, got", iod.At(2).Data().([]float64)[0])
	}

	if iod.At(2).Data().([]float64)[1] != 80.5 {
		t.Error("Expected 80.5, got", iod.At(2).Data().([]float64)[1])
	}

	if iod.At(2).Data().([]float64)[2] != 85.0 {
		t.Error("Expected 85.0, got", iod.At(2).Data().([]float64)[2])
	}

	if iod.At(2).Data().([]float64)[3] != 60.0 {
		t.Error("Expected 60.0, got", iod.At(2).Data().([]float64)[3])
	}

	if iod.At(3).Data().([]bool)[4] != false {
		t.Error("Expected false, got", iod.At(3).Data().([]bool)[4])
	}

	if iod.At(3).Data().([]bool)[5] != true {
		t.Error("Expected true, got", iod.At(3).Data().([]bool)[5])
	}

	if iod.At(3).Data().([]bool)[6] != false {
		t.Error("Expected false, got", iod.At(3).Data().([]bool)[6])
	}

	if iod.At(3).Data().([]bool)[7] != true {
		t.Error("Expected true, got", iod.At(3).Data().([]bool)[7])
	}
}

func Test_FromCsvWithDates(t *testing.T) {

	data := `name,last name,DOB,last seen
Jackson,Lamb,1950-01-01,2025-01-01 12:00:00
River,Cartwright,1991-02-02,2025-02-02 12:00:00
Catherine,Standish,1992-03-03,2025-03-03 12:00:00
Louisa,Guy,1993-04-04,2025-04-04 12:00:00
`

	// Create a new dataframe from the CSV data.
	iod := FromCsv(ctx).
		SetReader(strings.NewReader(data)).
		SetGuessDataTypeLen(3).
		Read()

	if iod.Error != nil {
		t.Error(iod.Error)
	}

	if iod.NCols() != 4 {
		t.Error("Expected 4 columns, got", iod.NCols())
	}

	if iod.NRows() != 4 {
		t.Error("Expected 4 rows, got", iod.NRows())
	}

	if iod.SeriesMetaAt(0).Name != "name" {
		t.Error("Expected 'name', got", iod.SeriesMetaAt(0).Name)
	}

	if iod.SeriesMetaAt(0).Type != meta.StringType {
		t.Error("Expected String, got", iod.SeriesMetaAt(0).Type.String())
	}

	if iod.SeriesMetaAt(1).Name != "last name" {
		t.Error("Expected 'last name', got", iod.SeriesMetaAt(1).Name)
	}

	if iod.SeriesMetaAt(1).Type != meta.StringType {
		t.Error("Expected String, got", iod.SeriesMetaAt(1).Type.String())
	}

	if iod.SeriesMetaAt(2).Name != "DOB" {
		t.Error("Expected 'DOB', got", iod.SeriesMetaAt(2).Name)
	}

	if iod.SeriesMetaAt(2).Type != meta.TimeType {
		t.Error("Expected Time, got", iod.SeriesMetaAt(2).Type.String())
	}

	if iod.SeriesMetaAt(3).Name != "last seen" {
		t.Error("Expected 'last seen', got", iod.SeriesMetaAt(3).Name)
	}

	if iod.SeriesMetaAt(3).Type != meta.TimeType {
		t.Error("Expected Time, got", iod.SeriesMetaAt(3).Type.String())
	}
}

func Benchmark_FromCsv_100000Rows(b *testing.B) {

	// Create a new dataframe from the CSV data.
	var iod *IoData

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, err := os.OpenFile(filepath.Join(testDataFolder, "organizations-100000.csv"), os.O_RDONLY, 0666)
		if err != nil {
			b.Skip("benchmark fixture not available:", err)
		}

		iod = FromCsv(ctx).
			SetReader(f).
			SetDelimiter(',').
			SetHeader(true).
			SetGuessDataTypeLen(100).
			Read()

		if iod.Error != nil {
			b.Error(iod.Error)
		}

		f.Close()
	}
	b.StopTimer()

	// Check the number of rows.
	if iod.NRows() != 100000 {
		b.Error("Expected 100000 rows, got", iod.NRows())
	}

	// Check the number of columns.
	if iod.NCols() != 9 {
		b.Error("Expected 9 columns, got", iod.NCols())
	}

	names := []string{"Index", "Organization Id", "Name", "Website", "Country", "Description", "Founded", "Industry", "Number of employees"}

	// Check the column names.
	for i := 0; i < len(names); i++ {
		if iod.SeriesMetaAt(i).Name != names[i] {
			b.Error("Expected ", names[i], ", got", iod.SeriesMetaAt(i).Name)
		}
	}

	// Check the column types.
	if iod.Types()[0] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[0].String())
	}

	if iod.Types()[1] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[1].String())
	}

	if iod.Types()[2] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[2].String())
	}

	if iod.Types()[3] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[3].String())
	}

	if iod.Types()[4] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[4].String())
	}

	if iod.Types()[5] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[5].String())
	}

	if iod.Types()[6] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[6].String())
	}

	if iod.Types()[7] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[7].String())
	}

	if iod.Types()[8] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[8].String())
	}
}

func Benchmark_FromCsv_500000Rows(b *testing.B) {
	// Create a new dataframe from the CSV data.
	var iod *IoData

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, err := os.OpenFile(filepath.Join(testDataFolder, "organizations-500000.csv"), os.O_RDONLY, 0666)
		if err != nil {
			b.Skip("benchmark fixture not available:", err)
		}

		iod = FromCsv(ctx).
			SetReader(f).
			SetDelimiter(',').
			SetHeader(true).
			SetGuessDataTypeLen(100).
			Read()

		if iod.Error != nil {
			b.Error(iod.Error)
		}

		f.Close()
	}
	b.StopTimer()

	// Check the number of rows.
	if iod.NRows() != 500000 {
		b.Error("Expected 100000 rows, got", iod.NRows())
	}

	// Check the number of columns.
	if iod.NCols() != 9 {
		b.Error("Expected 9 columns, got", iod.NCols())
	}

	names := []string{"Index", "Organization Id", "Name", "Website", "Country", "Description", "Founded", "Industry", "Number of employees"}

	// Check the column names.
	for i := 0; i < len(names); i++ {
		if iod.SeriesMetaAt(i).Name != names[i] {
			b.Error("Expected ", names[i], ", got", iod.SeriesMetaAt(i).Name)
		}
	}

	// Check the column types.
	if iod.Types()[0] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[0].String())
	}

	if iod.Types()[1] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[1].String())
	}

	if iod.Types()[2] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[2].String())
	}

	if iod.Types()[3] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[3].String())
	}

	if iod.Types()[4] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[4].String())
	}

	if iod.Types()[5] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[5].String())
	}

	if iod.Types()[6] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[6].String())
	}

	if iod.Types()[7] != meta.StringType {
		b.Error("Expected String, got", iod.Types()[7].String())
	}

	if iod.Types()[8] != meta.Int64Type {
		b.Error("Expected Int64, got", iod.Types()[8].String())
	}
}

func Test_IoCsv_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)

	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, []bool{true, false, true}, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, []bool{true, false, true}, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToCsv().
		SetPath("test.csv").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.csv")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.csv")
	if err != nil {
		t.Error(err.Error())
	}
}

func Test_IoCsv_OverwriteTruncatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.csv")
	if err := os.WriteFile(path, []byte("stale data that must be removed\n"), 0600); err != nil {
		t.Fatal(err)
	}

	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString([]string{"fresh"}, nil, false, ctx), SeriesMeta{Name: "value"})
	if err := iod.ToCsv().SetPath(path).SetEol("\n").Write(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "value\nfresh\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// What the CSV writer writes comes back the same from encoding/csv: names and
// cells, for every delimiter, line ending and quoting mode. CsvQuotingNone is
// left out, because it cannot write text with a delimiter in it.
func Test_IoCsv_WriteQuotesWhatNeedsIt(t *testing.T) {
	// encoding/csv reads a \r\n inside quotes as \n, so it is not in the list.
	texts := []string{"plain", "a,b", "a;b", "a\tb", "a|b", `say "hi"`, `"`, `""`, "two\nlines", "\n", "cr\rhere", " lead", "trail ", "", `C:\x`}

	for _, quoting := range []CsvQuotingType{CsvQuotingNeeded, CsvQuotingAll, CsvQuotingNonNumeric} {
		for _, eol := range []string{"\n", "\r\n"} {
			for _, delimiter := range []rune{',', ';', '\t', '|'} {
				iod := NewIoData(ctx)
				want := [][]string{{}}
				for range texts {
					want = append(want, []string{})
				}
				for _, name := range texts {
					iod.AddSeries(series.NewSeriesString(texts, nil, true, ctx), SeriesMeta{Name: name})
					want[0] = append(want[0], name)
					for i, text := range texts {
						want[i+1] = append(want[i+1], text)
					}
				}

				var b bytes.Buffer
				if err := iod.ToCsv().SetQuoting(quoting).SetEol(eol).SetDelimiter(delimiter).SetWriter(&b).Write(); err != nil {
					t.Fatal(err)
				}
				reader := csv.NewReader(&b)
				reader.Comma = delimiter
				if got, err := reader.ReadAll(); err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("quoting %d, line ending %q, delimiter %q: error %v\nexpected %q\ngot      %q", quoting, eol, delimiter, err, want, got)
				}
			}
		}
	}
}

// A row with a single empty cell is not an empty line, which readers skip.
func Test_IoCsv_WriteSingleColumnWithEmptyCells(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString([]string{"a", "", "x", "b"}, []bool{false, false, true, false}, false, ctx), SeriesMeta{Name: "s"})

	var b bytes.Buffer
	if err := iod.ToCsv().SetNaText("").SetEol("\n").SetWriter(&b).Write(); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"s"}, {"a"}, {""}, {""}, {"b"}}
	if got, err := csv.NewReader(&b).ReadAll(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q, got %q, error %v", want, got, err)
	}
}

// Quotes are added only where they are needed or asked for.
func Test_IoCsv_WriteQuotingModes(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString([]string{"x", "a,b", "y"}, []bool{false, false, true}, false, ctx), SeriesMeta{Name: "text"})
	iod.AddSeries(series.NewSeriesFloat64([]float64{1.5, -2, 3}, nil, false, ctx), SeriesMeta{Name: "number"})
	iod.AddSeries(series.NewSeriesBool([]bool{true, false, true}, nil, false, ctx), SeriesMeta{Name: "flag"})

	for quoting, want := range map[CsvQuotingType]string{
		CsvQuotingNone:       "text,number,flag\nx,1.5,true\na,b,-2,false\nNa,3,true\n",
		CsvQuotingNeeded:     "text,number,flag\nx,1.5,true\n\"a,b\",-2,false\nNa,3,true\n",
		CsvQuotingAll:        "text,number,flag\n\"x\",\"1.5\",\"true\"\n\"a,b\",\"-2\",\"false\"\nNa,\"3\",\"true\"\n",
		CsvQuotingNonNumeric: "text,number,flag\n\"x\",1.5,\"true\"\n\"a,b\",-2,\"false\"\nNa,3,\"true\"\n",
	} {
		var b bytes.Buffer
		if err := iod.ToCsv().SetQuoting(quoting).SetEol("\n").SetWriter(&b).Write(); err != nil {
			t.Fatal(err)
		}
		if got := b.String(); got != want {
			t.Errorf("quoting %d:\nexpected %q\ngot      %q", quoting, want, got)
		}
	}
}

// int64Schema returns a schema of n Int64 columns.
func int64Schema(n int) *meta.Schema {
	types := make([]meta.BaseType, n)
	for i := range types {
		types[i] = meta.Int64Type
	}
	return schemaOf(types...)
}

func schemaOf(types ...meta.BaseType) *meta.Schema {
	schema := meta.InitSchema()
	for _, t := range types {
		schema.AddPrimitive(meta.Primitive{Base: t})
	}
	return &schema
}

// A row with more or fewer fields than the first one is an error that names
// the line. It used to crash, or to shift the values of the columns after it.
func Test_IoCsv_ReadRowsOfAnotherLength(t *testing.T) {
	schema := schemaOf(meta.StringType, meta.StringType)

	for _, c := range []struct {
		name, text string
		line       string
	}{
		{"one field too many", "a,b\n1,2\n3,4,5\n", "line 3"},
		{"one field too few", "a,b\n1,2\n3\n5,6\n", "line 3"},
		{"more fields than names", "a,b\n1,2,3\n4,5,6\n", "line 2"},
		{"fewer fields than names", "a,b\n1\n2\n", "line 2"},
		{"a delimiter at the end of the rows", "a,b\n1,2,\n3,4,\n", "line 2"},
		{"after a line break in a cell", "a,b\n\"x\ny\",2\n3\n", "line 4"},
	} {
		for _, guessLen := range []int{1, 100} {
			for _, nullValues := range []bool{false, true} {
				for _, header := range []bool{true, false} {
					if !header && strings.HasSuffix(c.name, "names") {
						continue
					}
					for _, withSchema := range []bool{false, true} {
						reader := FromCsv(ctx).SetReader(strings.NewReader(c.text)).SetHeader(header).SetGuessDataTypeLen(guessLen).SetNullValues(nullValues)
						if withSchema {
							reader = reader.SetSchema(schema)
						}
						iod := reader.Read()
						if iod.Error == nil || !strings.Contains(iod.Error.Error(), c.line+":") {
							t.Errorf("%s (guess length %d, nulls %v, header %v, schema %v): expected an error for %s, got %v",
								c.name, guessLen, nullValues, header, withSchema, c.line, iod.Error)
						}
					}
				}
			}
		}
	}
}

// A schema has a type for every column of the file.
func Test_IoCsv_ReadSchemaOfAnotherLength(t *testing.T) {
	for _, n := range []int{1, 3} {
		for _, nullValues := range []bool{false, true} {
			for _, header := range []bool{true, false} {
				text := "1,2\n3,4\n"
				if header {
					text = "a,b\n" + text
				}
				iod := FromCsv(ctx).SetReader(strings.NewReader(text)).SetHeader(header).SetNullValues(nullValues).
					SetSchema(int64Schema(n)).Read()
				if iod.Error == nil || !strings.Contains(iod.Error.Error(), "schema") {
					t.Errorf("%d types for 2 columns, header %v: expected an error about the schema, got %v", n, header, iod.Error)
				}
			}
		}
	}
}

// Whatever the lengths of the rows are, the reader returns an error or columns
// of the same length. There is also an error for a cell that does not have the type
// of the first rows.
func Test_IoCsv_ReadRandomRows(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for round := 0; round < 3000; round++ {
		rows := make([]string, 1+rng.Intn(5))
		lengths := map[int]bool{}
		for i := range rows {
			n := 2
			if rng.Intn(4) == 0 {
				n = 1 + rng.Intn(4)
			}
			lengths[n] = true
			fields := make([]string, n)
			for j := range fields {
				fields[j] = []string{"1", "2.5", "x", "true", "2020-01-01", "7"}[rng.Intn(6)]
			}
			rows[i] = strings.Join(fields, ",")
		}
		text := strings.Join(rows, "\n") + "\n"
		header := rng.Intn(2) == 0
		guessLen := 1 + rng.Intn(5)

		iod := FromCsv(ctx).SetReader(strings.NewReader(text)).SetHeader(header).SetGuessDataTypeLen(guessLen).SetNullValues(true).Read()
		if len(lengths) > 1 {
			if iod.Error == nil {
				t.Fatalf("expected an error for\n%s", text)
			}
			continue
		}
		if iod.Error != nil {
			if guessLen < len(rows) && strings.Contains(iod.Error.Error(), "is not of type") {
				continue
			}
			t.Fatalf("%v for\n%s", iod.Error, text)
		}
		want := len(rows)
		if header {
			want--
		}
		for _, s := range iod.Series {
			if s.Len() != want {
				t.Fatalf("expected %d rows, got %d for\n%s", want, s.Len(), text)
			}
		}
	}
}

// A file with only a header has columns without rows, and so does the result
// of SetRows(0).
func Test_IoCsv_ReadNoRows(t *testing.T) {
	for name, reader := range map[string]*CsvReader{
		"only a header":       FromCsv(ctx).SetReader(strings.NewReader("a,b\n")),
		"SetRows(0)":          FromCsv(ctx).SetReader(strings.NewReader("a,b\n1,2\n")).SetRows(0),
		"SetRows(0), schema":  FromCsv(ctx).SetReader(strings.NewReader("a,b\n1,2\n")).SetRows(0).SetSchema(int64Schema(2)),
		"only a header, null": FromCsv(ctx).SetReader(strings.NewReader("a,b\n")).SetNullValues(true),
	} {
		iod := reader.SetHeader(true).Read()
		if iod.Error != nil {
			t.Errorf("%s: %v", name, iod.Error)
			continue
		}
		if len(iod.Series) != 2 || iod.SeriesMeta[0].Name != "a" || iod.SeriesMeta[1].Name != "b" || iod.Series[0].Len() != 0 || iod.Series[1].Len() != 0 {
			t.Errorf("%s: expected the columns a and b without rows, got %v", name, iod.SeriesMeta)
		}
	}

	// A guess length that is not positive means one row.
	iod := FromCsv(ctx).SetReader(strings.NewReader("a,b\n1,2\n3,4\n")).SetHeader(true).SetGuessDataTypeLen(0).Read()
	if iod.Error != nil || len(iod.Series) != 2 || iod.Series[1].Len() != 2 || iod.Series[1].Type() != meta.Int64Type {
		t.Errorf("SetGuessDataTypeLen(0): expected two Int64 columns of two rows, got %v, error %v", iod.SeriesMeta, iod.Error)
	}
}

// A time is the same after it is written and read. Its fraction of a second was lost, and
// a time in another zone than UTC came back as another time.
func Test_IoCsv_TimesKeepTheirValue(t *testing.T) {
	zone := time.FixedZone("two hours east", 2*60*60)
	times := []time.Time{
		time.Date(2020, 1, 31, 10, 20, 30, 0, time.UTC),
		time.Date(2020, 1, 31, 10, 20, 30, 123456789, time.UTC),
		time.Date(2020, 1, 31, 10, 20, 30, 500000000, time.UTC),
		time.Date(2020, 1, 1, 0, 30, 0, 0, zone),
		time.Date(2020, 7, 1, 12, 0, 0, 1000, zone),
		{},
	}
	nulls := []bool{false, false, false, false, false, true}
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesTime(times, nulls, true, ctx), SeriesMeta{Name: "at"})

	var b bytes.Buffer
	if err := iod.ToCsv().SetEol("\n").SetNaText("").SetWriter(&b).Write(); err != nil {
		t.Fatal(err)
	}
	want := "at\n2020-01-31 10:20:30\n2020-01-31 10:20:30.123456789\n2020-01-31 10:20:30.5\n" +
		"2019-12-31 22:30:00\n2020-07-01 10:00:00.000001\n\"\"\n"
	if b.String() != want {
		t.Errorf("expected\n%s\ngot\n%s", want, b.String())
	}

	back := FromCsv(ctx).SetReader(&b).SetNullValues(true).Read()
	if back.Error != nil {
		t.Fatal(back.Error)
	}
	for i, got := range elements(back.Series[0]) {
		if at, ok := got.(time.Time); ok == nulls[i] || ok && !at.Equal(times[i]) {
			t.Errorf("row %d: expected %v (null %v), got %v", i, times[i], nulls[i], got)
		}
	}
}

// The format of the writer is used before the one of the column, and the one of the column
// before the one of the context. SetDateTimeFormat of the writer had no effect.
func Test_IoCsv_WriteTimeFormats(t *testing.T) {
	at := time.Date(2020, 1, 31, 10, 20, 30, 500000000, time.FixedZone("two hours east", 2*60*60))
	for _, c := range []struct{ before, after, column, writer, want string }{
		{want: "2020-01-31 08:20:30.5"},
		{before: "2006", want: "2020"},
		{after: "2006", want: "2020"},
		{column: "02/01/2006", want: "31/01/2020"},
		{before: "2006", column: "02/01/2006", want: "31/01/2020"},
		{after: "2006", column: "02/01/2006", want: "31/01/2020"},
		{writer: time.RFC3339Nano, want: "2020-01-31T10:20:30.5+02:00"},
		{after: "2006", column: "02/01/2006", writer: "15:04", want: "10:20"},
		{writer: enchanter.DATE_TIME_FORMAT, want: "2020-01-31 10:20:30"},
		{column: "02/01/2006", writer: enchanter.DATE_TIME_FORMAT, want: "2020-01-31 10:20:30"},
	} {
		ctx := enchanter.NewContext()
		if c.before != "" {
			ctx.SetDateTimeFormat(c.before)
		}
		var s series.Series = series.NewSeriesTime([]time.Time{at}, nil, true, ctx)
		if c.after != "" {
			ctx.SetDateTimeFormat(c.after)
		}
		if c.column != "" {
			s = s.(series.Times).SetTimeFormat(c.column)
		}
		iod := NewIoData(ctx)
		iod.AddSeries(s, SeriesMeta{Name: "at"})

		var b bytes.Buffer
		w := iod.ToCsv().SetEol("\n").SetWriter(&b)
		if c.writer != "" {
			w.SetDateTimeFormat(c.writer)
		}
		if err := w.Write(); err != nil {
			t.Fatal(err)
		}
		if want := "at\n" + c.want + "\n"; b.String() != want {
			t.Errorf("%+v: got %q", c, b.String())
		}
	}
}

// failsOnce is a reader that returns an error, and then the end of the file.
type failsOnce struct{ err error }

func (r *failsOnce) Read([]byte) (int, error) {
	err := r.err
	r.err = io.EOF
	return 0, err
}

// Excel and other programs start a UTF-8 file with a byte order mark. It was a part of the
// first name, so that Select("id") did not find the column, and a quoted first name was an
// error.
func Test_IoCsv_ReadByteOrderMark(t *testing.T) {
	for text, want := range map[string]string{
		"\ufeffid,name\n1,x\n2,y\n":             "id Int64 [1 2], name String [x y]",
		"\ufeff\"id\",name\n1,x\n2,y\n":         "id Int64 [1 2], name String [x y]",
		"id,name\n1,x\n2,y\n":                   "id Int64 [1 2], name String [x y]",
		"id,\ufeffname\n1,\ufeffx\n2,y\n":       "id Int64 [1 2], \ufeffname String [\ufeffx y]",
		"\ufeff\ufeffid,name\n1,x\n2,y\n":       "\ufeffid Int64 [1 2], name String [x y]",
		"\xef\xbb,name\n1,x\n2,y\n":             "\xef\xbb Int64 [1 2], name String [x y]",
		"\ufeff1,x\n2,y\n" + "no header":        "Column 1 Int64 [1 2], Column 2 String [x y]",
		"\ufeffid\n" + strings.Repeat("7\n", 3): "id Int64 [7 7 7]",
	} {
		text, noHeader := strings.CutSuffix(text, "no header")
		iod := FromCsv(ctx).SetReader(strings.NewReader(text)).SetHeader(!noHeader).Read()
		if iod.Error != nil {
			t.Errorf("%q: %v", text, iod.Error)
			continue
		}
		columns := []string{}
		for i, s := range iod.Series {
			columns = append(columns, fmt.Sprintf("%s %v %v", iod.SeriesMeta[i].Name, s.Type(), s.DataAsString()))
		}
		if got := strings.Join(columns, ", "); got != want {
			t.Errorf("%q:\nexpected %q\ngot      %q", text, want, got)
		}
	}

	// An error in the first bytes is not lost.
	want := errors.New("connection reset")
	for _, start := range []string{"", "a"} {
		if iod := FromCsv(ctx).SetReader(io.MultiReader(strings.NewReader(start), &failsOnce{err: want})).Read(); !errors.Is(iod.Error, want) {
			t.Errorf("after %q: expected the error %q, got %v", start, want, iod.Error)
		}
	}

	// A file with only the mark is an empty file.
	empty, mark := FromCsv(ctx).SetReader(strings.NewReader("")).Read(), FromCsv(ctx).SetReader(strings.NewReader("\ufeff")).Read()
	if fmt.Sprint(empty.Error) != fmt.Sprint(mark.Error) || len(empty.Series) != len(mark.Series) {
		t.Errorf("expected %v and %d columns, got %v and %d", empty.Error, len(empty.Series), mark.Error, len(mark.Series))
	}
}

// These rules are described at CsvReader.
func Test_IoCsv_ReadLineBreaks(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		text := strings.ReplaceAll("a\n\"two\nlines\"\n\n\"\"\nlast\n", "\n", eol)
		iod := FromCsv(ctx).SetReader(strings.NewReader(text)).Read()
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		if want, got := []any{"two\nlines", "", "last"}, elements(iod.At(0)); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: expected %q, got %q", text, want, got)
		}
	}
}
