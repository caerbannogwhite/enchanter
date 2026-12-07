package series

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// appendKind builds the values of one series type from ints, so that one test
// covers all the types.
type appendKind struct {
	empty     func() Series
	value     func(v int) any                 // a single element
	values    func(v []int) any               // a slice of elements
	nullable  func(v int, null bool) any      // a nullable element
	nullables func(v []int, nulls []bool) any // a slice of nullable elements
	series    func(v []int, nulls []bool) Series
}

func convert[T any](v []int, f func(int) T) []T {
	out := make([]T, len(v))
	for i := range v {
		out[i] = f(v[i])
	}
	return out
}

func appendKinds() map[string]appendKind {
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	isOdd := func(v int) bool { return v%2 != 0 }
	same := func(v int) int { return v }
	toInt64 := func(v int) int64 { return int64(v) }
	toFloat := func(v int) float64 { return float64(v) }
	toString := func(v int) string { return fmt.Sprint(v) }
	toTime := func(v int) time.Time { return t0.AddDate(0, 0, v) }
	toDuration := func(v int) time.Duration { return time.Duration(v) }

	return map[string]appendKind{
		"Bools": {
			func() Series { return NewSeriesBool(nil, nil, true, ctx) },
			func(v int) any { return isOdd(v) },
			func(v []int) any { return convert(v, isOdd) },
			func(v int, null bool) any { return enchanter.NullableBool{Valid: !null, Value: isOdd(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableBool {
					i++
					return enchanter.NullableBool{Valid: !nulls[i], Value: isOdd(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesBool(convert(v, isOdd), nulls, true, ctx) },
		},
		"Ints": {
			func() Series { return NewSeriesInt(nil, nil, true, ctx) },
			func(v int) any { return v },
			func(v []int) any { return v },
			func(v int, null bool) any { return enchanter.NullableInt{Valid: !null, Value: v} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableInt {
					i++
					return enchanter.NullableInt{Valid: !nulls[i], Value: v}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesInt(convert(v, same), nulls, true, ctx) },
		},
		"Int64s": {
			func() Series { return NewSeriesInt64(nil, nil, true, ctx) },
			func(v int) any { return toInt64(v) },
			func(v []int) any { return convert(v, toInt64) },
			func(v int, null bool) any { return enchanter.NullableInt64{Valid: !null, Value: toInt64(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableInt64 {
					i++
					return enchanter.NullableInt64{Valid: !nulls[i], Value: toInt64(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesInt64(convert(v, toInt64), nulls, true, ctx) },
		},
		"Float64s": {
			func() Series { return NewSeriesFloat64(nil, nil, true, ctx) },
			func(v int) any { return toFloat(v) },
			func(v []int) any { return convert(v, toFloat) },
			func(v int, null bool) any { return enchanter.NullableFloat64{Valid: !null, Value: toFloat(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableFloat64 {
					i++
					return enchanter.NullableFloat64{Valid: !nulls[i], Value: toFloat(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesFloat64(convert(v, toFloat), nulls, true, ctx) },
		},
		"Strings": {
			func() Series { return NewSeriesString(nil, nil, true, ctx) },
			func(v int) any { return toString(v) },
			func(v []int) any { return convert(v, toString) },
			func(v int, null bool) any { return enchanter.NullableString{Valid: !null, Value: toString(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableString {
					i++
					return enchanter.NullableString{Valid: !nulls[i], Value: toString(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesString(convert(v, toString), nulls, true, ctx) },
		},
		"Times": {
			func() Series { return NewSeriesTime(nil, nil, true, ctx) },
			func(v int) any { return toTime(v) },
			func(v []int) any { return convert(v, toTime) },
			func(v int, null bool) any { return enchanter.NullableTime{Valid: !null, Value: toTime(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableTime {
					i++
					return enchanter.NullableTime{Valid: !nulls[i], Value: toTime(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesTime(convert(v, toTime), nulls, true, ctx) },
		},
		"Durations": {
			func() Series { return NewSeriesDuration(nil, nil, true, ctx) },
			func(v int) any { return toDuration(v) },
			func(v []int) any { return convert(v, toDuration) },
			func(v int, null bool) any { return enchanter.NullableDuration{Valid: !null, Value: toDuration(v)} },
			func(v []int, nulls []bool) any {
				i := -1
				return convert(v, func(v int) enchanter.NullableDuration {
					i++
					return enchanter.NullableDuration{Valid: !nulls[i], Value: toDuration(v)}
				})
			},
			func(v []int, nulls []bool) Series { return NewSeriesDuration(convert(v, toDuration), nulls, true, ctx) },
		},
	}
}

// Series are grown from each other in a random tree: any of them can be
// extended several times. In the end each one must hold its own elements.
func Test_Append_SeriesGrownFromEachOther(t *testing.T) {
	for name, kind := range appendKinds() {
		rng := rand.New(rand.NewSource(1))
		for round := 0; round < 60; round++ {
			type grown struct {
				s     Series
				want  []string // the element as text, or the NA text
				nulls int
				how   string
			}
			pool := []grown{{s: kind.empty(), how: "empty"}}

			for step := 0; step < 60; step++ {
				src := pool[rng.Intn(len(pool))]

				// Sometimes add one of the grown series, which can be src itself.
				if other := pool[rng.Intn(len(pool))]; rng.Intn(5) == 0 && len(other.want) < 50 {
					pool = append(pool, grown{
						s:     src.s.Append(other.s),
						want:  append(append([]string{}, src.want...), other.want...),
						nulls: src.nulls + other.nulls,
						how:   fmt.Sprintf("%s, (%s)", src.how, other.how),
					})
					continue
				}

				k := rng.Intn(20)
				v := make([]int, k)
				nulls := make([]bool, k)
				for i := range v {
					v[i] = rng.Intn(1000)
					nulls[i] = rng.Intn(3) == 0
				}
				one, oneNull := rng.Intn(1000), rng.Intn(3) == 0

				var arg any
				how := ""
				switch rng.Intn(7) {
				case 0:
					how, arg, v, nulls = "nil", nil, []int{0}, []bool{true}
				case 1:
					how, arg, v, nulls = "value", kind.value(one), []int{one}, []bool{false}
				case 2:
					how, arg, nulls = "slice", kind.values(v), make([]bool, k)
				case 3:
					how, arg, v, nulls = "nullable", kind.nullable(one, oneNull), []int{one}, []bool{oneNull}
				case 4:
					how, arg = "nullable slice", kind.nullables(v, nulls)
				case 5:
					how, arg = "series", kind.series(v, nulls)
				case 6:
					how, arg = "NAs", NewSeriesNA(k, ctx)
					for i := range nulls {
						nulls[i] = true
					}
				}

				res := src.s.Append(arg)
				if res.Err() != nil {
					t.Fatalf("%s: %s, then %s: %v", name, src.how, how, res.Err())
				}
				next := grown{s: res, want: append([]string{}, src.want...), nulls: src.nulls, how: fmt.Sprintf("%s, %d %s", src.how, len(v), how)}
				for i := range v {
					if nulls[i] {
						next.want = append(next.want, NA_TEXT)
						next.nulls++
					} else {
						next.want = append(next.want, kind.series(v[i:i+1], nil).GetAsString(0))
					}
				}
				pool = append(pool, next)
			}

			for _, g := range pool {
				if got := g.s.DataAsString(); len(g.want) != len(got) || len(got) > 0 && !reflect.DeepEqual(got, g.want) {
					t.Fatalf("%s: %s\nexpected %v\ngot      %v", name, g.how, g.want, got)
				}
				if got := g.s.NullCount(); got != g.nulls || g.s.HasNull() != (g.nulls > 0) {
					t.Fatalf("%s: %s: expected %d nulls, got %d, HasNull %v", name, g.how, g.nulls, got, g.s.HasNull())
				}
			}
		}
	}
}

// Appending a slice to a nullable series adds room for its null bits, also
// where a new byte starts.
func Test_Append_SliceToNullable(t *testing.T) {
	for n := 0; n <= 17; n++ {
		for k := 0; k <= 17; k++ {
			s := NewSeriesInt64(make([]int64, n), make([]bool, n), true, ctx).Append(make([]int64, k))
			for i := 0; i < n+k; i++ {
				if s.IsNull(i) {
					t.Fatalf("%d elements and %d more: element %d is null", n, k, i)
				}
			}
			if s.Len() != n+k || s.NullCount() != 0 {
				t.Fatalf("%d elements and %d more: length %d, %d nulls", n, k, s.Len(), s.NullCount())
			}
		}
	}
}

// Only the first of several calls of Append copies the series. This also holds
// when there is nothing to add: a loop that appends many chunks can have empty
// ones.
func Test_Append_NothingDoesNotCopy(t *testing.T) {
	storage := func(s Series) uintptr { return reflect.ValueOf(s).FieldByName("data").Pointer() }

	for name, kind := range appendKinds() {
		for how, nothing := range map[string]any{
			"slice":          kind.values(nil),
			"nullable slice": kind.nullables(nil, nil),
			"series":         kind.series(nil, nil),
			"NAs":            NewSeriesNA(0, ctx),
		} {
			s := kind.series([]int{1, 2, 3}, nil)
			first := s.Append(nothing)
			if storage(first) == storage(s) {
				t.Errorf("%s, empty %s: the first call did not copy", name, how)
			}
			if next := first.Append(nothing); storage(next) != storage(first) {
				t.Errorf("%s, empty %s: the second call copied", name, how)
			}

			// A value still goes behind the elements, for each of the two.
			grown := first.Append(nothing).Append(kind.value(4)).Append(nothing).Append(kind.value(5))
			other := first.Append(nothing).Append(kind.value(6))
			if want, got := kind.series([]int{1, 2, 3, 4, 5}, nil).DataAsString(), grown.DataAsString(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, empty %s: expected %v, got %v", name, how, want, got)
			}
			if want, got := kind.series([]int{1, 2, 3, 6}, nil).DataAsString(), other.DataAsString(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, empty %s: expected %v, got %v", name, how, want, got)
			}
		}
	}
}

// Goroutines that extend the same series each get their own element.
func Test_Append_FromGoroutines(t *testing.T) {
	for round := 0; round < 200; round++ {
		base := NewSeriesInt64([]int64{1, 2}, []bool{false, true}, true, ctx).Append(int64(3))
		results := make([]Series, 8)
		var wg sync.WaitGroup
		for g := range results {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if g%2 == 0 {
					results[g] = base.Append(int64(g))
				} else {
					results[g] = base.Append(nil)
				}
			}()
		}
		wg.Wait()
		for g, s := range results {
			want := []string{"1", NA_TEXT, "3", fmt.Sprint(g)}
			if g%2 != 0 {
				want[3] = NA_TEXT
			}
			if got := s.DataAsString(); !reflect.DeepEqual(got, want) {
				t.Fatalf("goroutine %d: expected %v, got %v", g, want, got)
			}
		}
		if want, got := []string{"1", NA_TEXT, "3"}, base.DataAsString(); !reflect.DeepEqual(got, want) || base.NullCount() != 1 {
			t.Fatalf("the source changed: expected %v with 1 null, got %v with %d", want, got, base.NullCount())
		}
	}
}

// Elements added to an NAs series give a series of their type, with the nulls
// in front.
func Test_Append_ToNAs(t *testing.T) {
	for name, kind := range appendKinds() {
		for n := 0; n <= 17; n++ {
			for k := 0; k <= 17; k++ {
				v := make([]int, k)
				nulls := make([]bool, k)
				for i := range v {
					v[i], nulls[i] = i, i%3 == 1
				}
				args := map[string]any{
					"slice":            kind.values(v),
					"nullable slice":   kind.nullables(v, nulls),
					"series":           kind.series(v, nulls),
					"series, no nulls": kind.series(v, nil),
				}
				if k == 1 {
					args["value"] = kind.value(0)
					args["nullable"] = kind.nullable(0, false)
					args["nullable, null"] = kind.nullable(0, true)
				}

				for how, arg := range args {
					want := make([]any, n+k) // nil for a null
					for i := range v {
						null := nulls[i] && (how == "nullable slice" || how == "series") || how == "nullable, null"
						if !null {
							want[n+i] = kind.value(v[i])
						}
					}

					res := NewSeriesNA(n, ctx).Append(arg)
					if res.Err() != nil {
						t.Fatalf("%d NAs and %d %s as %s: %v", n, k, name, how, res.Err())
					}
					got := make([]any, res.Len())
					for i := range got {
						if !res.IsNull(i) {
							got[i] = res.Get(i)
						}
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("%d NAs and %d %s as %s\nexpected %v\ngot      %v", n, k, name, how, want, got)
					}
					mask := res.(interface{ PackedNullMask() []uint8 }).PackedNullMask()
					if len(mask) != (n+k+7)/8 {
						t.Fatalf("%d NAs and %d %s as %s: expected a mask of %d bytes, got %d", n, k, name, how, (n+k+7)/8, len(mask))
					}
				}
			}
		}
	}
}

// The context has the pool of all texts, so a series without a context has no place for a text.
// This was a crash. A call that stores no text works.
func Test_TextsWithoutContext(t *testing.T) {
	toText := func(any) any { return "x" }
	toNullableText := func(_ any, null bool) (any, bool) { return "x", null }
	noTexts := NAs{}.Append(nil) // one null

	calls := map[string]func() Series{ // with a text to store
		"NAs, set":                    func() Series { return noTexts.Set(0, "x") },
		"NAs, cast":                   func() Series { return noTexts.Cast(meta.StringType) },
		"NAs, map":                    func() Series { return noTexts.MapNull(toNullableText) },
		"NAs, append an empty series": func() Series { return noTexts.Append(Strings{}) },
		"Strings, append nil":         func() Series { return Strings{}.Append(nil) },
		"Strings, append NAs":         func() Series { return Strings{}.Append(noTexts) },
	}
	emptyCalls := map[string]func() Series{
		"NAs, cast":             func() Series { return NAs{}.Cast(meta.StringType) },
		"Strings, append NAs{}": func() Series { return Strings{}.Append(NAs{}) },
	}
	for name, kind := range appendKinds() {
		if name == "Strings" {
			continue
		}
		empty := reflect.Zero(reflect.TypeOf(kind.empty())).Interface().(Series)
		one, two := empty.Append(kind.value(1)), empty.Append(kind.value(1)).Append(nil)
		calls[name+", cast"] = func() Series { return one.Cast(meta.StringType) }
		calls[name+", cast with a null"] = func() Series { return two.Cast(meta.StringType) }
		calls[name+", map"] = func() Series { return one.Map(toText) }
		calls[name+", map with a null"] = func() Series { return two.MapNull(toNullableText) }
		emptyCalls[name+", cast"] = func() Series { return empty.Cast(meta.StringType) }
	}
	text := enchanter.NullableString{Valid: true, Value: "x"}
	a := "a"
	for _, v := range []any{"x", nil, text, enchanter.NullableString{}} {
		calls[fmt.Sprintf("Strings, set %T %v", v, v)] = func() Series { return Strings{data: []*string{&a}}.Set(0, v) }
	}
	for name, s := range map[string]Series{"NAs": NAs{}, "NAs with a null": noTexts, "Strings": Strings{}} {
		for _, v := range []any{"x", []string{"x"}, text, enchanter.NullableString{}, []enchanter.NullableString{text}} {
			calls[fmt.Sprintf("%s, append %T %v", name, v, v)] = func() Series { return s.Append(v) }
		}
		if s.Len() == 0 {
			emptyCalls[name+", append no texts"] = func() Series { return s.Append([]string{}) }
			emptyCalls[name+", append no nullable texts"] = func() Series { return s.Append([]enchanter.NullableString{}) }
			emptyCalls[name+", append Strings{}"] = func() Series { return s.Append(Strings{}) }
		}
	}

	result := func(f func() Series) (s Series) {
		defer func() {
			if r := recover(); r != nil {
				s = Errors{fmt.Sprint("crash: ", r)}
			}
		}()
		return f()
	}
	for what, f := range calls {
		if s := result(f); s.Err() == nil || !strings.HasSuffix(s.Err().Error(), ": a text needs a series with a context") {
			t.Errorf("%s: expected an error about the context, got %v, %v", what, s, s.Err())
		}
	}
	for what, f := range emptyCalls {
		if s := result(f); s.Err() != nil || s.Type() != meta.StringType || s.Len() != 0 {
			t.Errorf("%s: expected no texts, got %v, %v", what, s, s.Err())
		}
	}
}

// NAs{} is the start of a series that grows from others. It has no context, so it takes the
// context of the first one. Texts were a crash, and the other types an error.
func Test_Append_ToNAsWithoutContext(t *testing.T) {
	kinds := appendKinds()
	kinds["NAs"] = appendKind{series: func(v []int, nulls []bool) Series { return NewSeriesNA(len(v), ctx) }}
	for name, kind := range kinds {
		part := kind.series([]int{1, 2}, []bool{false, true})
		for what, res := range map[string]Series{
			"NAs{}":                           NAs{}.Append(part),
			"NAs{}, twice":                    NAs{}.Append(part.Slice(0, 1)).Append(part.Slice(1, 2)),
			"NAs{} after a series without it": NAs{}.Append(NAs{}).Append(part),
		} {
			if res.Err() != nil {
				t.Errorf("%s, %s: %v", what, name, res.Err())
			} else if res.Type() != part.Type() || !reflect.DeepEqual(res.DataAsString(), part.DataAsString()) || res.Context() != ctx {
				t.Errorf("%s, %s: expected %v %v with the context, got %v %v, %v", what, name,
					part.Type(), part.DataAsString(), res.Type(), res.DataAsString(), res.Context() == ctx)
			}
		}

		empty := reflect.Zero(reflect.TypeOf(part)).Interface().(Series)
		if res := (NAs{}).Append(empty); res.Type() != part.Type() || res.Len() != 0 {
			t.Errorf("%T{} without a context: got %v", empty, res)
		}

		withNull := NAs{}.Append(nil).Append(part)
		if want := append([]string{NA_TEXT}, part.DataAsString()...); withNull.Err() != nil || !reflect.DeepEqual(withNull.DataAsString(), want) {
			t.Errorf("a null and %s: expected %v, got %v, %v", name, want, withNull.DataAsString(), withNull.Err())
		}

		// A context stays. Only nulls can come from another one.
		other := enchanter.NewContext()
		if res := NewSeriesNA(1, other).Append(part); name == "NAs" && (res.Err() != nil || res.Context() != other) || name != "NAs" && res.Err() == nil {
			t.Errorf("%s from another context: got %v, %v", name, res, res.Err())
		}
	}
}
