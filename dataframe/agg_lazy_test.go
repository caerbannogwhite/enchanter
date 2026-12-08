package dataframe

import (
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// GroupBy returns a grouped frame. Its source stays as it was and can be joined.
func TestGroupBy_LeavesTheSourceAlone(t *testing.T) {
	ctx := enchanter.NewContext()
	a := NewDataFrame(ctx).
		AddSeries("k", series.NewSeriesString([]string{"x", "y"}, nil, false, ctx)).
		AddSeries("va", series.NewSeriesInt64([]int64{1, 2}, nil, false, ctx))
	b := NewDataFrame(ctx).
		AddSeries("k", series.NewSeriesString([]string{"y", "z"}, nil, false, ctx)).
		AddSeries("vb", series.NewSeriesInt64([]int64{3, 4}, nil, false, ctx))

	if g := a.GroupBy("k"); !g.IsGrouped() || a.IsGrouped() {
		t.Fatalf("expected a grouped result and a source without groups")
	}

	// Join still produces the inner match on k=y
	j := a.Join(JoinInner, b, "k")
	if j.Err() != nil {
		t.Fatalf("join errored: %v", j.Err())
	}
	if j.NRows() != 1 {
		t.Fatalf("inner join rows = %d, want 1", j.NRows())
	}
}
