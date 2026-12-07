package dataframe

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// A condition on a null is null, and a row with a null condition is dropped.
// The value stored under the null does not count.
func TestFilter_NullConditionDropsTheRow(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, stored := range []int64{0, 100} {
		df := NewDataFrame(ctx).
			AddSeriesFromInt64s("age", []int64{12, 40, stored}, []bool{false, false, true}, false).
			AddSeriesFromStrings("who", []string{"ann", "bob", "cat"}, nil, false)
		age := df.Col("age")

		for _, c := range []struct {
			name string
			mask series.Series
			want []string
		}{
			{"age < 18", age.Lt(int64(18)), []string{"ann"}},
			{"age >= 18", age.Ge(int64(18)), []string{"bob"}},
			{"not (age < 18)", age.Lt(int64(18)).Not(), []string{"bob"}},
			{"not (age >= 18)", age.Ge(int64(18)).Not(), []string{"ann"}},
			{"age != 12", age.Ne(int64(12)), []string{"bob"}},
		} {
			res := df.Filter(c.mask)
			if res.Err() != nil {
				t.Fatalf("%s: %v", c.name, res.Err())
			}
			if got := res.Col("who").DataAsString(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s, %d stored under the null: expected %v, got %v", c.name, stored, c.want, got)
			}
			if got := df.Col("who").Filter(c.mask).DataAsString(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s on one column, %d stored under the null: expected %v, got %v", c.name, stored, c.want, got)
			}
		}
	}
}

// A comparison with a column of type NA is null in every row, so no row is left.
func TestFilter_ConditionOnNAColumn(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromInt64s("id", []int64{1, 2}, nil, false).
		AddSeries("note", series.NewSeriesNA(2, ctx))

	res := df.Filter(df.Col("note").Eq("x"))
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	if want, got := [][]string{{"id", "note"}}, res.Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
	if res := df.Filter(series.NewSeriesNA(3, ctx)); res.Err() == nil {
		t.Error("a mask of 3 elements for 2 rows must be an error")
	}
}

// A mask does not need a context, and it does not change. With nulls in it, the filter
// crashed.
func TestFilter_MaskWithoutContext(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).AddSeriesFromInts("x", []int{1, 2, 3}, nil, false)
	for name, mask := range map[string]series.Bools{
		"nulls":    series.NewSeriesBool([]bool{true, true, true}, []bool{false, true, false}, false, nil),
		"no nulls": series.NewSeriesBool([]bool{true, false, true}, nil, false, nil),
	} {
		before := slices.Clone(mask.Bools())
		filtered := df.Filter(mask)
		if !slices.Equal(mask.Bools(), before) {
			t.Errorf("%s: the mask changed from %v to %v", name, before, mask.Bools())
		}
		if got := fmt.Sprint(filtered.Records(false)); filtered.Err() != nil || got != "[[1] [3]]" {
			t.Errorf("%s: expected the rows 1 and 3, got %s, %v", name, got, filtered.Err())
		}
	}
}
