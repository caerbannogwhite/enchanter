package dataframe

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

func TestGroupTableSingleAndMulti(t *testing.T) {
	ctx := enchanter.NewContext()
	// single string key: a,b,a,a,b -> 2 groups, ids stable by first appearance
	k := series.NewSeriesString([]string{"a", "b", "a", "a", "b"}, nil, false, ctx)
	g := newGroupTable([]series.Series{k})
	ids := make([]int, 5)
	for i := 0; i < 5; i++ {
		ids[i] = g.idOf(i)
	}
	if g.numGroups() != 2 {
		t.Fatalf("groups = %d, want 2", g.numGroups())
	}
	if !(ids[0] == ids[2] && ids[0] == ids[3] && ids[1] == ids[4] && ids[0] != ids[1]) {
		t.Fatalf("bad id assignment: %v", ids)
	}

	// multi-key: (int, string) — exact composite equality, no collisions
	ci := series.NewSeriesInt64([]int64{1, 1, 2, 1}, nil, false, ctx)
	cs := series.NewSeriesString([]string{"x", "y", "x", "x"}, nil, false, ctx)
	g2 := newGroupTable([]series.Series{ci, cs})
	m := []int{g2.idOf(0), g2.idOf(1), g2.idOf(2), g2.idOf(3)}
	// rows 0 and 3 are (1,"x"); 1 is (1,"y"); 2 is (2,"x")
	if !(m[0] == m[3] && m[0] != m[1] && m[0] != m[2] && m[1] != m[2]) {
		t.Fatalf("multi-key ids wrong: %v", m)
	}
	if g2.numGroups() != 3 {
		t.Fatalf("multi groups = %d, want 3", g2.numGroups())
	}
}

func TestGroupTableNullKeys(t *testing.T) {
	ctx := enchanter.NewContext()
	// nulls at rows 1 and 3 form ONE group distinct from non-null "a"
	k := series.NewSeriesString([]string{"a", "", "a", ""}, []bool{false, true, false, true}, false, ctx)
	g := newGroupTable([]series.Series{k})
	ids := []int{g.idOf(0), g.idOf(1), g.idOf(2), g.idOf(3)}
	if !(ids[0] == ids[2] && ids[1] == ids[3] && ids[0] != ids[1]) {
		t.Fatalf("null-key grouping wrong: %v", ids)
	}
	if g.numGroups() != 2 {
		t.Fatalf("groups = %d, want 2", g.numGroups())
	}
}

func TestGroupTableSingleKeyAllocBound(t *testing.T) {
	ctx := enchanter.NewContext()
	vals := make([]string, 10000)
	for i := range vals {
		vals[i] = []string{"a", "b", "c"}[i%3] // 3 groups, 10k rows
	}
	k := series.NewSeriesString(vals, nil, false, ctx)
	allocs := testing.AllocsPerRun(3, func() {
		g := newGroupTable([]series.Series{k})
		for i := 0; i < len(vals); i++ {
			g.idOf(i)
		}
	})
	// O(groups)+map-growth, NOT O(rows). The old string(buf) impl allocs ~10000/run.
	if allocs > 100 {
		t.Fatalf("single-key idOf allocated %.0f/run — want O(groups), not O(rows)", allocs)
	}
}

func TestGroupTableMultiKeyAllocBound(t *testing.T) {
	ctx := enchanter.NewContext()
	a := make([]int64, 10000)
	b := make([]string, 10000)
	for i := range a {
		a[i] = int64(i % 5)
		b[i] = []string{"x", "y"}[i%2]
	}
	ci := series.NewSeriesInt64(a, nil, false, ctx)
	cs := series.NewSeriesString(b, nil, false, ctx)
	allocs := testing.AllocsPerRun(3, func() {
		g := newGroupTable([]series.Series{ci, cs})
		for i := 0; i < 10000; i++ {
			g.idOf(i)
		}
	})
	if allocs > 100 {
		t.Fatalf("multi-key idOf allocated %.0f/run — array key should be alloc-free", allocs)
	}
}

func TestGroupTableTimesSameInstantDifferentLocation(t *testing.T) {
	ctx := enchanter.NewContext()
	// Same instant, different *Location: raw time.Time equality (what a
	// map[time.Time]key would use) compares wall/monotonic reading AND
	// Location, so tm == tm2 is false even though tm.Equal(tm2) is true.
	// The group-key table must key on instant equality (UnixNano), not raw
	// time.Time equality, so these two rows must land in ONE group.
	tm := time.Date(2020, 1, 1, 12, 0, 0, 0, time.UTC)
	tm2 := tm.In(time.FixedZone("plus", 0))
	k := series.NewSeriesTime([]time.Time{tm, tm2}, nil, false, ctx)
	g := newGroupTable([]series.Series{k})
	id0 := g.idOf(0)
	id1 := g.idOf(1)
	if id0 != id1 {
		t.Fatalf("same-instant Times with different Location got different ids: %d vs %d", id0, id1)
	}
	if g.numGroups() != 1 {
		t.Fatalf("groups = %d, want 1", g.numGroups())
	}
}

// 0 equals -0 and a NaN equals any other NaN, as in a join. This does not depend
// on the number of keys: one key, 2 to 8 keys and more keys have their own code.
func TestGroupBy_ZerosAndNaNs(t *testing.T) {
	nan, otherNaN := math.NaN(), math.Float64frombits(math.Float64bits(math.NaN())^1)
	floats := []float64{nan, 0, 1, math.Copysign(0, -1), otherNaN, nan, math.Copysign(nan, -1)}
	keys := []string{"f"}
	df := NewDataFrame(enchanter.NewContext()).AddSeriesFromFloat64s("f", floats, nil, false)

	for len(keys) < 10 {
		res := df.GroupBy(keys...).Agg(Count()).Run()
		if res.Err() != nil {
			t.Fatal(res.Err())
		}
		if want, got := []string{"0", "1", "NaN"}, res.Col("f").DataAsString(); !slices.Equal(got, want) {
			t.Errorf("%d keys: expected the groups %v, got %v", len(keys), want, got)
		}
		if want, got := []string{"2", "1", "4"}, res.Col("n").DataAsString(); !slices.Equal(got, want) {
			t.Errorf("%d keys: expected the counts %v, got %v", len(keys), want, got)
		}

		name := fmt.Sprint("key ", len(keys))
		keys = append(keys, name)
		df = df.AddSeriesFromInt64s(name, make([]int64, len(floats)), nil, false)
	}
}
