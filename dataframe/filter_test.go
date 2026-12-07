package dataframe

import (
	"reflect"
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
