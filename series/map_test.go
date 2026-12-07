package series

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// mapSources returns a series of each type. The second of its three elements is null.
func mapSources(ctx *enchanter.Context) []Series {
	day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	nulls := []bool{false, true, false}
	return []Series{
		NewSeriesBool([]bool{true, false, true}, nulls, true, ctx),
		NewSeriesInt([]int{10, 20, 30}, nulls, true, ctx),
		NewSeriesInt64([]int64{10, 20, 30}, nulls, true, ctx),
		NewSeriesFloat64([]float64{1.5, 2.5, 3.5}, nulls, true, ctx),
		NewSeriesString([]string{"a", "b", "c"}, nulls, true, ctx),
		NewSeriesTime([]time.Time{day, day.AddDate(0, 0, 1), day.AddDate(0, 0, 2)}, nulls, true, ctx),
		NewSeriesDuration([]time.Duration{time.Hour, time.Minute, time.Second}, nulls, true, ctx),
	}
}

// mapResults has a function for each type that a mapped series can have. It returns
// another value for each number.
var mapResults = map[meta.BaseType]func(i int) any{
	meta.BoolType:     func(i int) any { return i%2 == 1 },
	meta.IntType:      func(i int) any { return i },
	meta.Int64Type:    func(i int) any { return int64(i) },
	meta.Float64Type:  func(i int) any { return float64(i) / 2 },
	meta.StringType:   func(i int) any { return fmt.Sprint("text ", i) },
	meta.TimeType:     func(i int) any { return time.Date(2020, 1, 1+i, 0, 0, 0, 0, time.UTC) },
	meta.DurationType: func(i int) any { return time.Duration(i) * time.Second },
}

// The function is called once for each element, in their order. It was called twice for
// the first one, so a running sum of 10, 20, 30 was 20, 40, 70. For the results of type
// duration, the function of a text series got a pointer.
func TestMap_CallsTheFunctionOncePerElement(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, s := range mapSources(ctx) {
		var elements []any
		for i := 0; i < s.Len(); i++ {
			elements = append(elements, s.Get(i))
		}

		for type_, result := range mapResults {
			var got []any
			mapped := s.Map(func(v any) any {
				got = append(got, v)
				return result(len(got))
			})
			if !reflect.DeepEqual(got, elements) {
				t.Errorf("%v to %v: expected calls with %v, got %v", s.Type(), type_, elements, got)
			}
			if mapped.Type() != type_ || mapped.Get(0) != result(1) || !mapped.IsNull(1) || mapped.Get(2) != result(3) || mapped.NullCount() != 1 {
				t.Errorf("%v to %v: got %v of type %v", s.Type(), type_, mapped.DataAsString(), mapped.Type())
			}

			// The second element gets a value, the third one becomes null.
			got = nil
			var nulls []bool
			mapped = s.MapNull(func(v any, isNull bool) (any, bool) {
				got, nulls = append(got, v), append(nulls, isNull)
				return result(len(got)), len(got) == 3
			})
			if !reflect.DeepEqual(got, elements) || !reflect.DeepEqual(nulls, []bool{false, true, false}) {
				t.Errorf("%v to %v with nulls: expected calls with %v, got %v and %v", s.Type(), type_, elements, got, nulls)
			}
			if mapped.Type() != type_ || mapped.Get(0) != result(1) || mapped.IsNull(1) || mapped.Get(1) != result(2) || !mapped.IsNull(2) || mapped.NullCount() != 1 {
				t.Errorf("%v to %v with nulls: got %v of type %v", s.Type(), type_, mapped.DataAsString(), mapped.Type())
			}
		}
	}
}

// Without elements there is nothing to call the function for.
func TestMap_Empty(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, s := range mapSources(ctx) {
		for _, empty := range []Series{s.Filter([]bool{false, false, false}), s.Filter([]bool{false, false, false}).MakeNonNullable()} {
			for name, mapped := range map[string]Series{
				"Map":     empty.Map(func(v any) any { t.Errorf("%v: a call with %v", s.Type(), v); return v }),
				"MapNull": empty.MapNull(func(v any, isNull bool) (any, bool) { t.Errorf("%v: a call with %v", s.Type(), v); return v, isNull }),
			} {
				if mapped.Len() != 0 || mapped.Type() != s.Type() {
					t.Errorf("%v, %s: expected no elements, got %d of type %v", s.Type(), name, mapped.Len(), mapped.Type())
				}
			}
		}
	}
}

// The first result decides the type. Another type after it, a nil and a type that no series
// has are errors. The first two were a crash.
func TestMap_ResultsThatDoNotFit(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, s := range mapSources(ctx) {
		for type_, result := range mapResults {
			for _, other := range []any{nil, int32(5), []string{"x"}, struct{}{}} {
				for _, at := range []int{1, 2, 3} {
					calls := 0
					f := func(any) any {
						if calls++; calls == at {
							return other
						}
						return result(calls)
					}
					want := fmt.Sprintf("%T", other)
					for name, mapped := range map[string]func() Series{
						"Map":     func() Series { return s.Map(f) },
						"MapNull": func() Series { return s.MapNull(func(v any, _ bool) (any, bool) { return f(v), false }) },
					} {
						calls = 0
						result := mapped()
						if other == nil && at == 2 && name == "Map" { // this element is null in s, and stays null
							if result.Type() != type_ || !result.IsNull(1) || result.NullCount() != 1 {
								t.Errorf("%v to %v: expected a null at 2, got %v of type %v", s.Type(), type_, result.DataAsString(), result.Type())
							}
							continue
						}
						if got, ok := result.(Errors); !ok || !strings.Contains(got.msg, want) || !strings.Contains(got.msg, name) {
							t.Errorf("%v to %v, %s, %v at %d: expected an error with %s, got %v", s.Type(), type_, name, other, at, want, result)
						}
					}
				}
			}
		}

		mixed := 0
		mapped := s.Map(func(any) any {
			if mixed++; mixed == 2 {
				return "x"
			}
			return 1.5
		})
		if got, ok := mapped.(Errors); !ok || !strings.Contains(got.msg, "float64") || !strings.Contains(got.msg, "string") {
			t.Errorf("%v: expected an error with float64 and string, got %v", s.Type(), mapped)
		}
	}
}

// An NA series has no values, only nulls. MapNull can give them a value. It returned the series
// as it was, without a call of the function.
func TestMap_NAs(t *testing.T) {
	s := NewSeriesNA(3, enchanter.NewContext())
	mapped := s.Map(func(v any) any { t.Errorf("Map: a call with %v", v); return 1 })
	if mapped.Type() != meta.NullType || mapped.Len() != 3 {
		t.Errorf("Map: expected 3 nulls, got %v of type %v", mapped.DataAsString(), mapped.Type())
	}

	calls := 0
	mapped = s.MapNull(func(v any, isNull bool) (any, bool) {
		if v != nil || !isNull {
			t.Errorf("MapNull: expected a call with nil and true, got %v and %v", v, isNull)
		}
		calls++
		return calls, false
	})
	if got := mapped.Data(); calls != 3 || mapped.HasNull() || !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("MapNull: expected 1, 2, 3, got %v in %d calls", mapped.DataAsString(), calls)
	}
}

// The function of MapNull can return nil for a null. It was an error for the first element
// and a crash for the others.
func TestMapNull_NilForANull(t *testing.T) {
	ctx := enchanter.NewContext()
	for _, s := range append(mapSources(ctx), NewSeriesNA(3, ctx)) {
		for type_, result := range mapResults {
			for nils := 0; nils < 8; nils++ { // the bits say which results are nil
				calls := 0
				mapped := s.MapNull(func(any, bool) (any, bool) {
					calls++
					if nils&(1<<(calls-1)) != 0 {
						return nil, true
					}
					return result(calls), false
				})
				want := type_
				if nils == 7 {
					want = meta.NullType // there is no value that has a type
				}
				if calls != 3 || mapped.Len() != 3 || mapped.Type() != want {
					t.Errorf("%v to %v, nils %03b: expected 3 elements of type %v, got %d of type %v in %d calls", s.Type(), type_, nils, want, mapped.Len(), mapped.Type(), calls)
					continue
				}
				for i := 0; i < 3; i++ {
					if isNull := nils&(1<<i) != 0; mapped.IsNull(i) != isNull || !isNull && mapped.Get(i) != result(i+1) {
						t.Errorf("%v to %v, nils %03b, element %d: got %v", s.Type(), type_, nils, i, mapped.DataAsString())
					}
				}
				if texts, ok := mapped.(Strings); ok { // there is a text under each null
					for i, text := range texts.data {
						if mapped.IsNull(i) && (text == nil || *text != enchanter.NA_TEXT) {
							t.Errorf("%v to %v, nils %03b, element %d: the null has no text", s.Type(), type_, nils, i)
						}
					}
				}
			}
		}
	}
}
