package series

import (
	"reflect"
	"testing"

	"github.com/caerbannogwhite/enchanter"
)

// A null mask that is shorter than the data stands for elements that are not
// null. The constructors used to fill it up, and wrote into the array of the
// caller when the slice had room behind it.
func Test_Constructors_LeaveTheMaskAlone(t *testing.T) {
	for name, kind := range appendKinds() {
		nulls := []bool{false, true, true, true}
		s := kind.series([]int{1, 2, 3, 4}, nulls[:2])
		if want := []bool{false, true, true, true}; !reflect.DeepEqual(nulls, want) {
			t.Errorf("%s: the mask of the caller changed to %v", name, nulls)
		}
		if want, got := []bool{false, true, false, false}, s.NullMask(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: expected the mask %v, got %v", name, want, got)
		}
	}

	a, b := "a", "b"
	nulls := []bool{false, true}
	NewSeriesStringFromPtrs([]*string{ctx.StringPool.Put(a), ctx.StringPool.Put(b)}, nulls[:1], false, ctx)
	if !nulls[1] {
		t.Error("NewSeriesStringFromPtrs: the mask of the caller changed")
	}
}

// With makeCopy, a series of texts does not depend on the pointers it was made
// from. They can come from anywhere, and a null needs none.
func Test_NewSeriesStringFromPtrs_MakeCopy(t *testing.T) {
	texts := []string{"x", "y", "x", "z"}
	ptrs := []*string{&texts[0], &texts[1], &texts[2], nil}
	s := NewSeriesStringFromPtrs(ptrs, []bool{false, false, false, true}, true, ctx)

	ptrs[0] = &texts[1]
	texts[2] = "changed"
	if want, got := []string{"x", "y", "x", NA_TEXT}, s.DataAsString(); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
	if want, got := [][]int{{0, 2}, {1}, {3}}, groupRows(s.Group()); !reflect.DeepEqual(got, want) {
		t.Errorf("expected the groups %v, got %v", want, got)
	}
	if got := s.Add("!"); got.Err() != nil || got.NullCount() != 1 {
		t.Errorf("expected one null, got %v, error %v", got.DataAsString(), got.Err())
	}
}

// NewSeries uses the null mask for a single value too.
func Test_NewSeries_NullMaskOfASingleValue(t *testing.T) {
	for name, kind := range appendKinds() {
		for _, null := range []bool{false, true} {
			s := NewSeries(kind.value(7), []bool{null}, false, false, ctx)
			if s.Err() != nil || s.Len() != 1 || s.IsNull(0) != null || !s.IsNullable() {
				t.Errorf("%s, null %v: got %v, null %v, nullable %v, error %v", name, null, s.DataAsString(), s.IsNull(0), s.IsNullable(), s.Err())
			}
		}
		if s := NewSeries(kind.value(7), nil, false, false, ctx); s.IsNullable() {
			t.Errorf("%s: without a mask the series must not be nullable", name)
		}
	}
}

// A series can be cast to the type it has.
func Test_Cast_ToTheSameType(t *testing.T) {
	for name, newSource := range newSources() {
		s := newSource()
		if got := s.Cast(s.Type()); contents(got) != contents(s) {
			t.Errorf("%s: expected %s, got %s, error %v", name, contents(s), contents(got), got.Err())
		}
	}
	if got := NewSeriesDuration(nil, nil, false, enchanter.NewContext()); got.Cast(got.Type()).Len() != 0 {
		t.Error("Durations without elements: expected no elements")
	}
}
