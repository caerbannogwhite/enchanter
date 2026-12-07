package dataframe

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// threeColumns returns a frame with room for a fourth column behind its list
// of columns, which is where two frames built on it could meet.
func threeColumns(ctx *enchanter.Context) DataFrame {
	return NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{1, 2}, nil, false).
		AddSeriesFromStrings("name", []string{"a", "b"}, nil, false).
		AddSeriesFromFloat64s("v", []float64{10, 20}, nil, false)
}

// Replace returns a new frame and leaves its source as it was.
func TestReplace_LeavesTheSourceAlone(t *testing.T) {
	ctx := enchanter.NewContext()
	df := threeColumns(ctx)

	res := df.Replace("v", series.NewSeriesFloat64([]float64{-1, -2}, nil, false, ctx))
	if want, got := [][]string{{"1", "a", "-1"}, {"2", "b", "-2"}}, res.Records(false); !reflect.DeepEqual(got, want) {
		t.Errorf("result: expected %v, got %v", want, got)
	}
	if want, got := [][]string{{"1", "a", "10"}, {"2", "b", "20"}}, df.Records(false); !reflect.DeepEqual(got, want) {
		t.Errorf("Replace changed its source: expected %v, got %v", want, got)
	}
}

// Two frames extended from the same one each keep their own column.
func TestAddSeries_FramesWithTheSameSource(t *testing.T) {
	ctx := enchanter.NewContext()
	for name, parent := range map[string]DataFrame{
		"built by AddSeries": threeColumns(ctx),
		"Select":             threeColumns(ctx).Select("id", "name", "v"),
		"SelectMatching":     threeColumns(ctx).SelectMatching("id", "name", "v"),
		"SelectAt":           threeColumns(ctx).SelectAt(0, 1, 2),
		"OrderBy":            threeColumns(ctx).OrderBy(Asc("id")),
	} {
		one := parent.AddSeriesFromInt64s("one", []int64{1, 1}, nil, false)
		two := parent.AddSeriesFromInt64s("two", []int64{2, 2}, nil, false)
		if want, got := [][]string{{"id", "name", "v", "one"}, {"1", "a", "10", "1"}, {"2", "b", "20", "1"}}, one.Records(true); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: first frame: expected %v, got %v", name, want, got)
		}
		if want, got := [][]string{{"id", "name", "v", "two"}, {"1", "a", "10", "2"}, {"2", "b", "20", "2"}}, two.Records(true); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: second frame: expected %v, got %v", name, want, got)
		}
	}
}

// A filtered frame and its source can both be extended.
func TestFilter_ThenAddSeriesToBoth(t *testing.T) {
	ctx := enchanter.NewContext()
	df := threeColumns(ctx)

	filtered := df.Filter([]bool{true, false}).AddSeriesFromBools("flag", []bool{true}, nil, false)
	df.AddSeriesFromInt64s("other", []int64{7, 7}, nil, false)
	if want, got := [][]string{{"id", "name", "v", "flag"}, {"1", "a", "10", "true"}}, filtered.Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// The slice Names returns belongs to the caller.
func TestNames_IsACopy(t *testing.T) {
	df := threeColumns(enchanter.NewContext())

	names := df.Names()
	names[0] = "changed"
	if want, got := []string{"id", "name", "v"}, df.Names(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// GroupBy and Agg read their arguments when they are called, not when the
// aggregation runs.
func TestGroupBy_KeepsItsOwnArguments(t *testing.T) {
	df := threeColumns(enchanter.NewContext())

	by := []string{"id"}
	grouped := df.GroupBy(by...)
	by[0] = "name"

	aggs := []aggregator{Sum("v")}
	agg := grouped.Agg(aggs...)
	aggs[0] = Sum("id")

	if want, got := [][]string{{"id", "sum(v)"}, {"1", "10"}, {"2", "20"}}, agg.Run().Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// Goroutines that extend the same frame each get their own column.
func TestAddSeries_FromGoroutines(t *testing.T) {
	ctx := enchanter.NewContext()
	for round := 0; round < 200; round++ {
		parent := threeColumns(ctx)
		frames := make([]DataFrame, 8)
		var wg sync.WaitGroup
		for g := range frames {
			wg.Add(1)
			go func() {
				defer wg.Done()
				v := int64(g)
				frames[g] = parent.AddSeriesFromInt64s(string(rune('a'+g)), []int64{v, v}, nil, false)
			}()
		}
		wg.Wait()
		for g, df := range frames {
			if name, v := df.NameAt(3), df.ColAt(3).Get(0).(int64); name != string(rune('a'+g)) || v != int64(g) {
				t.Fatalf("frame %d has the column %q with the value %d", g, name, v)
			}
		}
	}
}

// Goroutines can read files with the same context. Each frame has the texts of
// its own file. This used to stop the process with "concurrent map writes".
func TestReadCsv_ManyGoroutines(t *testing.T) {
	const rows = 5000
	ctx := enchanter.NewContext()

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := [][]string{{"own", "shared"}}
			for i := 0; i < rows; i++ {
				want = append(want, []string{fmt.Sprintf("file %d, row %d", g, i), fmt.Sprintf("row %d", i)})
			}
			var csv strings.Builder
			for _, row := range want {
				fmt.Fprintf(&csv, "%q,%s\n", row[0], row[1])
			}

			df := ReadCsv(ctx).SetReader(strings.NewReader(csv.String())).Read()
			if got := df.Records(true); df.Err() != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("file %d: the frame is not what the file holds, error %v", g, df.Err())
			}
		}()
	}
	wg.Wait()
}

// Several goroutines can use the same context and the same frames at the same
// time. The race detector finds a write to something they share, even when the
// results are right.
func TestFrame_ManyGoroutines(t *testing.T) {
	const rows = 2000
	ctx := enchanter.NewContext()

	var csv strings.Builder
	csv.WriteString("id,name,v,flag,at\n")
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&csv, "%d,name %d,%d.5,%v,2020-01-%02d\n", i%50, i, i%7, i%3 == 0, 1+i%28)
	}
	read := func() DataFrame { return ReadCsv(ctx).SetReader(strings.NewReader(csv.String())).Read() }
	frame := read()
	took := make([]time.Duration, rows)
	nulls := make([]bool, rows)
	for i := range took {
		took[i] = time.Duration(i) * time.Second
		nulls[i] = i%5 == 0
	}
	frame = frame.AddSeriesFromDurations("took", took, nulls, false)
	other := frame.Select("id", "name", "v").Slice(0, rows/2)
	grouped := frame.GroupBy("id", "flag")

	written := func(write func(b *bytes.Buffer) error) func() string {
		return func() string {
			var b bytes.Buffer
			if err := write(&b); err != nil {
				return err.Error()
			}
			return b.String()
		}
	}
	records := func(f func() DataFrame) func() string {
		return func() string {
			df := f()
			return fmt.Sprint(df.Err(), df.Types(), df.Records(true))
		}
	}

	operations := map[string]func() string{
		"ReadCsv":        records(read),
		"AddSeries":      records(func() DataFrame { return frame.AddSeries("sum", frame.Col("v").Add(frame.Col("id"))) }),
		"Replace":        records(func() DataFrame { return frame.Replace("v", frame.Col("v").Mul(-1.0)) }),
		"Select":         records(func() DataFrame { return frame.Select("v", "id") }),
		"SelectMatching": records(func() DataFrame { return frame.SelectMatching("^v") }),
		"SelectAt":       records(func() DataFrame { return frame.SelectAt(3, 1) }),
		"Filter":         records(func() DataFrame { return frame.Filter(frame.Col("v").Gt(2.0).And(frame.Col("flag"))) }),
		"Slice":          records(func() DataFrame { return frame.Slice(10, 200) }),
		"TakeIndices":    records(func() DataFrame { return frame.TakeIndices([]int{5, 3, 5}) }),
		"OrderBy":        records(func() DataFrame { return frame.OrderBy(Desc("v"), Asc("name")) }),
		"Join":           records(func() DataFrame { return frame.Join(JoinLeft, other, "id", "name") }),
		"Ungroup":        records(func() DataFrame { return grouped.Ungroup() }),
		"Agg": records(func() DataFrame {
			return grouped.Agg(Count(), Sum("v"), Mean("v"), Median("v"), Min("v"), Max("v"), Std("v")).Run().OrderBy(Asc("id"), Asc("flag"))
		}),
		"new texts":     records(func() DataFrame { return frame.AddSeries("new", frame.Col("name").Add(" ").Add(frame.Col("v"))) }),
		"Table":         func() string { return frame.Table(NewPPrintParams()) },
		"ToArrowRecord": func() string { return fmt.Sprint(frame.ToArrowRecord()) },
		"WriteCsv":      written(func(b *bytes.Buffer) error { return frame.WriteCsv().SetWriter(b).Write() }),
		"WriteJson":     written(func(b *bytes.Buffer) error { return frame.WriteJson().SetWriter(b).Write() }),
		"WriteHtml":     written(func(b *bytes.Buffer) error { return frame.WriteHtml().SetWriter(b).Write() }),
		"WriteMarkdown": written(func(b *bytes.Buffer) error { return frame.WriteMarkdown().SetWriter(b).Write() }),
	}

	var wg sync.WaitGroup
	for name, operation := range operations {
		want := operation()
		for g := 0; g < 3; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if got := operation(); got != want {
					t.Errorf("%s: the result is different when other goroutines use the frame\nexpected %.200s\ngot      %.200s", name, want, got)
				}
			}()
		}
	}
	wg.Wait()
}

// Join does not write into the slice of names it is given. When it gets no
// names, it looks for them itself and used to put them into the room of the
// slice.
func TestJoin_LeavesTheNamesAlone(t *testing.T) {
	df := threeColumns(enchanter.NewContext())
	names := []string{"mine"}
	if res := df.Join(JoinInner, df, names[:0]...); res.Err() != nil {
		t.Fatal(res.Err())
	}
	if names[0] != "mine" {
		t.Errorf("the slice of the caller changed to %v", names)
	}
}
