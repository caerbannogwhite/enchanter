package dataframe

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"testing"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// Two rows match when their key cells are equal, not when some combination
// of the cells is: (0, 8192) and (1, 0) are different keys.
func TestJoin_TwoKeysCompareValues(t *testing.T) {
	ctx := enchanter.NewContext()
	sales := NewDataFrame(ctx).
		AddSeriesFromInt64s("store", []int64{0, 5}, nil, false).
		AddSeriesFromInt64s("product", []int64{8192, 77}, nil, false).
		AddSeriesFromInt64s("qty", []int64{10, 20}, nil, false)
	prices := NewDataFrame(ctx).
		AddSeriesFromInt64s("store", []int64{1, 5}, nil, false).
		AddSeriesFromInt64s("product", []int64{0, 77}, nil, false).
		AddSeriesFromFloat64s("price", []float64{999, 1.5}, nil, false)

	res := sales.Join(JoinInner, prices, "store", "product")
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	want := [][]string{{"store", "product", "qty", "price"}, {"5", "77", "20", "1.5"}}
	if got := res.Records(true); !reflect.DeepEqual(got, want) {
		t.Errorf("inner join: expected %v, got %v", want, got)
	}
}

// joinByNestedLoop is the join contract written out: which left row (a)
// and right row (b) each output row holds, -1 where there is none.
func joinByNestedLoop(how JoinType, left, right [][]int) (a, b []int) {
	if how == JoinRight {
		b, a = joinByNestedLoop(JoinLeft, right, left)
		return a, b
	}

	rightUsed := make([]bool, len(right))
	for i := range left {
		found := false
		for j := range right {
			if reflect.DeepEqual(left[i], right[j]) {
				a, b = append(a, i), append(b, j)
				found, rightUsed[j] = true, true
			}
		}
		if !found && how != JoinInner {
			a, b = append(a, i), append(b, -1)
		}
	}
	if how == JoinOuter {
		for j := range right {
			if !rightUsed[j] {
				a, b = append(a, -1), append(b, j)
			}
		}
	}
	return a, b
}

// Every join type, on one to three keys of any type, returns the rows a
// nested loop over both frames finds, in the documented order.
func TestJoin_AgreesWithNestedLoop(t *testing.T) {
	values := keyValues()
	kinds := keyKinds
	rng := rand.New(rand.NewSource(1))

	rowNumbers := func(n int) []int64 {
		out := make([]int64, n)
		for i := range out {
			out[i] = int64(i)
		}
		return out
	}
	readBack := func(s series.Series) []int {
		out := make([]int, s.Len())
		for i := range out {
			out[i] = -1
			if !s.IsNull(i) {
				out[i] = int(s.Get(i).(int64))
			}
		}
		return out
	}

	for round := 0; round < 600; round++ {
		ctx := enchanter.NewContext()
		nKeys := 1 + rng.Intn(3)
		nLeft, nRight := 1+rng.Intn(12), 1+rng.Intn(12)
		leftKeys, rightKeys := make([][]int, nLeft), make([][]int, nRight)
		left, right := NewDataFrame(ctx), NewDataFrame(ctx)
		on := make([]string, nKeys)
		desc := ""

		for k := range on {
			on[k] = fmt.Sprintf("k%d", k)
			kind := kinds[rng.Intn(len(kinds))]
			desc += kind + " "
			column := func(rows [][]int) series.Series {
				cells := make([]int, len(rows))
				for i := range rows {
					cells[i] = rng.Intn(len(values[kind])+1) - 1
					rows[i] = append(rows[i], cells[i])
				}
				return keyColumn(kind, values[kind], cells, ctx)
			}
			left = left.AddSeries(on[k], column(leftKeys))
			right = right.AddSeries(on[k], column(rightKeys))
		}
		left = left.AddSeriesFromInt64s("a", rowNumbers(nLeft), nil, false)
		right = right.AddSeriesFromInt64s("b", rowNumbers(nRight), nil, false)

		for _, how := range []JoinType{JoinInner, JoinLeft, JoinRight, JoinOuter} {
			res := left.Join(how, right, on...)
			if res.Err() != nil {
				t.Fatalf("keys %s, join type %d: %v", desc, how, res.Err())
			}
			wantA, wantB := joinByNestedLoop(how, leftKeys, rightKeys)
			gotA, gotB := readBack(res.Col("a")), readBack(res.Col("b"))
			if len(wantA) != len(gotA) || len(wantA) > 0 && (!reflect.DeepEqual(wantA, gotA) || !reflect.DeepEqual(wantB, gotB)) {
				t.Fatalf("keys %s, join type %d\nleft  %v\nright %v\nexpected left rows %v, right rows %v\ngot      left rows %v, right rows %v",
					desc, how, leftKeys, rightKeys, wantA, wantB, gotA, gotB)
			}

			// The key columns show the key of the row they came from.
			for k, name := range on {
				key := res.Col(name)
				for i := range wantA {
					src, row := left.Col(name), wantA[i]
					if row == -1 {
						src, row = right.Col(name), wantB[i]
					}
					if key.IsNull(i) != src.IsNull(row) || !key.IsNull(i) && key.Get(i) != src.Get(row) {
						t.Fatalf("keys %s, join type %d: key %d of output row %d is %v, expected %v",
							desc, how, k, i, key.Get(i), src.Get(row))
					}
				}
			}
		}
	}
}

// Float keys follow the value: 0 and -0 are the same number, and a NaN
// matches a NaN, with one key column as with two.
func TestJoin_FloatKeys(t *testing.T) {
	ctx := enchanter.NewContext()
	otherNaN := math.Float64frombits(math.Float64bits(math.NaN()) ^ 1)
	left := NewDataFrame(ctx).
		AddSeriesFromFloat64s("x", []float64{0, math.NaN(), 2}, nil, false).
		AddSeriesFromInt64s("y", []int64{1, 1, 1}, nil, false).
		AddSeriesFromStrings("l", []string{"zero", "nan", "two"}, nil, false)
	right := NewDataFrame(ctx).
		AddSeriesFromFloat64s("x", []float64{otherNaN, math.Copysign(0, -1)}, nil, false).
		AddSeriesFromInt64s("y", []int64{1, 1}, nil, false).
		AddSeriesFromStrings("r", []string{"nan", "zero"}, nil, false)

	for _, on := range [][]string{{"x"}, {"x", "y"}} {
		res := left.Join(JoinInner, right, on...)
		if res.Err() != nil {
			t.Fatal(res.Err())
		}
		want := []string{"zero", "nan"}
		if got := res.Col("l").DataAsString(); !reflect.DeepEqual(got, want) {
			t.Errorf("join on %v: expected left rows %v, got %v", on, want, got)
		}
		if got := res.Col("r").DataAsString(); !reflect.DeepEqual(got, want) {
			t.Errorf("join on %v: expected right rows %v, got %v", on, want, got)
		}
	}
}

// A key column of type NA holds only nulls, and nulls match nulls.
func TestJoin_NAKeyColumn(t *testing.T) {
	ctx := enchanter.NewContext()
	left := NewDataFrame(ctx).
		AddSeries("k", series.NewSeriesNA(2, ctx)).
		AddSeriesFromStrings("l", []string{"a", "b"}, nil, false)
	right := NewDataFrame(ctx).
		AddSeries("k", series.NewSeriesNA(1, ctx)).
		AddSeriesFromStrings("r", []string{"x"}, nil, false)

	res := left.Join(JoinInner, right, "k")
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	if want, got := []string{"a", "b"}, res.Col("l").DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("left rows: expected %v, got %v", want, got)
	}
	if want, got := []string{"x", "x"}, res.Col("r").DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("right rows: expected %v, got %v", want, got)
	}
}

// Many distinct values in both keys. The row pair number is a product of the
// two counts: in 32 bits it wraps around, and row 65536 would match row 0.
func TestJoin_ManyDistinctKeys(t *testing.T) {
	ctx := enchanter.NewContext()
	const n = 1<<16 + 1
	x, y := make([]int64, n), make([]int64, n)
	for i := range x {
		x[i] = int64(i)
		y[i] = int64(i % (1 << 16))
	}
	left := NewDataFrame(ctx).
		AddSeriesFromInt64s("x", x, nil, false).
		AddSeriesFromInt64s("y", y, nil, false)
	right := NewDataFrame(ctx).
		AddSeriesFromInt64s("x", []int64{0}, nil, false).
		AddSeriesFromInt64s("y", []int64{0}, nil, false)

	res := left.Join(JoinInner, right, "x", "y")
	if res.Err() != nil {
		t.Fatal(res.Err())
	}
	if want, got := [][]string{{"0", "0"}}, res.Records(false); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}
