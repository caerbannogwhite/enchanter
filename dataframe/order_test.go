package dataframe

import (
	"math"
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// OrderBy returns a new frame. The source keeps its rows, also when the two
// frames came from the same columns.
func TestOrderBy_LeavesTheSourceAlone(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{3, 1, 2}, nil, false).
		AddSeriesFromStrings("name", []string{"three", "one", "two"}, nil, false).
		AddSeriesFromFloat64s("v", []float64{30, 10, 20}, nil, false)
	source := [][]string{{"3", "three", "30"}, {"1", "one", "10"}, {"2", "two", "20"}}

	for _, c := range []struct {
		name string
		run  func() DataFrame
		want [][]string
	}{
		{"one column", func() DataFrame { return df.Select("id").OrderBy(Asc("id")) },
			[][]string{{"1"}, {"2"}, {"3"}}},
		{"ascending", func() DataFrame { return df.OrderBy(Asc("id")) },
			[][]string{{"1", "one", "10"}, {"2", "two", "20"}, {"3", "three", "30"}}},
		{"descending", func() DataFrame { return df.OrderBy(Desc("v")) },
			[][]string{{"3", "three", "30"}, {"2", "two", "20"}, {"1", "one", "10"}}},
		{"no keys", func() DataFrame { return df.OrderBy() }, source},
	} {
		res := c.run()
		if res.Err() != nil {
			t.Fatalf("%s: %v", c.name, res.Err())
		}
		if got := res.Records(false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: expected %v, got %v", c.name, c.want, got)
		}
		if got := df.Records(false); !reflect.DeepEqual(got, source) {
			t.Fatalf("%s: OrderBy changed its source: expected %v, got %v", c.name, source, got)
		}
	}
}

// OrderBy gives the rows the order a stable sort of their ranks gives, for one
// to three keys of any type, ascending or descending. Nulls are last in
// ascending order, after NaN. Rows with equal keys keep their order.
func TestOrderBy_AgreesWithStableSort(t *testing.T) {
	values := keyValues()
	values["float64"] = append(values["float64"], math.NaN())
	rng := rand.New(rand.NewSource(1))

	for round := 0; round < 500; round++ {
		ctx := enchanter.NewContext()
		n := 1 + rng.Intn(60)
		rowNumbers := make([]int, n)
		for i := range rowNumbers {
			rowNumbers[i] = i
		}
		df := NewDataFrame(ctx).AddSeriesFromInts("row", append([]int{}, rowNumbers...), nil, false)

		nKeys := 1 + rng.Intn(3)
		params := make([]SortParam, nKeys)
		ranks := make([][]int, nKeys)
		desc := ""
		for k := range params {
			name := string(rune('a' + k))
			kind := keyKinds[rng.Intn(len(keyKinds))]
			cells := make([]int, n)
			ranks[k] = make([]int, n)
			for i := range cells {
				cells[i] = rng.Intn(len(values[kind])+1) - 1
				ranks[k][i] = cells[i]
				if cells[i] == -1 {
					ranks[k][i] = len(values[kind])
				}
			}
			df = df.AddSeries(name, keyColumn(kind, values[kind], cells, ctx))

			if rng.Intn(2) == 0 {
				params[k] = Asc(name)
				desc += "Asc " + kind + ", "
			} else {
				params[k] = Desc(name)
				desc += "Desc " + kind + ", "
				for i := range ranks[k] {
					ranks[k][i] = -ranks[k][i]
				}
			}
		}

		want := append([]int{}, rowNumbers...)
		sort.SliceStable(want, func(i, j int) bool {
			for k := range ranks {
				if a, b := ranks[k][want[i]], ranks[k][want[j]]; a != b {
					return a < b
				}
			}
			return false
		})

		before := df.Records(false)
		res := df.OrderBy(params...)
		if res.Err() != nil {
			t.Fatalf("%s: %v", desc, res.Err())
		}
		if got := res.Col("row").Data(); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s\nranks %v\nexpected rows %v\ngot      rows %v", desc, ranks, want, got)
		}
		for i, row := range want {
			if got := res.Records(false)[i]; !reflect.DeepEqual(got, before[row]) {
				t.Fatalf("%s: output row %d is %v, expected source row %d, %v", desc, i, got, row, before[row])
			}
		}
		if !reflect.DeepEqual(df.Records(false), before) {
			t.Fatalf("%s: OrderBy changed its source", desc)
		}
	}
}

// Two equal instants in different locations are a tie, so the next key
// decides.
func TestOrderBy_EqualInstants(t *testing.T) {
	ctx := enchanter.NewContext()
	noon := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	elsewhere := noon.In(time.FixedZone("UTC+2", 2*60*60))
	df := NewDataFrame(ctx).
		AddSeries("at", series.NewSeriesTime([]time.Time{noon, elsewhere, noon, elsewhere}, nil, false, ctx)).
		AddSeriesFromInt64s("n", []int64{4, 3, 2, 1}, nil, false)

	res := df.OrderBy(Asc("at"), Asc("n"))
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	if want, got := []int64{1, 2, 3, 4}, res.Col("n").Data(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

// Agg returns the groups in key order, with the NaN group after the numbers
// and the null group at the end.
func TestAgg_GroupOrderWithNaN(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromFloat64s("k", []float64{5, math.NaN(), 0, 3, 9, 1, 4}, []bool{false, false, true, false, false, false, false}, false).
		AddSeriesFromFloat64s("v", []float64{1, 1, 1, 1, 1, 1, 1}, nil, false)

	res := df.GroupBy("k").Agg(Sum("v")).Run()
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	want := []string{"1", "3", "4", "5", "9", "NaN", "Na"}
	if got := res.Col("k").DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected groups %v, got %v", want, got)
	}
}
