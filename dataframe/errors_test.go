package dataframe

import (
	"strings"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// A join with a frame that has an error has that error. The right frame keeps
// the rows from before its failed step, so a join that does not look at the
// error returns rows that the step should have removed.
func TestJoin_KeepsTheErrorOfTheRightFrame(t *testing.T) {
	df := threeColumns(enchanter.NewContext())
	right := df.Select("id", "price")
	if right.Err() == nil {
		t.Fatal("Select must fail: there is no column price")
	}

	for _, how := range []JoinType{JoinInner, JoinLeft, JoinRight, JoinOuter} {
		res := df.Join(how, right, "id")
		if res.Err() == nil {
			t.Errorf("join type %v: no error, and the rows are %v", how, res.Records(true))
		} else if !strings.Contains(res.Err().Error(), right.Err().Error()) {
			t.Errorf("join type %v: expected the error %q, got %q", how, right.Err(), res.Err())
		}
	}
}

// A column that is an error gives its error to the frame, also when it is the
// first column of the frame.
func TestFrame_KeepsTheErrorOfAColumn(t *testing.T) {
	ctx := enchanter.NewContext()
	df := threeColumns(ctx)
	col := df.Col("price")
	message := col.(series.Errors).Err().Error()

	for name, res := range map[string]DataFrame{
		"AddSeries":                   df.AddSeries("new", col),
		"AddSeries to an empty frame": NewDataFrame(ctx).AddSeries("new", col),
		"Replace":                     df.Replace("v", col),
		"Filter":                      df.Filter(col),
	} {
		if res.Err() == nil {
			t.Errorf("%s: no error", name)
		} else if !strings.Contains(res.Err().Error(), message) {
			t.Errorf("%s: expected the error %q, got %q", name, message, res.Err())
		}
	}
}

// Equal texts have the same pointer only within one context. A frame can hold a
// column that was made with another one, and a join on it found no matches.
func TestJoin_TextKeysFromAnotherContext(t *testing.T) {
	ctx, other := enchanter.NewContext(), enchanter.NewContext()
	left := NewDataFrame(ctx).AddSeriesFromStrings("k", []string{"a", "b"}, nil, false)
	right := NewDataFrame(ctx).AddSeries("k", series.NewSeriesString([]string{"a", "b"}, nil, false, other))

	for _, how := range []JoinType{JoinInner, JoinLeft, JoinRight, JoinOuter} {
		if res := left.Join(how, right, "k"); res.Err() == nil {
			t.Errorf("join type %v: expected an error, got %v", how, res.Records(true))
		}
	}
}

// A nil series is an error. It was a crash, or an empty frame took it and the crash came
// later.
func TestFrames_NilSeries(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, df := range []DataFrame{NewDataFrame(ctx), NewDataFrame(ctx).AddSeriesFromInts("a", []int{1, 2}, nil, false)} {
		if got := df.AddSeries("b", nil); got.Err() == nil || got.NCols() != df.NCols() {
			t.Errorf("AddSeries to %d columns: expected an error, got %d columns, %v", df.NCols(), got.NCols(), got.Err())
		}
	}
	if got := NewDataFrame(ctx).AddSeriesFromInts("a", []int{1, 2}, nil, false).Replace("a", nil); got.Err() == nil {
		t.Error("Replace: expected an error")
	}
}
