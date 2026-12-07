package dataframe

import (
	"math"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

func TestAggRunSortedAndSkipNullByDefault(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeries("g", series.NewSeriesString([]string{"b", "a", "b"}, nil, false, ctx)).
		AddSeries("v", series.NewSeriesFloat64([]float64{1, 5, 0}, []bool{false, false, true}, false, ctx))

	out := df.GroupBy("g").Agg(Sum("v"), Std("v", WithDDoF(1))).Run()
	if out.Err() != nil {
		t.Fatalf("agg errored: %v", out.Err())
	}
	// sorted: a, b
	if out.Col("g").(series.Strings).GetAsString(0) != "a" {
		t.Fatalf("not sorted by key")
	}
	// b's null value skipped by default: sum(b) = 1, sample std of single value -> null
	sum := out.Col("sum(v)").(series.Float64s)
	if sum.Float64s()[1] != 1 {
		t.Fatalf("skip-null sum(b) = %v, want 1", sum.Float64s()[1])
	}
	std := out.Col("std(v)").(series.Float64s)
	if !std.IsNull(1) {
		t.Fatalf("sample std of single non-null should be null")
	}
}

// TestAggRunUnsupportedValueTypeErrors guards against a mistyped value
// column (e.g. Strings, which newAggValueView cannot accumulate) reaching
// accumulateChunk and panicking with an out-of-range slice index: Run must
// catch it up front and return an errored frame instead.
func TestAggRunUnsupportedValueTypeErrors(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeries("g", series.NewSeriesString([]string{"a", "a", "b"}, nil, false, ctx)).
		AddSeries("v", series.NewSeriesString([]string{"x", "y", "z"}, nil, false, ctx))

	out := df.GroupBy("g").Agg(Sum("v")).Run()
	if out.Err() == nil {
		t.Fatalf("expected error for Sum over a Strings column, got none")
	}
	if out.Err() == nil {
		t.Fatalf("expected non-nil GetError() for Sum over a Strings column")
	}
}

// TestAggRunStdHandComputed builds a frame with three unequal-size groups
// (A: 2 rows, B: 3 rows, C: 1 row) and checks each group's Std() result
// against a value computed by hand (population std, ddof=0, the default) —
// an independent expectation, not re-derived from accumulator.go or
// agg_engine.go.
//
//	A: [2, 4]     mean=3   variance=((2-3)^2+(4-3)^2)/2 = 1        std=1
//	B: [1, 2, 3]  mean=2   variance=((1-2)^2+0+(3-2)^2)/3 = 2/3     std=sqrt(2/3)
//	C: [10]       mean=10  variance=0/1 = 0 (single point, ddof=0)  std=0
func TestAggRunStdHandComputed(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeries("g", series.NewSeriesString([]string{"A", "A", "B", "B", "B", "C"}, nil, false, ctx)).
		AddSeries("v", series.NewSeriesFloat64([]float64{2, 4, 1, 2, 3, 10}, nil, false, ctx))

	out := df.GroupBy("g").Agg(Std("v")).Run()
	if out.Err() != nil {
		t.Fatalf("agg errored: %v", out.Err())
	}

	const eps = 1e-9
	want := map[string]float64{
		"A": 1.0,
		"B": math.Sqrt(2.0 / 3.0),
		"C": 0.0,
	}
	g := out.Col("g").(series.Strings)
	std := out.Col("std(v)").(series.Float64s)
	if out.NRows() != 3 {
		t.Fatalf("NRows = %d, want 3", out.NRows())
	}
	for i := 0; i < out.NRows(); i++ {
		key := g.GetAsString(i)
		w, ok := want[key]
		if !ok {
			t.Fatalf("unexpected group key %q", key)
		}
		if std.IsNull(i) {
			t.Fatalf("group %q: std(v) unexpectedly null", key)
		}
		if got := std.Float64s()[i]; math.Abs(got-w) > eps {
			t.Fatalf("group %q: std(v) = %v, want %v", key, got, w)
		}
	}
}

func TestAggRunOptionValidation(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeries("g", series.NewSeriesString([]string{"a"}, nil, false, ctx)).
		AddSeries("v", series.NewSeriesFloat64([]float64{1}, nil, false, ctx))
	out := df.GroupBy("g").Agg(Sum("v", WithDDoF(1))).Run() // ddof on Sum → error
	if out.Err() == nil {
		t.Fatalf("expected error for WithDDoF on Sum")
	}
	_ = math.Inf
}

// Without GroupBy the result has one row, also when the frame has no rows. The count is 0
// then, and the other values are null, as in SQL. The result had no row, so the count was
// missing after a filter that matches nothing.
func TestAgg_FrameWithoutRows(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{1, 2}, nil, false).
		AddSeriesFromFloat64s("x", []float64{1.5, 2.5}, nil, false).
		AddSeriesFromBools("b", []bool{true, false}, nil, false)
	empty := df.Filter(df.Col("id").Gt(int64(5)))

	for _, removeNAs := range []bool{true, false} {
		res := empty.Agg(Count(), Sum("id"), Mean("x"), Min("x"), Max("x"), Std("x"), Variance("x"), Median("x"), Quantile("x", 0.9), Any("b"), All("b")).
			RemoveNAs(removeNAs).Run()
		if res.Err() != nil || res.NRows() != 1 || res.NCols() != 11 {
			t.Fatalf("expected 1 row and 11 columns, got %d and %d, %v", res.NRows(), res.NCols(), res.Err())
		}
		if got := res.ColAt(0).Get(0); got != int64(0) {
			t.Errorf("expected the count 0, got %v", got)
		}
		for j := 1; j < res.NCols(); j++ {
			if !res.ColAt(j).IsNull(0) {
				t.Errorf("%s: expected a null, got %v", res.NameAt(j), res.ColAt(j).Get(0))
			}
		}
	}

	if res := NewDataFrame(ctx).Agg(Count()).Run(); res.Err() != nil || res.NRows() != 1 || res.ColAt(0).Get(0) != int64(0) {
		t.Errorf("a frame without columns: expected the count 0, got %v, %v", res.Records(false), res.Err())
	}

	// With GroupBy there is a row for each group, so there is none.
	if res := empty.GroupBy("id").Agg(Count()).Run(); res.Err() != nil || res.NRows() != 0 {
		t.Errorf("with GroupBy: expected no rows, got %v, %v", res.Records(false), res.Err())
	}
}
