package series

import (
	"fmt"
	"reflect"
	"testing"
)

// visible describes what a series shows: its elements and its nulls.
func visible(s Series) string {
	if s.Err() != nil {
		return "error: " + s.Err().Error()
	}
	return fmt.Sprintf("%v, null mask %v, %d nulls, HasNull %v", s.DataAsString(), s.NullMask(), s.NullCount(), s.HasNull())
}

// binaryMethods returns the names of the methods that combine two series.
func binaryMethods() []string {
	return []string{"Add", "And", "Coalesce", "Div", "Eq", "Exp", "Ge", "Gt", "Le", "Lt", "Mod", "Mul", "Ne", "Or", "Sub"}
}

func callBinary(s Series, method string, other any) Series {
	return reflect.ValueOf(s).MethodByName(method).Call([]reflect.Value{reflect.ValueOf(other)})[0].Interface().(Series)
}

// NullCount and HasNull agree with the elements after every operation, for
// every length and also when one operand is a single null. Such an operation
// used to report 8 nulls in 3 elements.
func Test_NullCount_AfterBinaryOperations(t *testing.T) {
	for name, kind := range appendKinds() {
		for n := 1; n <= 17; n++ {
			v, nulls := make([]int, n), make([]bool, n)
			for i := range v {
				v[i], nulls[i] = i+1, i%3 == 1
			}
			operands := map[string]Series{
				"no nulls":                 kind.series(v, nil),
				"nullable":                 kind.series(v, nulls),
				"one element":              kind.series(v[:1], nil),
				"one element, nullable":    kind.series(v[:1], []bool{false}),
				"one element, and is null": kind.series(v[:1], []bool{true}),
			}
			for _, method := range binaryMethods() {
				for nameA, a := range operands {
					for nameB, b := range operands {
						res := callBinary(a, method, b)
						want := 0
						for i := 0; i < res.Len(); i++ {
							if res.IsNull(i) {
								want++
							}
						}
						if got := res.NullCount(); got != want || res.HasNull() != (want > 0) {
							t.Fatalf("%s (%s).%s(%s): %d elements, expected %d nulls, got %d, HasNull %v",
								name, nameA, method, nameB, res.Len(), want, got, res.HasNull())
						}
					}
				}
			}
		}
	}
}

// Making an appended element null does not show in the series it was appended
// to. The two can share the last byte of the null mask.
func Test_SetNull_OnAnAppendedElement(t *testing.T) {
	setters := map[string]func(s Series, i int){
		"Set": func(s Series, i int) { s.Set(i, nil) },
		"SetNullMask": func(s Series, i int) {
			mask := s.NullMask()
			mask[i] = true
			s.SetNullMask(mask)
		},
	}

	for name, kind := range appendKinds() {
		vectors := []Series{
			kind.series([]int{1, 2, 3}, nil),
			kind.series([]int{1, 2, 3}, []bool{false, true, false}),
			NewSeriesNA(3, ctx),
		}
		for how, setNull := range setters {
			for n := 1; n <= 9; n++ {
				for _, lastIsNull := range []bool{false, true} {
					base := kind.series(make([]int, n-1), make([]bool, n-1)).Append(kind.nullable(7, lastIsNull))
					clean := base.Copy()
					grown := base.Append(kind.value(8))
					setNull(grown, n)
					if !grown.IsNull(n) {
						t.Fatalf("%s, %s: element %d is not null", name, how, n)
					}

					if want, got := visible(clean), visible(base); got != want {
						t.Fatalf("%s, %s on element %d: the source changed\nexpected %s\ngot      %s", name, how, n, want, got)
					}
					if n > 1 {
						continue
					}
					// A series of one element counts as a single value in operations.
					for _, method := range binaryMethods() {
						for _, v := range append(vectors, clean) {
							if want, got := visible(callBinary(v, method, clean)), visible(callBinary(v, method, base)); got != want {
								t.Fatalf("%s, %s, then %s with the source as the argument\nexpected %s\ngot      %s", name, how, method, want, got)
							}
							if want, got := visible(callBinary(clean, method, v)), visible(callBinary(base, method, v)); got != want {
								t.Fatalf("%s, %s, then %s on the source\nexpected %s\ngot      %s", name, how, method, want, got)
							}
						}
					}
				}
			}
		}
	}
}

// The text of a null is the NA text, whatever is stored under it. An operation
// on texts leaves a text under the nulls of its result, and SetNullMask leaves
// the old value.
func Test_Null_TextIsTheNAText(t *testing.T) {
	first := NewSeriesString([]string{"Ann", "x", "Cat"}, []bool{false, true, false}, true, ctx)
	last := NewSeriesString([]string{"Lee", "Ray", "x"}, []bool{false, false, true}, true, ctx)
	full := first.Add(" ").Add(last).(Strings)
	want := []string{"Ann Lee", NA_TEXT, NA_TEXT}
	for name, got := range map[string][]string{
		"GetAsString":  {full.GetAsString(0), full.GetAsString(1), full.GetAsString(2)},
		"DataAsString": full.DataAsString(),
		"Strings":      full.Strings(),
	} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Strings.%s after Add: expected %q, got %q", name, want, got)
		}
	}

	for name, kind := range appendKinds() {
		s := kind.series([]int{1, 2, 3}, nil).SetNullMask([]bool{false, true, false})
		if got := s.GetAsString(1); got != NA_TEXT {
			t.Errorf("%s.GetAsString: expected %q for a null, got %q", name, NA_TEXT, got)
		}
		if got := s.DataAsString()[1]; got != NA_TEXT {
			t.Errorf("%s.DataAsString: expected %q for a null, got %q", name, NA_TEXT, got)
		}
	}
}

// A mask with more elements than the series is an error. It used to be a crash,
// or it changed the nulls of a series that was made with Append: the two series
// can share a byte of the mask.
func Test_SetNullMask_TooLong(t *testing.T) {
	for name, kind := range appendKinds() {
		for _, nulls := range [][]bool{nil, {false, false, false}} {
			s := kind.series([]int{1, 2, 3}, nulls)
			longer := s.Append(kind.value(4))
			for _, mask := range [][]bool{{true, true, true, true}, make([]bool, 9)} {
				if got := s.SetNullMask(mask); got.Err() == nil {
					t.Errorf("%s: expected an error for a mask of %d elements, got %v", name, len(mask), got.DataAsString())
				}
			}
			if s.HasNull() || longer.HasNull() {
				t.Errorf("%s: a mask that is too long changed the nulls: %v, %v", name, s.NullMask(), longer.NullMask())
			}
		}
	}

	if got := NewSeriesNA(3, ctx).SetNullMask(make([]bool, 4)); got.Err() == nil {
		t.Errorf("NAs: expected an error for a mask of 4 elements, got %v", got.DataAsString())
	}
	if got := NewSeriesNA(3, ctx).SetNullMask(make([]bool, 3)); got.Err() != nil || got.NullCount() != 3 {
		t.Errorf("NAs: expected 3 nulls after a mask of 3 elements, got %v", got)
	}
}
