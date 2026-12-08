package io

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/series"
)

func Test_IoXpt_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, nil, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToXpt().
		SetPath("test.xpt").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.xpt")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.xpt")
	if err != nil {
		t.Error(err.Error())
	}
}

// xptRoundTrip writes the data to a file and reads it back.
func xptRoundTrip(t *testing.T, iod *IoData) *IoData {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.xpt")
	if err := iod.ToXpt().SetPath(path).Write(); err != nil {
		t.Fatal(err)
	}
	back := FromXpt(ctx).SetPath(path).Read()
	if back.Error != nil {
		t.Fatal(back.Error)
	}
	return back
}

// A duration column is written in seconds, the unit SAS uses for a time of day
// and for the length of an interval. The columns around it keep their values.
func Test_IoXpt_WriteDurations(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesInt64([]int64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesDuration([]time.Duration{1500 * time.Millisecond, time.Hour, 7}, []bool{false, false, true}, false, ctx), SeriesMeta{Name: "d"})
	iod.AddSeries(series.NewSeriesInt64([]int64{10, 20, 30}, nil, false, ctx), SeriesMeta{Name: "c"})

	back := xptRoundTrip(t, iod)
	for name, want := range map[string][]string{"a": {"1", "2", "3"}, "d": {"1.5", "3600", "Na"}, "c": {"10", "20", "30"}} {
		if got := back.ByName(name).DataAsString(); !reflect.DeepEqual(got, want) {
			t.Errorf("column %s: expected %v, got %v", name, want, got)
		}
	}
}

// The label of a missing value is not a number: A was read as 131072. It is a null, and
// it keeps its label when the data is written again.
func Test_IoXpt_MissingValueWithLabel(t *testing.T) {
	label := func(b byte) float64 {
		v, err := (&SasFloat{b, 0, 0, 0, 0, 0, 0, 0}).ToIeee(binary.BigEndian)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesFloat64([]float64{label('A'), 131072, label('_'), math.NaN(), 7}, []bool{true, false, false, false, true}, false, ctx), SeriesMeta{Name: "a"})

	for i := 0; i < 2; i++ {
		iod = xptRoundTrip(t, iod)
		if got, want := iod.Series[0].DataAsString(), []string{"Na", "131072", "Na", "Na", "Na"}; !reflect.DeepEqual(got, want) {
			t.Errorf("expected %v, got %v", want, got)
		}
		var labels []bool
		for _, v := range iod.Series[0].(series.Float64s).Float64s() {
			labels = append(labels, IsIbmSpecialMissingValue(v))
		}
		if want := []bool{true, false, true, false, false}; !reflect.DeepEqual(labels, want) {
			t.Errorf("expected labels at %v, got %v", want, labels)
		}
	}
}

// Every column comes back with its values, whatever the columns around it
// hold. A record has no separators, so one value of the wrong length shifts
// everything after it.
func Test_IoXpt_RoundTrip(t *testing.T) {
	texts := []string{"", "a", "ab", "è", "日本語", "🐇", "long text with spaces in it", "naïve café"}
	rng := rand.New(rand.NewSource(1))

	for round := 0; round < 200; round++ {
		n := rng.Intn(12)
		rows := func() []bool {
			nulls := make([]bool, n)
			for i := range nulls {
				nulls[i] = rng.Intn(4) == 0
			}
			return nulls
		}

		iod := NewIoData(ctx)
		want := [][]any{} // nil for a null
		types := ""
		for j := 0; j < 1+rng.Intn(6); j++ {
			nulls := rows()
			column := make([]any, n)
			var s series.Series
			switch rng.Intn(6) {
			case 0:
				data := make([]bool, n)
				for i := range data {
					data[i] = rng.Intn(2) == 0
					column[i] = 0.0
					if data[i] {
						column[i] = 1.0
					}
				}
				s = series.NewSeriesBool(data, nulls, false, ctx)
			case 1:
				data := make([]int, n)
				for i := range data {
					data[i] = rng.Intn(2000) - 1000
					column[i] = float64(data[i])
				}
				s = series.NewSeriesInt(data, nulls, false, ctx)
			case 2:
				data := make([]int64, n)
				for i := range data {
					data[i] = rng.Int63n(1<<53) - 1<<52
					column[i] = float64(data[i])
				}
				s = series.NewSeriesInt64(data, nulls, false, ctx)
			case 3:
				data := make([]float64, n)
				for i := range data {
					data[i] = rng.NormFloat64()
					column[i] = data[i]
				}
				s = series.NewSeriesFloat64(data, nulls, false, ctx)
			case 4:
				data := make([]time.Duration, n)
				for i := range data {
					data[i] = time.Duration(rng.Intn(100000)) * time.Second
					column[i] = data[i].Seconds()
				}
				s = series.NewSeriesDuration(data, nulls, false, ctx)
			case 5:
				data := make([]string, n)
				for i := range data {
					data[i] = texts[rng.Intn(len(texts))]
					column[i] = data[i]
				}
				s = series.NewSeriesString(data, nulls, false, ctx)
			}
			for i, null := range nulls {
				if _, isText := s.(series.Strings); null && isText {
					column[i] = "" // SAS has no other null for text
				} else if null {
					column[i] = nil
				}
			}
			types += s.Type().String() + " "
			want = append(want, column)
			iod.AddSeries(s, SeriesMeta{Name: "c" + string(rune('0'+j))})
		}
		back := xptRoundTrip(t, iod)
		if len(back.Series) != len(want) {
			t.Fatalf("%s: expected %d columns, got %d", types, len(want), len(back.Series))
		}
		for j, s := range back.Series {
			if s.Len() != n {
				t.Fatalf("%s: column %d: expected %d rows, got %d", types, j, n, s.Len())
			}
			for i := range want[j] {
				var got any
				if !s.IsNull(i) {
					got = s.Get(i)
				}
				if got != want[j][i] {
					t.Fatalf("%s: column %d, row %d: expected %v, got %v", types, j, i, want[j][i], got)
				}
			}
		}
	}
}

// The file has the same layout for all versions, the one of the versions 5 and 6.
func Test_IoXpt_WriteVersions(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesInt64([]int64{1, 2}, nil, false, ctx), SeriesMeta{Name: "a"})
	for _, version := range []XptVersionType{XPT_VERSION_5, XPT_VERSION_6, XPT_VERSION_8, XPT_VERSION_9} {
		var b bytes.Buffer
		if err := iod.ToXpt().SetVersion(version).SetWriter(&b).Write(); err != nil {
			t.Errorf("version %d: %v", version, err)
			continue
		}
		for _, r := range []*XptReader{FromXpt(ctx), FromXpt(ctx).SetVersion(XPT_VERSION_5), FromXpt(ctx).SetVersion(XPT_VERSION_6)} {
			back := r.SetReader(bytes.NewReader(b.Bytes())).Read()
			if back.Error != nil || !reflect.DeepEqual(elements(back.Series[0]), []any{1.0, 2.0}) {
				t.Errorf("version %d: got %s, error %v", version, xptSummary(back), back.Error)
			}
		}
	}
}

// The bytes are those of the SAS document, also where the reader does not look at them.
func Test_IoXpt_WriteLayout(t *testing.T) {
	const one, hundred = "A\x10\x00\x00\x00\x00\x00\x00", "B\x64\x00\x00\x00\x00\x00\x00"
	number := series.NewSeriesInt64([]int64{1, 100}, nil, false, ctx)
	text := func(texts ...string) series.Series { return series.NewSeriesString(texts, nil, false, ctx) }

	for name, c := range map[string]struct {
		columns []series.Series
		want    string
	}{
		"no columns": {nil, xptHead5("VALUES")},
		"numbers and text": {[]series.Series{text("ab", "c"), number, text("", "xyz"), number},
			xptHead5("VALUES", xptVariable{2, 2, "a", "", "", 0}, xptVariable{1, 8, "b", "", "", 2}, xptVariable{2, 3, "c", "", "", 10}, xptVariable{1, 8, "d", "", "", 13}) +
				xptRecords("ab"+one+"   "+one+"c "+hundred+"xyz"+hundred)},
		"no rows":       {[]series.Series{text()}, xptHead5("VALUES", xptVariable{2, 1, "a", "", "", 0})},
		"text":          {[]series.Series{text("", "x")}, xptHead5("VALUES", xptVariable{2, 1, "a", "", "", 0}) + xptRecords(" x")},
		"an empty text": {[]series.Series{text("x", "")}, xptHead5("VALUES", xptVariable{2, 81, "a", "", "", 0}) + xptRecords("x"+strings.Repeat(" ", 161))},
		"a row of 80 bytes": {[]series.Series{text(strings.Repeat("x", 79), ""), text("", "")},
			xptHead5("VALUES", xptVariable{2, 79, "a", "", "", 0}, xptVariable{2, 2, "b", "", "", 79}) + xptRecords(strings.Repeat("x", 79)+strings.Repeat(" ", 83))},
	} {
		iod := NewIoData(ctx)
		for j, s := range c.columns {
			iod.AddSeries(s, SeriesMeta{Name: string(rune('a' + j))})
		}
		var b bytes.Buffer
		if err := iod.ToXpt().SetWriter(&b).Write(); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := b.String()
		for i := 0; i < max(len(got), len(c.want)); i += 80 {
			if record := i / 80; record == 1 || record == 2 || record == 5 || record == 6 {
				continue // the version of SAS and the time
			}
			if len(got) < i+80 || len(c.want) < i+80 || got[i:i+80] != c.want[i:i+80] {
				t.Errorf("%s: record %d: expected\n%q, got\n%q", name, i/80, c.want[min(i, len(c.want)):], got[min(i, len(got)):])
				break
			}
		}
	}
}

// A name is cut after the last character that fits into 8 bytes. The cut was in the
// middle of a character.
func Test_IoXpt_WriteNames(t *testing.T) {
	for name, want := range map[string]string{
		"":                               "",
		"a":                              "a",
		"abcdefgh":                       "abcdefgh",
		"abcdefghi":                      "abcdefgh",
		"Quantit\u00e0":                  "Quantit",
		"Quantit\u00e0 x":                "Quantit",
		"Quanti\u00e0x":                  "Quanti\u00e0",
		"\u65e5\u672c\u8a9e\u3067":       "\u65e5\u672c",
		"\U0001f407\U0001f407\U0001f407": "\U0001f407\U0001f407",
	} {
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesInt64([]int64{1}, nil, false, ctx), SeriesMeta{Name: name})
		if got := xptRoundTrip(t, iod).SeriesMeta[0].Name; got != want {
			t.Errorf("%q: expected %q, got %q", name, want, got)
		}
	}
}

// Rows of empty texts at the end are not lost. They looked like the spaces that fill
// the last record of the file.
func Test_IoXpt_WriteBlankRowsAtTheEnd(t *testing.T) {
	for _, length := range []int{0, 1, 2, 7, 39, 40, 41, 79, 80, 81, 82, 200} {
		for _, rows := range []int{0, 1, 2, 3, 4, 79, 80, 81, 82, 200} {
			for _, first := range []string{"", "x", strings.Repeat("x", length)} {
				if len(first) > length {
					continue
				}
				one, two := make([]string, rows), make([]string, rows)
				nulls := make([]bool, rows)
				if rows > 0 {
					one[0] = first
				}
				for i := range two {
					nulls[i] = i%2 == 0
					two[i] = map[bool]string{true: "a text below a null", false: []string{"", " ", "   "}[i%3]}[nulls[i]]
				}
				iod := NewIoData(ctx)
				iod.AddSeries(series.NewSeriesString(one, nil, false, ctx), SeriesMeta{Name: "one"})
				iod.AddSeries(series.NewSeriesString(two, nulls, false, ctx), SeriesMeta{Name: "two"})

				back := xptRoundTrip(t, iod)
				if got := back.Series[0].Data().([]string); !reflect.DeepEqual(got, one) {
					t.Fatalf("%d rows, a text of %d bytes: expected %d rows, got %d", rows, len(first), len(one), len(got))
				}
				for _, m := range back.SeriesMeta {
					if m.Length < 1 {
						t.Fatalf("column '%s' has the length %d", m.Name, m.Length)
					}
				}
			}
		}
	}
}

// All numbers in the file are floats, which do not have every whole number above 2^53. The
// number 1234567890123456789 was written as 1234567890123456768.
func Test_IoXpt_WriteLargeWholeNumbers(t *testing.T) {
	numbers := []int64{
		0, 1, -1, 1<<53 - 1, 1 << 53, 1<<53 + 1, 1<<53 + 2, 1<<54 + 1, 1<<54 + 2, 1<<54 + 4, 1 << 62, 1234567890123456789, 1234567890123456768,
		math.MaxInt64, math.MaxInt64 - 1023, math.MinInt64, math.MinInt64 + 1, -1 << 53, -1<<53 - 1,
	}
	for _, number := range numbers {
		closest, _ := new(big.Float).SetInt64(number).Float64()
		isFloat := new(big.Float).SetInt64(number).Cmp(big.NewFloat(closest)) == 0

		columns := []series.Series{series.NewSeriesInt64([]int64{5, number}, nil, true, ctx)}
		if int64(int(number)) == number {
			columns = append(columns, series.NewSeriesInt([]int{5, int(number)}, nil, true, ctx))
		}
		for _, column := range columns {
			iod := NewIoData(ctx)
			iod.AddSeries(column, SeriesMeta{Name: "id"})
			var b bytes.Buffer
			err := iod.ToXpt().SetWriter(&b).Write()
			if !isFloat {
				want := fmt.Sprintf("XptWriter: column 'id', row 1: the format cannot hold %d", number)
				if err == nil || !strings.HasPrefix(err.Error(), want) || b.Len() != 0 {
					t.Errorf("%d: expected an error that starts with %q, got %v and %d bytes", number, want, err, b.Len())
				}
			} else if err != nil {
				t.Errorf("%d: %v", number, err)
			} else if back := FromXpt(ctx).SetReader(&b).Read(); back.Error != nil || back.At(0).Get(1) != closest {
				t.Errorf("%d: expected %v, got %v, %v", number, closest, back.Series, back.Error)
			}
		}
	}

	// What is under a null does not matter.
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesInt64([]int64{math.MaxInt64}, []bool{true}, true, ctx), SeriesMeta{Name: "id"})
	if back := xptRoundTrip(t, iod); !back.At(0).IsNull(0) {
		t.Errorf("a null: got %v", back.At(0))
	}
}

// What the format cannot hold is an error, and the file is not replaced.
func Test_IoXpt_ErrorsLeaveTheFileAlone(t *testing.T) {
	one := func(name string, s series.Series) *IoData {
		iod := NewIoData(ctx)
		iod.AddSeries(s, SeriesMeta{Name: name})
		return iod
	}
	number := series.NewSeriesInt64([]int64{1}, nil, false, ctx)
	sameStart := one("temperature_max", number)
	sameStart.AddSeries(number, SeriesMeta{Name: "temperature_min"})
	sameCharacters := one("Quantit\u00e0", number)
	sameCharacters.AddSeries(number, SeriesMeta{Name: "Quantit\u00e8"})
	manyColumns := NewIoData(ctx)
	for i := 0; i < 10000; i++ {
		manyColumns.AddSeries(number, SeriesMeta{Name: strconv.Itoa(i)})
	}

	for name, write := range map[string]func(w func(*IoData) *XptWriter) error{
		"a time column": func(w func(*IoData) *XptWriter) error {
			return w(one("t", series.NewSeriesTime([]time.Time{{}}, nil, false, ctx))).Write()
		},
		"version 7":       func(w func(*IoData) *XptWriter) error { return w(one("a", number)).SetVersion(7).Write() },
		"unknown version": func(w func(*IoData) *XptWriter) error { return w(one("a", number)).SetVersion(99).Write() },
		"infinity": func(w func(*IoData) *XptWriter) error {
			return w(one("a", series.NewSeriesFloat64([]float64{math.Inf(1)}, nil, false, ctx))).Write()
		},
		"a number of 1e300": func(w func(*IoData) *XptWriter) error {
			return w(one("a", series.NewSeriesFloat64([]float64{1e300}, nil, false, ctx))).Write()
		},
		"a whole number above 2^53": func(w func(*IoData) *XptWriter) error {
			return w(one("a", series.NewSeriesInt64([]int64{1<<53 + 1}, nil, false, ctx))).Write()
		},
		"the same 8 letters":    func(w func(*IoData) *XptWriter) error { return w(sameStart).Write() },
		"the same 7 characters": func(w func(*IoData) *XptWriter) error { return w(sameCharacters).Write() },
		"10000 columns":         func(w func(*IoData) *XptWriter) error { return w(manyColumns).Write() },
		"text of 40000 bytes": func(w func(*IoData) *XptWriter) error {
			return w(one("a", series.NewSeriesString([]string{strings.Repeat("x", 40000)}, nil, false, ctx))).Write()
		},
	} {
		path := filepath.Join(t.TempDir(), "keep.xpt")
		if err := os.WriteFile(path, []byte("previous contents"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := write(func(iod *IoData) *XptWriter { return iod.ToXpt().SetPath(path) }); err == nil {
			t.Errorf("%s: expected an error", name)
		}
		if got, _ := os.ReadFile(path); string(got) != "previous contents" {
			t.Errorf("%s: the file was replaced by %d other bytes", name, len(got))
		}
	}
}
