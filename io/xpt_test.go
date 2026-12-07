package io

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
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
		// A column of numbers at the end: the reader takes rows of blank text at
		// the end of a file for padding.
		last := make([]float64, n)
		column := make([]any, n)
		for i := range last {
			last[i], column[i] = float64(i+1), float64(i+1)
		}
		want = append(want, column)
		iod.AddSeries(series.NewSeriesFloat64(last, nil, false, ctx), SeriesMeta{Name: "last"})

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

	for name, write := range map[string]func(w func(*IoData) *XptWriter) error{
		"a time column": func(w func(*IoData) *XptWriter) error {
			return w(one("t", series.NewSeriesTime([]time.Time{{}}, nil, false, ctx))).Write()
		},
		"version 5":       func(w func(*IoData) *XptWriter) error { return w(one("a", number)).SetVersion(XPT_VERSION_5).Write() },
		"unknown version": func(w func(*IoData) *XptWriter) error { return w(one("a", number)).SetVersion(99).Write() },
		"infinity": func(w func(*IoData) *XptWriter) error {
			return w(one("a", series.NewSeriesFloat64([]float64{math.Inf(1)}, nil, false, ctx))).Write()
		},
		"the same 8 letters": func(w func(*IoData) *XptWriter) error { return w(sameStart).Write() },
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
