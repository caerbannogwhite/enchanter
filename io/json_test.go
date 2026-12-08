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

// The schema decides the types. The reader used to ignore it.
func Test_IoJson_ReadWithSchema(t *testing.T) {
	const big = "18446744073709551616" // 2^64
	day := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	at := day.Add(10*time.Hour + 30*time.Minute)
	for _, c := range []struct {
		type_  meta.BaseType
		values string
		want   []any
	}{
		{meta.Float64Type, `1, null, 2.5, -3e2`, []any{1.0, nil, 2.5, -300.0}},
		{meta.Float64Type, `10, 20`, []any{10.0, 20.0}},
		{meta.Float64Type, `"1.5", "2"`, []any{1.5, 2.0}},
		{meta.Int64Type, `null, 9223372036854775807`, []any{nil, int64(math.MaxInt64)}},
		{meta.Int64Type, `"-9223372036854775808"`, []any{int64(math.MinInt64)}},
		{meta.Int64Type, `1.0, null, -20.0`, []any{int64(1), nil, int64(-20)}}, // pandas writes 1.0 when a number is missing
		{meta.IntType, `1, 2.0, "3"`, []any{1, 2, 3}},
		{meta.BoolType, `true, null, false`, []any{true, nil, false}},
		{meta.BoolType, `"true", "F"`, []any{true, false}},
		{meta.StringType, `1.50, ` + big + `, 1.0, null, "x", true, "", "NA"`, []any{"1.50", big, "1.0", nil, "x", "true", "", "NA"}},
		{meta.TimeType, `"2020-01-31T10:30:00Z", null, "2020-01-31T12:30:00+02:00"`, []any{at, nil, at}},
		{meta.TimeType, `"2020-01-31T10:30:00.000", "2020-01-31 10:30", "2020-01-31"`, []any{at, at, day}},
		{meta.TimeType, `"31/01/2020", "01/02/2020"`, []any{day, day.AddDate(0, 0, 1)}},
		{meta.DurationType, `"1h30m0s", null, "-2ms"`, []any{90 * time.Minute, nil, -2 * time.Millisecond}},
		{meta.Float64Type, `null, null`, []any{nil, nil}},
		{meta.DurationType, ``, nil},
	} {
		// The column is between two others, so each one must get its own type.
		column := jsonObject(c.values)
		text := fmt.Sprintf(`{"first": %s, "a": %s, "last": %s}`, column, column, column)
		iod := NewJsonReader(ctx).SetReader(strings.NewReader(text)).SetSchema(schemaOf(meta.StringType, c.type_, meta.StringType)).Read()
		if iod.Error != nil {
			t.Errorf("%v, %s: %v", c.type_, c.values, iod.Error)
			continue
		}
		s := iod.Series[1]
		if s.Type() != c.type_ || s.Len() != len(c.want) || iod.Series[0].Type() != meta.StringType || iod.Series[2].Type() != meta.StringType {
			t.Errorf("%v, %s: expected %d rows, got %d of type %v", c.type_, c.values, len(c.want), s.Len(), s.Type())
			continue
		}
		for i, want := range c.want {
			got := s.Get(i)
			if s.IsNull(i) {
				got = nil
			}
			if got != want { // a time is equal when it also has the zone UTC
				t.Errorf("%v, %s, row %d: expected %T %v, got %T %v", c.type_, c.values, i, want, want, got, got)
			}
		}
		if nullable := strings.Contains(c.values, "null"); s.IsNullable() != nullable {
			t.Errorf("%v, %s: expected nullable %v, got %v", c.type_, c.values, nullable, s.IsNullable())
		}
	}
}

// jsonObject returns a column of a JSON file with these values.
func jsonObject(values string) string {
	if values == "" {
		return "{}"
	}
	rows := []string{}
	for i, value := range strings.Split(values, ", ") {
		rows = append(rows, fmt.Sprintf(`"%d": %s`, i, value))
	}
	return "{" + strings.Join(rows, ", ") + "}"
}

// A value that has no value of the type is an error, never a null or another value.
func Test_IoJson_ReadWithSchemaErrors(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		types []meta.BaseType
		want  []string
	}{
		"decimals":         {`{"a": {"0": 1, "1": 1.5}}`, []meta.BaseType{meta.Int64Type}, []string{"'a'", "row 1", "1.5", "Int64"}},
		"exponent":         {`{"a": {"0": 1e3}}`, []meta.BaseType{meta.IntType}, []string{"'a'", "row 0", "1e3", "Int"}},
		"does not fit":     {`{"a": {"0": 9223372036854775808}}`, []meta.BaseType{meta.Int64Type}, []string{"'a'", "row 0", "9223372036854775808"}},
		"too large":        {`{"a": {"0": null, "1": 1e999}}`, []meta.BaseType{meta.Float64Type}, []string{"'a'", "row 1", "1e999"}},
		"text":             {`{"a": {"0": 1}, "b": {"0": "x"}}`, []meta.BaseType{meta.Int64Type, meta.Float64Type}, []string{"'b'", "row 0", `"x"`, "Float64"}},
		"text of a null":   {`{"a": {"0": "NA"}}`, []meta.BaseType{meta.Float64Type}, []string{"'a'", "row 0", `"NA"`}},
		"bool as a number": {`{"a": {"0": true}}`, []meta.BaseType{meta.Int64Type}, []string{"'a'", "row 0", "true"}},
		"number as a time": {`{"a": {"0": 1580466600000}}`, []meta.BaseType{meta.TimeType}, []string{"'a'", "row 0", "1580466600000", "Time"}},
		"two date orders":  {`{"a": {"0": "01/31/2020", "1": "31/01/2020", "2": "01/02/2020"}}`, []meta.BaseType{meta.TimeType}, []string{"'a'", "01/02/2020"}},
		"list":             {`{"a": {"0": [1]}}`, []meta.BaseType{meta.StringType}, []string{"'a'", "row 0", "lists"}},
		"rows":             {`{"a": {"0": 1, "1": 2}, "b": {"0": 1}}`, []meta.BaseType{meta.Int64Type, meta.Int64Type}, []string{"'b'", "1 rows"}},
		"more columns":     {`{"a": {"0": 1}, "b": {"0": 1}, "c": {"0": 1}}`, []meta.BaseType{meta.Int64Type}, []string{"schema", "1", "more"}},
		"fewer columns":    {`{"a": {"0": 1}}`, []meta.BaseType{meta.Int64Type, meta.Int64Type}, []string{"schema", "2", "1"}},
		"no columns":       {`{}`, []meta.BaseType{meta.Int64Type}, []string{"schema", "1", "0"}},
		"type":             {`{"a": {"0": 1}}`, []meta.BaseType{meta.NullType}, []string{"'a'", "not supported"}},
	} {
		iod := NewJsonReader(ctx).SetReader(strings.NewReader(c.text)).SetSchema(schemaOf(c.types...)).Read()
		if iod.Error == nil {
			t.Errorf("%s: expected an error, got %d columns", name, len(iod.Series))
			continue
		}
		for _, want := range c.want {
			if !strings.Contains(iod.Error.Error(), want) {
				t.Errorf("%s: expected %s in the error, got: %v", name, want, iod.Error)
			}
		}
	}
}

// With a schema, all types come back as they were written.
func Test_IoJson_RoundTripWithSchema(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const n = 300
	nulls := make([]bool, n)
	bools, ints, int64s, floats := make([]bool, n), make([]int, n), make([]int64, n), make([]float64, n)
	texts, times, durations := make([]string, n), make([]time.Time, n), make([]time.Duration, n)
	for i := range nulls {
		nulls[i], bools[i], ints[i] = rng.Intn(5) == 0, rng.Intn(2) == 0, rng.Intn(1000)
		int64s[i], floats[i] = int64(rng.Uint64()), float64(rng.Intn(100))/float64(1+rng.Intn(3))
		texts[i] = []string{"", "a", "NA", "null", "1", "è\n\"", "Na"}[rng.Intn(7)]
		zone := time.FixedZone("", 60*(rng.Intn(1440)-720))
		times[i] = time.Unix(rng.Int63n(1<<33), rng.Int63n(1e9)).In(zone)
		durations[i] = time.Duration(rng.Uint64())
	}
	for _, mask := range [][]bool{nil, nulls} {
		columns := []series.Series{
			series.NewSeriesBool(bools, mask, true, ctx), series.NewSeriesInt(ints, mask, true, ctx), series.NewSeriesInt64(int64s, mask, true, ctx),
			series.NewSeriesFloat64(floats, mask, true, ctx), series.NewSeriesString(texts, mask, true, ctx),
			series.NewSeriesTime(times, mask, true, ctx), series.NewSeriesDuration(durations, mask, true, ctx),
		}
		types := []meta.BaseType{}
		for _, s := range columns {
			types = append(types, s.Type())
		}
		text := writeJsonText(t, jsonColumns(columns...))
		iod := NewJsonReader(ctx).SetReader(strings.NewReader(text)).SetSchema(schemaOf(types...)).Read()
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		for j, s := range columns {
			back := iod.Series[j]
			if back.Type() != s.Type() || back.IsNullable() != s.IsNullable() {
				t.Errorf("expected %v, nullable %v, got %v, nullable %v", s.Type(), s.IsNullable(), back.Type(), back.IsNullable())
				continue
			}
			if s.Type() == meta.StringType && !reflect.DeepEqual(back.Data(), s.Data()) {
				t.Errorf("expected the same data below the nulls, got %q", back.Data())
			}
			for i := 0; i < n; i++ {
				want, got := s.Get(i), back.Get(i)
				if instant, ok := want.(time.Time); ok {
					want = instant.UTC()
				}
				if back.IsNull(i) != s.IsNull(i) || !s.IsNull(i) && got != want {
					t.Errorf("%v, row %d: expected %v, null %v, got %v, null %v", s.Type(), i, want, s.IsNull(i), got, back.IsNull(i))
				}
			}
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
		"mixed types":   {`{"a": {"0": 1, "1": 2, "2": 3, "3": 4}, "b": {"0": null, "1": 1, "2": "x", "3": 3}}`, []string{"'b'", "row 2", "number", `"x"`}},
		"empty text":    {`{"a": {"0": 1, "1": ""}}`, []string{"'a'", "row 1", "number", `""`}},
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
