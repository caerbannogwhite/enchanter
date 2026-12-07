package series

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/meta"
)

// The rules for storage, as documented on the Series interface.
var (
	// These methods change the series they are called on.
	inPlaceMethods = []string{"Set", "SetNullMask"}

	// The result of these methods shares the elements with the source.
	viewMethods = []string{"Group", "GroupBy", "UnGroup", "MakeNullable", "MakeNonNullable", "SetTimeFormat"}
)

// newSources returns, for every type, functions that build a series of four
// elements: one without nulls and one with a null.
func newSources() map[string]func() Series {
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	sources := map[string]func() Series{"NAs": func() Series { return NewSeriesNA(4, ctx) }}
	for name, nulls := range map[string][]bool{"": nil, ", nullable": {false, true, false, false}} {
		sources["Bools"+name] = func() Series { return NewSeriesBool([]bool{true, true, false, true}, nulls, true, ctx) }
		sources["Ints"+name] = func() Series { return NewSeriesInt([]int{3, 1, 4, 2}, nulls, true, ctx) }
		sources["Int64s"+name] = func() Series { return NewSeriesInt64([]int64{3, 1, 4, 2}, nulls, true, ctx) }
		sources["Float64s"+name] = func() Series { return NewSeriesFloat64([]float64{3, 1, 4, 2}, nulls, true, ctx) }
		sources["Strings"+name] = func() Series { return NewSeriesString([]string{" aB ", "2020", "x", "1"}, nulls, true, ctx) }
		sources["Times"+name] = func() Series {
			return NewSeriesTime([]time.Time{t0.Add(3), t0.Add(1), t0.Add(4), t0.Add(2)}, nulls, true, ctx)
		}
		sources["Durations"+name] = func() Series { return NewSeriesDuration([]time.Duration{3, 1, 4, 2}, nulls, true, ctx) }
	}
	return sources
}

// methodArgs returns the argument lists to call a method with. The series s
// has the type of the receiver.
func methodArgs(method string, s Series) (args [][]any, ok bool) {
	operand := s.Copy()
	if _, isNA := s.(NAs); isNA {
		operand = NewSeriesInt64([]int64{3, 1, 4, 2}, nil, true, ctx)
	}

	switch method {
	case "Copy", "Group", "MakeNonNullable", "MakeNullable", "Neg", "Not", "Sort", "SortRev",
		"ToLower", "ToUpper", "TrimSpace", "UnGroup":
		return [][]any{{}}, true

	case "Add", "And", "Coalesce", "Div", "Eq", "Exp", "Ge", "Gt", "Le", "Lt", "Mod", "Mul", "Ne", "Or", "Sub":
		return [][]any{{operand}, {operand.TakeIndices([]int{0})}, {operand.Data()}, {NewSeriesNA(4, ctx)}}, true

	case "Append":
		return [][]any{{operand}, {operand.Get(0)}, {operand.Data()}, {NewSeriesNA(2, ctx)}, {operand.Slice(0, 0)}}, true

	case "Cast":
		for _, t := range []meta.BaseType{meta.BoolType, meta.IntType, meta.Int64Type, meta.Float64Type,
			meta.StringType, meta.TimeType, meta.DurationType} {
			args = append(args, []any{t})
		}
		return args, true

	case "Filter":
		all := []bool{true, true, true, true}
		return [][]any{{all}, {NewSeriesBool(all, nil, true, ctx)}, {[]int{0, 1, 2, 3}}}, true

	case "GroupBy":
		return [][]any{{NewSeriesInt64([]int64{1, 1, 2, 2}, nil, true, ctx).Group().Partition()}}, true

	case "Map":
		for _, v := range []any{true, 1, int64(1), 1.5, "a", time.Time{}, time.Duration(1)} {
			args = append(args, []any{func(any) any { return v }})
		}
		return args, true

	case "MapNull":
		for _, v := range []any{true, 1, int64(1), 1.5, "a", time.Time{}, time.Duration(1)} {
			args = append(args, []any{func(_ any, isNull bool) (any, bool) { return v, isNull }})
		}
		return args, true

	case "ParseTime", "SetTimeFormat":
		return [][]any{{"2006"}}, true
	case "Replace":
		return [][]any{{"a", "b", -1}}, true
	case "Slice":
		return [][]any{{0, 4}, {1, 3}}, true
	case "TakeIndices":
		return [][]any{{[]int{0, 1, 2, 3}}}, true
	case "Trim":
		return [][]any{{" "}}, true
	}
	return nil, false
}

// contents describes everything a series holds, including the values under
// the nulls and every byte of the null mask.
func contents(v any) string {
	s, ok := v.(Series)
	if !ok {
		return fmt.Sprint(v)
	}
	mask := []uint8{}
	if m, ok := s.(interface{ PackedNullMask() []uint8 }); ok {
		mask = m.PackedNullMask()
	}
	return fmt.Sprintf("%s %v, mask %08b, nullable %v, sort order %v, grouped %v",
		s.Type(), s.Data(), mask, s.IsNullable(), s.SortOrder(), s.IsGrouped())
}

// overwrite changes every element of a series and every bit of its null mask,
// in the storage.
func overwrite(s Series) {
	flip := func(mask []uint8) {
		for i := range mask {
			mask[i] ^= 0xFF
		}
	}
	switch s := s.(type) {
	case Bools:
		for i := range s.data {
			s.data[i] = !s.data[i]
		}
		flip(s.nullMask)
	case Ints:
		for i := range s.data {
			s.data[i] += 1000
		}
		flip(s.nullMask)
	case Int64s:
		for i := range s.data {
			s.data[i] += 1000
		}
		flip(s.nullMask)
	case Float64s:
		for i := range s.data {
			s.data[i] += 1000
		}
		flip(s.nullMask)
	case Strings:
		for i := range s.data {
			s.data[i] = ctx.StringPool.Put("overwritten")
		}
		flip(s.nullMask)
	case Times:
		for i := range s.data {
			s.data[i] = s.data[i].Add(1000)
		}
		flip(s.nullMask)
	case Durations:
		for i := range s.data {
			s.data[i] += 1000
		}
		flip(s.nullMask)
	}
}

// methodCall is a method of a series with arguments to call it with.
type methodCall struct {
	name   string // the type, the method and the types of the arguments
	method string
	s      Series
	args   []any
}

func (c methodCall) run() Series {
	in := []reflect.Value{}
	for _, arg := range c.args {
		in = append(in, reflect.ValueOf(arg))
	}
	return reflect.ValueOf(c.s).MethodByName(c.method).Call(in)[0].Interface().(Series)
}

// methodCalls returns calls of every method that returns a series, for every
// type. Each call has a series of its own.
//
// It finds the methods by itself and fails for a method it has no arguments
// for, so the tests that use it also cover the methods added later.
func methodCalls(t *testing.T) []methodCall {
	seriesType := reflect.TypeOf((*Series)(nil)).Elem()
	calls := []methodCall{}

	for typeName, newSource := range newSources() {
		typ := reflect.TypeOf(newSource())
		for m := 0; m < typ.NumMethod(); m++ {
			method := typ.Method(m)
			if method.Type.NumOut() != 1 || method.Type.Out(0) != seriesType || slices.Contains(inPlaceMethods, method.Name) {
				continue
			}
			argLists, ok := methodArgs(method.Name, newSource())
			if !ok {
				t.Errorf("%s.%s: add arguments for this method to methodArgs", typeName, method.Name)
				continue
			}
			for _, args := range argLists {
				name := typeName + "." + method.Name
				for _, arg := range args {
					name += fmt.Sprintf(" %T", arg)
				}
				calls = append(calls, methodCall{name, method.Name, newSource(), args})
			}
		}
	}
	return calls
}

// No method that returns a series changes the series it is called on or its
// arguments, and nothing done to the result later shows in them. The methods
// in inPlaceMethods and viewMethods are the documented exceptions.
func Test_Methods_LeaveTheirSourceAlone(t *testing.T) {
	for _, c := range methodCalls(t) {
		before := []string{contents(c.s)}
		for _, arg := range c.args {
			before = append(before, contents(arg))
		}
		unchanged := func(when string) bool {
			if after := contents(c.s); after != before[0] {
				t.Errorf("%s: the source changed %s\nbefore %s\nafter  %s", c.name, when, before[0], after)
				return false
			}
			for i, arg := range c.args {
				if after := contents(arg); after != before[i+1] {
					t.Errorf("%s: the argument changed %s\nbefore %s\nafter  %s", c.name, when, before[i+1], after)
					return false
				}
			}
			return true
		}

		res := c.run()
		if unchanged("in the call") && !slices.Contains(viewMethods, c.method) {
			overwrite(res)
			unchanged("when the result was written to")
		}
	}
}

// The result of a method has the context of its source. Without it, the next
// operation on the result fails.
func Test_Methods_KeepTheContext(t *testing.T) {
	for _, c := range methodCalls(t) {
		if res := c.run(); res.Err() == nil && res.Context() != ctx {
			t.Errorf("%s: the result has the context %p, expected %p", c.name, res.Context(), ctx)
		}
	}
}

// Several goroutines can use the same series at the same time, as long as none
// of them changes it in place. The race detector finds a write to something
// they share, even when the results are right.
func Test_Methods_ManyGoroutines(t *testing.T) {
	together := func(f func()) {
		var wg sync.WaitGroup
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f()
			}()
		}
		wg.Wait()
	}

	for _, c := range methodCalls(t) {
		want := contents(c.run())
		together(func() {
			if got := contents(c.run()); got != want {
				t.Errorf("%s: expected %s, got %s", c.name, want, got)
			}
		})
	}

	// The methods without arguments that do not return a series.
	for _, newSource := range newSources() {
		v := reflect.ValueOf(newSource().Group())
		together(func() {
			for m := 0; m < v.NumMethod(); m++ {
				if v.Method(m).Type().NumIn() == 0 {
					v.Method(m).Call(nil)
				}
			}
		})
	}
}

// The slices a series returns have no room behind their last element. A caller
// who appends to one gets a copy. With room behind it, the new element would
// overwrite the one of another series that was extended from the same source.
func Test_Slices_HaveNoRoomBehindThem(t *testing.T) {
	for name, kind := range appendKinds() {
		typ := reflect.TypeOf(kind.empty())
		slices := 0
		for m := 0; m < typ.NumMethod(); m++ {
			if typ.Method(m).Type.NumIn() != 1 || typ.Method(m).Type.NumOut() != 1 {
				continue // it has arguments, next to the series itself
			}
			for n := 1; n <= 20; n++ {
				base := kind.empty()
				for i := 0; i < n; i++ {
					base = base.Append(kind.nullable(i, i%3 == 0))
				}
				grown := base.Append(kind.nullable(7, true))
				before := contents(grown)

				slice := reflect.ValueOf(base).Method(m).Call(nil)[0]
				if slice.Kind() == reflect.Interface {
					slice = slice.Elem() // Data returns an any
				}
				if slice.Kind() != reflect.Slice {
					break
				}
				slices++
				reflect.Append(slice, slice.Index(0))
				if after := contents(grown); after != before {
					t.Errorf("%s.%s, %d elements: appending to the slice changed another series\nbefore %s\nafter  %s",
						name, typ.Method(m).Name, n, before, after)
					break
				}
			}
		}
		if slices == 0 {
			t.Errorf("%s: found no method that returns a slice", name)
		}
	}
}
