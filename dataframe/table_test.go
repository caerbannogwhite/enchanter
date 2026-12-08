package dataframe

import (
	"fmt"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strconv"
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
			if got := tableCells(out)[2:]; !reflect.DeepEqual(got, want) { // after the names and the types
				t.Fatalf("%d rows, SetNRows(%d), SetTailLen(%d):\nexpected %v\ngot      %v", n, c.nrows, c.tailLen, want, got)
			}
		}
	}
}

// Every cell copied the table before it. A table with 20,000 rows took 7 seconds.
func TestDataFrame_Table_ManyRows(t *testing.T) {
	ctx := enchanter.NewContext()
	values := make([]int, 5000)
	for i := range values {
		values[i] = i
	}
	df := NewDataFrame(ctx).AddSeries("v", series.NewSeriesInt(values, nil, true, ctx))

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	table := df.Table(NewPPrintParams().SetNRows(len(values)))
	runtime.ReadMemStats(&after)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 10 {
		t.Errorf("a table of %d bytes: expected at most 10 MB, got %d", len(table), mb)
	}
	for i, cells := range tableCells(table)[2:] {
		if len(cells) != 1 || cells[0] != fmt.Sprint(i) {
			t.Fatalf("row %d: got %v", i, cells)
		}
	}
}

// tableCells returns the cells of a table, without the spaces around them.
func tableCells(table string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(table, "\n") {
		if !strings.HasPrefix(line, "│") && !strings.HasPrefix(line, "┊") {
			continue
		}
		cells := strings.FieldsFunc(line, func(r rune) bool { return r == '│' || r == '┊' })
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	return rows
}

// A null shows the NA text of the context, and the value under it does not matter. An
// infinite number under a null was shown, a large one changed the format of the column,
// and texts, bools, times and durations had an NA text of their own.
func TestDataFrame_Table_Nulls(t *testing.T) {
	for _, naText := range []string{enchanter.NA_TEXT, "(no value)"} {
		ctx := enchanter.NewContext().SetNaText(naText)
		for _, hidden := range []float64{0, 1e300, 1e-300, 123456.789, math.Inf(1), math.Inf(-1), math.NaN()} {
			df := NewDataFrame(ctx).AddSeriesFromFloat64s("x", []float64{1.5, hidden, 2.5}, []bool{false, true, false}, false)
			out := df.Table(NewPPrintParams())
			if got, want := tableCells(out)[2:], [][]string{{"1.500"}, {naText}, {"2.500"}}; !reflect.DeepEqual(got, want) {
				t.Errorf("%v under the null: expected %v, got\n%s", hidden, want, out)
			}
		}

		df := NewDataFrame(ctx)
		for name, s := range columnsOfEveryType([]int{0, -1, 1}, ctx) {
			df = df.AddSeries(name, s)
		}
		out := df.Table(NewPPrintParams().SetWidth(200))
		for j, cell := range tableCells(out)[3] {
			if cell != naText {
				t.Errorf("%s: expected %q for the null, got %q", df.Names()[j], naText, cell)
			}
		}
	}
}

// A column of whole numbers shows all their digits, also when they are large. From 1e9 on
// they were shown as 1.235e9, so two ids could look the same, and 3 was 3.000e0.
func TestDataFrame_Table_WholeNumbers(t *testing.T) {
	numbers := []int64{3, -20, 1234567890, 1234567891, 1<<53 + 1, math.MaxInt64, math.MinInt64}
	ints, want := make([]int, len(numbers)), [][]string{}
	for i, v := range numbers {
		ints[i] = int(v)
		want = append(want, []string{strconv.FormatInt(v, 10), strconv.Itoa(ints[i])})
	}
	df := NewDataFrame(enchanter.NewContext()).AddSeriesFromInt64s("id", numbers, nil, false).AddSeriesFromInts("n", ints, nil, false)
	if out := df.Table(NewPPrintParams()); !reflect.DeepEqual(tableCells(out)[2:], want) {
		t.Errorf("expected %v, got\n%s", want, out)
	}
}

// Names and texts are as wide as their number of characters. They were measured in bytes,
// so a text that fits was cut, and a character could be cut in two.
func TestDataFrame_Table_Characters(t *testing.T) {
	texts := []string{"Verona", "Verona", "Verona", "Verona", "Zürich", "ăâîșțăâîșț"}
	df := NewDataFrame(enchanter.NewContext()).
		AddSeriesFromStrings("città", texts, nil, false).
		AddSeriesFromStrings("größenklasse", texts, nil, false).
		AddSeriesFromStrings("stadt", slices.Repeat([]string{"Düsseldorf"}, len(texts)), nil, false)
	out := df.Table(NewPPrintParams())
	for _, line := range []string{
		"│ città  │ größenklasse │ stadt      │\n",
		"│ Verona │ Verona       │ Düsseldorf │\n",
		"│ Zürich │ Zürich       │ Düsseldorf │\n",
		"│ ăâî... │ ăâîșțăâîșț   │ Düsseldorf │\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("expected the line %q, got\n%s", line, out)
		}
	}
}

// Only a text can be cut. A column is as wide as most of its texts, so false was shown as
// f... after four times true.
func TestDataFrame_Table_OnlyTextsAreCut(t *testing.T) {
	df := NewDataFrame(enchanter.NewContext()).
		AddSeriesFromBools("b", []bool{true, true, true, true, false}, nil, false).
		AddSeriesFromDurations("d", []time.Duration{1, 1, 1, 1, 123456 * time.Second}, nil, false).
		AddSeriesFromStrings("s", []string{"a", "a", "a", "a", "a long text"}, nil, false)
	out := df.Table(NewPPrintParams())
	want := [][]string{{"true", "1ns", "a"}, {"true", "1ns", "a"}, {"true", "1ns", "a"}, {"true", "1ns", "a"}, {"false", "34h17m36s", "a l..."}}
	if got := tableCells(out)[2:]; !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got\n%s", want, out)
	}
}

// The first column is always in the table. It is cut when it is wider than the table. It
// was left out, so a frame with one column of long texts had an empty table.
func TestDataFrame_Table_WideFirstColumn(t *testing.T) {
	ctx := enchanter.NewContext()
	long := strings.Repeat("0123456789", 20)
	for _, width := range []int{100, 20, 12, 9, 5, 0} {
		for _, df := range []DataFrame{
			NewDataFrame(ctx).AddSeriesFromStrings("text", []string{long, long}, nil, false),
			NewDataFrame(ctx).AddSeriesFromStrings(long, []string{long, long}, nil, false).AddSeriesFromInts("n", []int{1, 2}, nil, false),
		} {
			name := df.Names()[0]
			cut := func(s string) string {
				if n := max(len("String"), width-3); len(s) > n {
					return s[:n-3] + "..."
				}
				return s
			}
			out := df.Table(NewPPrintParams().SetWidth(width))
			if got, want := tableCells(out), [][]string{{cut(name)}, {"String"}, {cut(long)}, {cut(long)}}; !reflect.DeepEqual(got, want) {
				t.Errorf("width %d: expected %v, got\n%s", width, want, out)
			}
		}
	}
}
