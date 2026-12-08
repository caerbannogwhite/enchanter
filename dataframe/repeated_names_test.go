package dataframe

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// intFrame returns a frame with the given names. Each column has its own values: 10 and 11
// in the first one, 20 and 21 in the second one, and so on, times factor. The columns k
// have the values 1 and 2.
func intFrame(ctx *enchanter.Context, factor int, names string) DataFrame {
	df := NewDataFrame(ctx)
	for i, name := range strings.Fields(names) {
		values := []int{factor * 10 * (i + 1), factor*10*(i+1) + 1}
		if name == "k" && i == 0 {
			values = []int{1, 2}
		}
		df = df.AddSeries(name, series.NewSeriesInt(values, nil, false, ctx))
	}
	return df
}

// A frame can have two columns with the same name, and a second join made such names. Join
// looked up the columns by name, so each of them had the values of the first one.
func TestJoin_RepeatedNames(t *testing.T) {
	ctx := enchanter.NewContext()

	for _, c := range []struct {
		left, right string
		on          []string
		want        string // the names and the first row
	}{
		{"k v", "k v", []string{"k"}, "k=1 v_x=20 v_y=200"},

		// The columns of a frame that has a name twice.
		{"k a a b", "k c", []string{"k"}, "k=1 a=20 a=30 b=40 c=200"},
		{"k c", "k a a b", []string{"k"}, "k=1 c=20 a=200 a=300 b=400"},

		// A new name is not one of the names that are there.
		{"k v_x v_y v", "k v", []string{"k"}, "k=1 v_x=20 v_y=30 v_x_x=40 v_y_y=200"},
		{"k v v_x", "k v v_y", []string{"k"}, "k=1 v_x_x=20 v_x=30 v_y_y=200 v_y=300"},
		{"k v v_y", "k v v_x", []string{"k"}, "k=1 v_x_x=20 v_y=30 v_y_y=200 v_x=300"},
		{"k a a", "k a a", []string{"k"}, "k=1 a_x=20 a_x_x=30 a_y=200 a_y_y=300"},
		{"k a a_x", "k a a_x", []string{"k"}, "k=1 a_x_x=20 a_x_x_x=30 a_y=200 a_x_y=300"},

		// The first column with the name of the key is the key, the others are data.
		{"k v k", "k w", []string{"k"}, "k=1 v=20 k_x=30 w=200"},
		{"k w", "k v k", []string{"k"}, "k=1 w=20 v=200 k_y=300"},
	} {
		for _, how := range []JoinType{JoinInner, JoinLeft, JoinRight, JoinOuter} {
			df := intFrame(ctx, 1, c.left).Join(how, intFrame(ctx, 10, c.right), c.on...)
			if df.Err() != nil {
				t.Errorf("[%s] and [%s]: %v", c.left, c.right, df.Err())
				continue
			}
			got := []string{}
			for i, name := range df.Names() {
				got = append(got, fmt.Sprintf("%s=%v", name, df.ColAt(i).Get(0)))
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("[%s] and [%s], join %v:\nexpected %s\ngot      %s", c.left, c.right, how, c.want, strings.Join(got, " "))
			}
		}
	}
}

// The search for a new name began again for each column. With 2000 equal names on both sides,
// this took 5.7 GB.
func TestJoin_ManyEqualNames(t *testing.T) {
	ctx := enchanter.NewContext()
	const n = 400
	left, right := intFrame(ctx, 1, "k"+strings.Repeat(" v", n)), intFrame(ctx, 10, "k"+strings.Repeat(" v", n))

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	df := left.Join(JoinInner, right, "k")
	runtime.ReadMemStats(&after)
	if df.Err() != nil || df.NCols() != 1+2*n {
		t.Fatalf("expected %d columns, got %d, %v", 1+2*n, df.NCols(), df.Err())
	}
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 5 {
		t.Errorf("expected less than 5 MB, got %d", mb)
	}
	for i := 0; i < n; i++ {
		x, y := "v"+strings.Repeat("_x", i+1), "v"+strings.Repeat("_y", i+1)
		if names := df.Names(); names[1+i] != x || names[1+n+i] != y {
			t.Fatalf("columns %d: expected %s and %s, got %s and %s", i, x, y, names[1+i], names[1+n+i])
		}
	}
}

// One frame after the other is joined to the first. Every value is there once, and every
// column can be found by its name.
func TestJoin_ManyFramesWithTheSameNames(t *testing.T) {
	ctx := enchanter.NewContext()
	df := intFrame(ctx, 1, "k v")
	want := "20"
	for factor := 2; factor <= 9; factor++ {
		df = df.Join(JoinInner, intFrame(ctx, factor, "k v"), "k")
		want += fmt.Sprintf(" %d", 20*factor)
	}
	if df.Err() != nil {
		t.Fatal(df.Err())
	}

	values, seen := []string{}, map[string]bool{}
	for i, name := range df.Names() {
		if seen[name] {
			t.Errorf("the name %s is there twice: %v", name, df.Names())
		}
		seen[name] = true
		if name != "k" {
			values = append(values, fmt.Sprint(df.ColAt(i).Get(0)))
		}
	}
	if got := strings.Join(values, " "); got != want {
		t.Errorf("expected the values %s, got %s", want, got)
	}
}

// Without names, a join uses the names that are in both frames. A name that is there twice
// is one key.
func TestJoin_RepeatedNamesWithoutKeys(t *testing.T) {
	ctx := enchanter.NewContext()
	df := intFrame(ctx, 1, "k v k").Join(JoinInner, intFrame(ctx, 10, "k w"))
	if df.Err() != nil {
		t.Fatal(df.Err())
	}
	if got := fmt.Sprint(df.Names(), df.Records(false)); got != "[k v k_x w] [[1 20 30 200] [2 21 31 201]]" {
		t.Errorf("got %s", got)
	}
}

// SelectMatching returns every column that matches, also when two have the same name.
func TestSelectMatching_RepeatedNames(t *testing.T) {
	ctx := enchanter.NewContext()
	df := intFrame(ctx, 1, "k a b a")
	for patterns, want := range map[string]string{
		".":     "[k a b a] [[1 20 30 40] [2 21 31 41]]",
		"a":     "[a a] [[20 40] [21 41]]",
		"b a .": "[b a a k] [[30 20 40 1] [31 21 41 2]]",
	} {
		selected := df.SelectMatching(strings.Fields(patterns)...)
		if got := fmt.Sprint(selected.Names(), selected.Records(false)); selected.Err() != nil || got != want {
			t.Errorf("%q: expected %s, got %s, %v", patterns, want, got, selected.Err())
		}
	}
}
