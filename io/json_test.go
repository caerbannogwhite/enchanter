package io

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

func Test_IoJson_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)

	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, nil, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToJson().
		SetPath("test.json").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.json")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.json")
	if err != nil {
		t.Error(err.Error())
	}
}

// jsonColumns builds data with the given columns, named c0, c1 and so on.
func jsonColumns(columns ...series.Series) *IoData {
	iod := NewIoData(ctx)
	for i, s := range columns {
		iod.AddSeries(s, SeriesMeta{Name: "c" + string(rune('0'+i))})
	}
	return iod
}

func writeJsonText(t *testing.T, iod *IoData) string {
	t.Helper()
	var b bytes.Buffer
	if err := iod.ToJson().SetWriter(&b).Write(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func readJsonText(t *testing.T, text string) *IoData {
	t.Helper()
	iod := NewJsonReader(ctx).SetReader(strings.NewReader(text)).Read()
	if iod.Error != nil {
		t.Fatalf("%v, reading\n%s", iod.Error, text)
	}
	return iod
}

// Every type of column ends up in the file with its values. The result is
// checked with encoding/json, which reads the numbers without rounding.
func Test_IoJson_WritesEveryType(t *testing.T) {
	nulls := []bool{false, false, true}
	day := time.Date(2020, 1, 30, 10, 20, 30, 5, time.FixedZone("", 2*60*60))

	iod := jsonColumns(
		series.NewSeriesBool([]bool{true, false, true}, nulls, false, ctx),
		series.NewSeriesInt([]int{1, -2, 3}, nulls, false, ctx),
		series.NewSeriesInt64([]int64{math.MaxInt64, math.MinInt64, 3}, nulls, false, ctx),
		series.NewSeriesFloat64([]float64{0.1234567891, 1e-9, 3}, nulls, false, ctx),
		series.NewSeriesString([]string{"x", "", "y"}, nulls, false, ctx),
		series.NewSeriesTime([]time.Time{day, day.UTC(), day}, nulls, false, ctx),
		series.NewSeriesDuration([]time.Duration{90 * time.Minute, 1, 2}, nulls, false, ctx),
		series.NewSeriesNA(3, ctx),
	)
	num := func(s string) any { return json.Number(s) }
	want := map[string]map[string]any{
		"c0": {"0": true, "1": false, "2": nil},
		"c1": {"0": num("1"), "1": num("-2"), "2": nil},
		"c2": {"0": num("9223372036854775807"), "1": num("-9223372036854775808"), "2": nil},
		"c3": {"0": num("0.1234567891"), "1": num("1e-09"), "2": nil},
		"c4": {"0": "x", "1": "", "2": nil},
		"c5": {"0": "2020-01-30T10:20:30.000000005+02:00", "1": "2020-01-30T08:20:30.000000005Z", "2": nil},
		"c6": {"0": "1h30m0s", "1": "1ns", "2": nil},
		"c7": {"0": nil, "1": nil, "2": nil},
	}

	for _, layout := range []struct{ newLine, indent string }{{"\n", "\t"}, {"\r\n", "  "}, {"", ""}} {
		var b bytes.Buffer
		if err := iod.ToJson().SetNewLine(layout.newLine).SetIndent(layout.indent).SetWriter(&b).Write(); err != nil {
			t.Fatal(err)
		}
		got := map[string]map[string]any{}
		decoder := json.NewDecoder(&b)
		decoder.UseNumber()
		text := b.String()
		if err := decoder.Decode(&got); err != nil {
			t.Fatalf("new line %q, indent %q: %v in\n%s", layout.newLine, layout.indent, err, text)
		}
		for name, column := range want {
			for row, v := range column {
				g := got[name][row]
				if w, isNumber := v.(json.Number); isNumber && name == "c3" {
					// The same float can be written in several ways.
					gNumber, _ := g.(json.Number)
					gf, _ := gNumber.Float64()
					wf, _ := w.Float64()
					if gf == wf {
						continue
					}
				}
				if !reflect.DeepEqual(g, v) {
					t.Errorf("new line %q, indent %q: column %s, row %s: expected %v, got %v", layout.newLine, layout.indent, name, row, v, g)
				}
			}
			if len(got[name]) != len(column) {
				t.Errorf("column %s: expected %d rows, got %d", name, len(column), len(got[name]))
			}
		}
		if len(got) != len(want) {
			t.Errorf("expected %d columns, got %d", len(want), len(got))
		}
	}
}

// Text comes back as it was, in the cells and in the column names.
func Test_IoJson_TextRoundTrip(t *testing.T) {
	texts := []string{
		`say "hi"`, `C:\temp\new`, "two\nlines", "tab\tand\rreturn", "\x00\x01\x1f\x7f", `\`, `"`, `\"`, `\u0041`,
		"<b>&amp;</b>", "è, 日本語, 🐇", "\u2028\u2029", "", " ", "null", "%d %s",
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 500; i++ {
		runes := make([]rune, rng.Intn(8))
		for j := range runes {
			runes[j] = []rune{rune(rng.Intn(0x80)), rune(rng.Intn(0x800)), rune(0xE000 + rng.Intn(0x2000)), '"', '\\'}[rng.Intn(5)]
		}
		texts = append(texts, string(runes))
	}

	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString(texts, nil, true, ctx), SeriesMeta{Name: "plain"})
	for _, text := range texts[:15] {
		iod.AddSeries(series.NewSeriesString(texts, nil, true, ctx), SeriesMeta{Name: text})
	}

	back := readJsonText(t, writeJsonText(t, iod))
	if len(back.Series) != len(iod.Series) {
		t.Fatalf("expected %d columns, got %d", len(iod.Series), len(back.Series))
	}
	for i, s := range back.Series {
		if want, got := iod.SeriesMeta[i].Name, back.SeriesMeta[i].Name; got != want {
			t.Errorf("column %d: expected the name %q, got %q", i, want, got)
		}
		for row, want := range texts {
			if got := s.Get(row); got != want {
				t.Fatalf("column %d, row %d: expected %q, got %q", i, row, want, got)
			}
		}
	}
}

// Floats come back with every bit, and NaN comes back as a null.
func Test_IoJson_FloatRoundTrip(t *testing.T) {
	floats := []float64{0, math.Copysign(0, -1), 1, -1, 0.1, 1.0 / 3, 1e-9, 1e-6, 1e20, 1e21, 1e22, 1234567, 123456789.123,
		math.Pi, math.MaxFloat64, math.SmallestNonzeroFloat64, -math.MaxFloat64, 1 << 53, 1<<53 + 2}
	rng := rand.New(rand.NewSource(1))
	for len(floats) < 1000 {
		if f := math.Float64frombits(rng.Uint64()); !math.IsNaN(f) && !math.IsInf(f, 0) {
			floats = append(floats, f)
		}
	}

	back := readJsonText(t, writeJsonText(t, jsonColumns(series.NewSeriesFloat64(append(floats, math.NaN()), nil, true, ctx)))).Series[0]
	for i, want := range floats {
		if got := back.Get(i).(float64); math.Float64bits(got) != math.Float64bits(want) || back.IsNull(i) {
			t.Errorf("row %d: expected %v, got %v, null %v", i, want, got, back.IsNull(i))
		}
	}
	if !back.IsNull(len(floats)) || back.NullCount() != 1 {
		t.Errorf("expected NaN to come back as the only null, got %d nulls", back.NullCount())
	}
}

// What is stored under a null is not part of the data. It is no problem when JSON
// has no way to write it.
func Test_IoJson_NullsHideTheirValue(t *testing.T) {
	nulls := []bool{false, true}
	back := readJsonText(t, writeJsonText(t, jsonColumns(
		series.NewSeriesFloat64([]float64{1, math.Inf(1)}, nulls, false, ctx),
		series.NewSeriesTime([]time.Time{time.Unix(0, 0).UTC(), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}, nulls, false, ctx),
	)))
	for i, want := range []any{1.0, "1970-01-01T00:00:00Z"} {
		if s := back.Series[i]; !s.IsNull(1) || s.Get(0) != want {
			t.Errorf("column %d: expected %v and a null, got %v", i, want, s.DataAsString())
		}
	}
}

// RFC 3339 writes the offset from UTC in hours and minutes. A time with another
// offset, such as the local time of Rome before 1866, is written in UTC.
func Test_IoJson_TimesKeepTheInstant(t *testing.T) {
	times := []time.Time{}
	for _, offset := range []int{0, 3600, -5 * 3600, 49*60 + 56, -(49*60 + 56), 1, 23*3600 + 59*60, 24 * 3600, -100 * 3600} {
		times = append(times, time.Date(1850, 1, 1, 12, 0, 0, 1, time.FixedZone("", offset)))
	}
	back := readJsonText(t, writeJsonText(t, jsonColumns(series.NewSeriesTime(times, nil, false, ctx)))).Series[0]
	for i, want := range times {
		got, err := time.Parse(time.RFC3339, back.Get(i).(string))
		if err != nil || !got.Equal(want) {
			t.Errorf("expected the instant of %v, got %q, error %v", want, back.Get(i), err)
		}
	}
}

// Nulls come back as nulls, wherever they are in the column.
func Test_IoJson_NullRoundTrip(t *testing.T) {
	for _, nulls := range [][]bool{{true, false, false}, {false, true, false}, {false, false, true}, {true, true, false}, {true, true, true}} {
		back := readJsonText(t, writeJsonText(t, jsonColumns(
			series.NewSeriesBool([]bool{true, true, true}, nulls, true, ctx),
			series.NewSeriesFloat64([]float64{1, 2, 3}, nulls, true, ctx),
			series.NewSeriesString([]string{"a", "b", "c"}, nulls, true, ctx),
		)))
		for i, data := range [][]any{{true, true, true}, {1.0, 2.0, 3.0}, {"a", "b", "c"}} {
			s := back.Series[i]
			if s.Len() != 3 || !reflect.DeepEqual(s.NullMask(), nulls) {
				t.Errorf("column %d: expected the nulls %v, got %v", i, nulls, s.NullMask())
				continue
			}
			for row, want := range data {
				if !nulls[row] && s.Get(row) != want {
					t.Errorf("column %d, nulls %v, row %d: expected %v, got %v", i, nulls, row, want, s.Get(row))
				}
			}
		}
	}

	// Without nulls the column is not nullable.
	if s := readJsonText(t, `{"a": {"0": 1, "1": 2}}`).Series[0]; s.IsNullable() || s.Type() != meta.Int64Type {
		t.Errorf("expected an Int64 column that is not nullable, got %v, nullable %v", s.Type(), s.IsNullable())
	}
}

// Whole numbers keep all their digits. The reader used to make floats of them, and
// 1234567890123456789 became 1234567890123456768.
func Test_IoJson_ReadNumbers(t *testing.T) {
	const big = "18446744073709551615" // the largest uint64
	for _, c := range []struct {
		numbers string
		want    []any
	}{
		{"1, -2, 0", []any{int64(1), int64(-2), int64(0)}},
		{"1234567890123456789, null", []any{int64(1234567890123456789), nil}},
		{"null, 9223372036854775807, -9223372036854775808", []any{nil, int64(math.MaxInt64), int64(math.MinInt64)}},

		// A decimal point or an exponent makes it a column of floats.
		{"1, 2.5, null", []any{1.0, 2.5, nil}},
		{"2.5, 1", []any{2.5, 1.0}},
		{"1, 2.0", []any{1.0, 2.0}},
		{"1, 2e0", []any{1.0, 2.0}},
		{"1E2, 1", []any{100.0, 1.0}},
		{"0.5, " + big, []any{0.5, 18446744073709551615.0}},

		// Only floats have a negative zero.
		{"1, -0", []any{1.0, math.Copysign(0, -1)}},
		{"-0.0, 0", []any{math.Copysign(0, -1), 0.0}},

		// Whole numbers that do not fit in an int64 are text, as in CSV files.
		{"1, " + big + ", null, -2", []any{"1", big, nil, "-2"}},
		{"-9223372036854775809", []any{"-9223372036854775809"}},
	} {
		rows := []string{}
		for i, number := range strings.Split(c.numbers, ", ") {
			rows = append(rows, fmt.Sprintf(`"%d": %s`, i, number))
		}
		s := readJsonText(t, `{"a": {`+strings.Join(rows, ", ")+`}}`).Series[0]
		for i, want := range c.want {
			got := s.Get(i)
			if s.IsNull(i) {
				got = nil
			}
			f, isFloat := got.(float64)
			w, _ := want.(float64)
			if got != want || isFloat && math.Signbit(f) != math.Signbit(w) {
				t.Errorf("%s, row %d: expected %T %v, got %T %v", c.numbers, i, want, want, got, got)
			}
		}
	}
}

// A column of whole numbers and a column of floats come back with their types. So
// the float 1 is written as 1.0.
func Test_IoJson_NumbersKeepTheirType(t *testing.T) {
	nulls := []bool{false, false, true}
	for _, s := range []series.Series{
		series.NewSeriesInt64([]int64{math.MaxInt64, math.MinInt64, 0}, nil, false, ctx),
		series.NewSeriesInt64([]int64{1<<53 + 1, -7, 0}, nulls, false, ctx),
		series.NewSeriesFloat64([]float64{1, -2, 0}, nil, false, ctx),
		series.NewSeriesFloat64([]float64{1e20, -1e6, 0}, nulls, false, ctx),
		series.NewSeriesFloat64([]float64{1e21, 1e300, 1e22}, nil, false, ctx),
	} {
		text := writeJsonText(t, jsonColumns(s))
		back := readJsonText(t, text).Series[0]
		if back.Type() != s.Type() || !reflect.DeepEqual(back.Data(), s.Data()) && !s.IsNullable() || !reflect.DeepEqual(back.DataAsString(), s.DataAsString()) {
			t.Errorf("expected %v %v, got %v %v from\n%s", s.Type(), s.DataAsString(), back.Type(), back.DataAsString(), text)
		}
	}

	text := writeJsonText(t, jsonColumns(
		series.NewSeriesFloat64([]float64{1, math.Copysign(0, -1), 2.5, 1e21}, nil, false, ctx), series.NewSeriesInt([]int{1, 2, 3, 4}, nil, false, ctx)))
	for _, want := range []string{`"0": 1.0,`, `"1": -0.0,`, `"2": 2.5,`, `"3": 1e+21` + "\n", `"0": 1,`, `"3": 4` + "\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in\n%s", want, text)
		}
	}
}

// Columns without rows are kept.
func Test_IoJson_NoRows(t *testing.T) {
	back := readJsonText(t, writeJsonText(t, jsonColumns(
		series.NewSeriesInt64([]int64{}, nil, false, ctx), series.NewSeriesString([]string{}, nil, false, ctx))))
	if len(back.Series) != 2 || back.SeriesMeta[0].Name != "c0" || back.SeriesMeta[1].Name != "c1" {
		t.Fatalf("expected the columns c0 and c1, got %v", back.SeriesMeta)
	}
	if back.Series[0].Len() != 0 || back.Series[1].Len() != 0 {
		t.Errorf("expected no rows, got %d and %d", back.Series[0].Len(), back.Series[1].Len())
	}
	readJsonText(t, writeJsonText(t, NewIoData(ctx)))
}

// A column holds values of one type. The reader used to keep the values of the
// last type only, so the column came out shorter.
func Test_IoJson_ReadErrors(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"mixed types":   {`{"a": {"0": 1, "1": 2, "2": 3, "3": 4}, "b": {"0": null, "1": 1, "2": "x", "3": 3}}`, []string{"'b'", "row 2", "number", "x"}},
		"text, number":  {`{"a": {"0": "x", "1": 12.5}}`, []string{"'a'", "row 1", "text", "12.5"}},
		"bool, number":  {`{"a": {"0": true, "1": 1}}`, []string{"'a'", "row 1", "bool", "1"}},
		"big, text":     {`{"a": {"0": 18446744073709551615, "1": "1"}}`, []string{"'a'", "row 1", "number"}},
		"not a float64": {`{"a": {"0": 1, "1": 1e999}}`, []string{"'a'", "row 1", "1e999"}},
		"too long":      {`{"a": {"0": 0.5, "1": null, "2": 1` + strings.Repeat("0", 400) + `}}`, []string{"'a'", "row 2"}},
		"list":          {`{"a": {"0": 1, "1": [1, 2]}}`, []string{"'a'", "row 1"}},
		"object":        {`{"a": {"0": {"x": 1}}}`, []string{"'a'", "row 0"}},
		"cut off":       {`{"a": {"0": 1`, []string{"'a'"}},
		"cut off later": {`{"a": {"0": 1}`, nil},
		"records":       {`[{"a": 1}]`, nil},
		"empty":         {``, nil},

		"rows in another order": {`{"a": {"0": 1, "1": 2}, "b": {"1": "x", "0": "y"}}`, []string{"'b'", "row 0", `"1"`, `"0"`}},
		"other rows":            {`{"a": {"0": 1, "2": 3}, "b": {"0": "x", "1": "y"}}`, []string{"'b'", "row 1", `"1"`, `"2"`}},
		"fewer rows":            {`{"a": {"0": 1, "1": 2}, "b": {"0": "x"}}`, []string{"'b'", "1", "2"}},
		"more rows":             {`{"a": {"0": 1}, "b": {"0": "x", "1": "y"}}`, []string{"'b'", "row 1"}},
		"a second object":       {`{"a": {"0": 1}} {"a": {"0": 2}}`, nil},
		"text behind the end":   {`{"a": {"0": 1}} x`, nil},
	} {
		iod := NewJsonReader(ctx).SetReader(strings.NewReader(c.text)).Read()
		if iod.Error == nil {
			t.Errorf("%s: expected an error for %s", name, c.text)
			continue
		}
		for _, part := range c.want {
			if !strings.Contains(iod.Error.Error(), part) {
				t.Errorf("%s: expected %q in the error, got %v", name, part, iod.Error)
			}
		}
	}
}

// The row keys can be any text. pandas writes the index of the frame there, which
// has gaps after a filter.
func Test_IoJson_ReadRowKeys(t *testing.T) {
	iod := readJsonText(t, `{"a": {"3": 1, "x y": 2, "0": 3}, "b": {"3": "p", "x y": "q", "0": "r"}}`+"\n\n ")
	if want, got := []string{"1", "2", "3"}, iod.Series[0].DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
	if want, got := []string{"p", "q", "r"}, iod.Series[1].DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// The JSON writer used to discard the error from every write.
func Test_IoJson_WriteReportsWriteErrors(t *testing.T) {
	want := errors.New("no space left on device")
	if err := oneCellIoData().ToJson().SetWriter(&failingWriter{err: want}).Write(); !errors.Is(err, want) {
		t.Errorf("expected the underlying write error, got %v", err)
	}
}
