package dataframe

import (
	"reflect"
	"testing"

	"github.com/caerbannogwhite/enchanter"
)

// The key columns of an aggregation have the name, the type and the time format
// of their source. This also holds without rows, for keys of type NA, and when
// another column has the same data.
func TestAgg_KeyColumnsAreLikeTheirSource(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, cells := range [][]int{{}, {1, -1, 1, 0}} {
		for kind, key := range columnsOfEveryType(cells, ctx) {
			res := NewDataFrame(ctx).
				AddSeries("other", key).
				AddSeries("key", key).
				GroupBy("key").Agg(Count()).Run()
			if res.Err() != nil {
				t.Errorf("%s, %d rows: %v", kind, len(cells), res.Err())
				continue
			}

			want := []string{}
			if len(cells) > 0 && kind != "na" {
				want = append(want, key.GetAsString(3), key.GetAsString(0)) // sorted
			}
			if len(cells) > 0 {
				want = append(want, enchanter.NA_TEXT)
			}
			if got := res.Names(); !reflect.DeepEqual(got, []string{"key", "n"}) {
				t.Errorf("%s, %d rows: expected the names key and n, got %v", kind, len(cells), got)
				continue
			}
			if got := res.Col("key"); got.Type() != key.Type() || !reflect.DeepEqual(got.DataAsString(), want) {
				t.Errorf("%s, %d rows: expected %s %v, got %s %v", kind, len(cells), key.Type(), want, got.Type(), got.DataAsString())
			}
		}
	}
}

// A column that gets nulls in a join keeps its type, its values and its time
// format.
func TestJoin_ColumnsWithNewNullsAreLikeTheirSource(t *testing.T) {
	ctx := enchanter.NewContext()
	ids := NewDataFrame(ctx).AddSeriesFromInt64s("id", []int64{7, 1, 2, 3}, nil, false)
	for kind, col := range columnsOfEveryType([]int{1, 0, -1}, ctx) {
		for how, df := range map[string]DataFrame{
			"a column":          NewDataFrame(ctx).AddSeriesFromInt64s("id", []int64{1, 2, 3}, nil, false).AddSeries("c", col),
			"a grouped column":  NewDataFrame(ctx).AddSeriesFromInt64s("id", []int64{1, 2, 3}, nil, false).AddSeries("c", col.Group()),
			"a column, no rows": NewDataFrame(ctx).AddSeriesFromInt64s("id", []int64{}, nil, false).AddSeries("c", col.Slice(0, 0)),
		} {
			want := []string{enchanter.NA_TEXT, col.GetAsString(0), col.GetAsString(1), enchanter.NA_TEXT}
			if df.NRows() == 0 {
				want = []string{enchanter.NA_TEXT, enchanter.NA_TEXT, enchanter.NA_TEXT, enchanter.NA_TEXT}
			}
			for name, res := range map[string]DataFrame{
				"left join":  ids.Join(JoinLeft, df, "id"),
				"right join": df.Join(JoinRight, ids, "id"),
				"outer join": ids.Join(JoinOuter, df, "id"),
			} {
				if res.Err() != nil {
					t.Errorf("%s, %s, %s: %v", name, how, kind, res.Err())
					continue
				}
				if got := res.Col("c"); got.Type() != col.Type() || !reflect.DeepEqual(got.DataAsString(), want) {
					t.Errorf("%s, %s, %s: expected %s %v, got %s %v", name, how, kind, col.Type(), want, got.Type(), got.DataAsString())
				}
			}
		}
	}
}
