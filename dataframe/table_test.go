package dataframe

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// Table returns the rendered text table, so a consumer can place it
// itself instead of having it printed.
func TestDataFrame_Table(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{1, 2, 3}, nil, false).
		AddSeriesFromStrings("name", []string{"ada", "bob", "cyn"}, nil, false)

	out := df.Table(NewPPrintParams())
	for _, want := range []string{"3 rows, 2 columns", "id", "name", "ada", "Int64", "String"} {
		if !strings.Contains(out, want) {
			t.Errorf("table must contain %q, got:\n%s", want, out)
		}
	}

	// An errored frame renders as its error.
	broken := df.Select("missing")
	if out := broken.Table(NewPPrintParams()); !strings.Contains(out, "missing") {
		t.Errorf("an errored frame must render its error, got %q", out)
	}

	// An empty frame says so.
	empty := NewDataFrame(ctx).AddSeriesFromInt64s("id", []int64{}, nil, false)
	if out := empty.Table(NewPPrintParams()); !strings.Contains(out, "Empty DataFrame") {
		t.Errorf("an empty frame must say so, got %q", out)
	}
}

// A one-row string column used to panic inside the string formatter's
// width computation. The shape line uses the singular.
func TestDataFrame_Table_OneRow(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).AddSeriesFromStrings("s", []string{"only"}, nil, false)
	out := df.Table(NewPPrintParams())
	for _, want := range []string{"only", "1 row, 1 column"} {
		if !strings.Contains(out, want) {
			t.Errorf("table must contain %q, got:\n%s", want, out)
		}
	}
}

// Integer columns print whole numbers, and duration columns print the Go
// duration text. Integers used to grow adaptive decimals ("4.000") and
// every duration rendered as the NA text.
func TestDataFrame_Table_IntsAndDurations(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromInt64s("n", []int64{4, 81, 1875}, nil, false).
		AddSeriesFromDurations("d", []time.Duration{time.Hour, time.Minute, time.Second}, nil, false)
	out := df.Table(NewPPrintParams())
	for _, want := range []string{" 4 ", " 81 ", " 1875 ", "1h0m0s", "1m0s", "1s"} {
		if !strings.Contains(out, want) {
			t.Errorf("table must contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "4.000") {
		t.Errorf("integers must not grow decimals, got:\n%s", out)
	}
}

// Every box line of the table has the same width, null string cells
// included: an unpadded NA cell used to shorten its row.
func TestDataFrame_Table_NullStringAlignment(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromStrings("s", []string{"abcdef", "x", "ghijkl"}, []bool{false, true, false}, true)
	out := df.Table(NewPPrintParams())
	want := -1
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.HasPrefix(line, "╭") {
			want = len([]rune(line))
		}
		if want > 0 && strings.HasPrefix(line, "│") && len([]rune(line)) != want {
			t.Errorf("misaligned row (%d runes, want %d): %q", len([]rune(line)), want, line)
		}
	}
}

// The empty-frame text survives the lipgloss branch: it used to discard
// the rendered string.
func TestDataFrame_Table_EmptyLipGloss(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).AddSeriesFromStrings("s", []string{}, nil, false)
	out := df.Table(NewPPrintParams().SetUseLipGloss(true))
	if !strings.Contains(out, "Empty DataFrame") {
		t.Errorf("empty frame with lipgloss lost its text, got %q", out)
	}
}

// A table has as many rows as SetNRows asks for, or all of them. When rows are
// left out, the first ones and the last ones show, with a line of dots between
// them. The cells of the last rows look like those of the first ones.
func TestDataFrame_Table_Rows(t *testing.T) {
	ctx := enchanter.NewContext()
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	for n := 1; n <= 30; n++ {
		ids, bools, ints, texts := make([]int64, n), make([]bool, n), make([]int, n), make([]string, n)
		times, durations, nulls := make([]time.Time, n), make([]time.Duration, n), make([]bool, n)
		for i := 0; i < n; i++ {
			ids[i], bools[i], ints[i], texts[i] = int64(i), i%2 == 0, -i, fmt.Sprintf("text%02d", i)
			times[i], durations[i], nulls[i] = t0.AddDate(0, 0, i), time.Duration(i+10)*time.Second, i%5 == 4
		}
		// The names are as wide as the texts, because a column can be too narrow
		// for its longest ones.
		df := NewDataFrame(ctx).
			AddSeriesFromInt64s("id", ids, nil, false).
			AddSeriesFromBools("bools", bools, nulls, false).
			AddSeriesFromInts("i", ints, nulls, false).
			AddSeriesFromStrings("string", texts, nulls, false).
			AddSeriesFromTimes("2020-01-01 00:00:00", times, nulls, false).
			AddSeriesFromDurations("d", durations, nulls, false).
			AddSeries("na", series.NewSeriesNA(n, ctx))

		for _, c := range []struct{ nrows, tailLen, first, last int }{
			{10, 3, 7, 3}, // the default
			{0, 3, 7, 3},
			{1, 3, 1, 0},
			{2, 3, 1, 1},
			{3, 3, 1, 2},
			{4, 3, 1, 3},
			{5, 0, 5, 0},
			{5, 20, 1, 4},
			{100, 3, 100, 0},
		} {
			want := [][]string{}
			addRow := func(i int) {
				row := []string{fmt.Sprint(i)}
				for _, s := range df.series[1:] {
					row = append(row, s.GetAsString(i))
				}
				want = append(want, row)
			}
			if n <= c.first+c.last {
				for i := 0; i < n; i++ {
					addRow(i)
				}
			} else {
				for i := 0; i < c.first; i++ {
					addRow(i)
				}
				want = append(want, []string{"⋮", "⋮", "⋮", "⋮", "⋮", "⋮", "⋮"})
				for i := n - c.last; i < n; i++ {
					addRow(i)
				}
			}

			out := df.Table(NewPPrintParams().SetNRows(c.nrows).SetTailLen(c.tailLen))
			got := [][]string{}
			for _, line := range strings.Split(out, "\n") {
				if !strings.HasPrefix(line, "│") && !strings.HasPrefix(line, "┊") {
					continue
				}
				cells := strings.FieldsFunc(line, func(r rune) bool { return r == '│' || r == '┊' })
				for i := range cells {
					cells[i] = strings.TrimSpace(cells[i])
				}
				got = append(got, cells)
			}
			if got = got[2:]; !reflect.DeepEqual(got, want) { // after the names and the types
				t.Fatalf("%d rows, SetNRows(%d), SetTailLen(%d):\nexpected %v\ngot      %v", n, c.nrows, c.tailLen, want, got)
			}
		}
	}
}
