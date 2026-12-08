package formatter

import (
	"math"
	"strings"
	"testing"

	"github.com/caerbannogwhite/enchanter"
)

// A single pushed string used to panic in Compute: the 80th-percentile
// index came out at -1.
func Test_StringFormatter_SingleValue(t *testing.T) {
	f := NewStringFormatter()
	f.Push("only")
	f.Compute()
	if f.GetMaxWidth() != 4 {
		t.Errorf("width: expected 4, got %d", f.GetMaxWidth())
	}
}

// No pushed values must not panic either.
func Test_StringFormatter_NoValues(t *testing.T) {
	f := NewStringFormatter()
	f.Compute()
	if f.GetMaxWidth() != 0 {
		t.Errorf("width: expected 0, got %d", f.GetMaxWidth())
	}
}

// A null has the NA text, whatever its value is, and so has a value that is no number. The
// text is as wide as the column.
func Test_NumericFormatter_Nulls(t *testing.T) {
	f := NewNumericFormatter().SetNaText("null")
	for _, val := range []any{1, int64(1), 1.5, math.Inf(1), math.Inf(-1), math.NaN(), nil} {
		if got := f.Format(6, val, true); got != "  null" {
			t.Errorf("%v: expected %q, got %q", val, "  null", got)
		}
	}
	for _, val := range []any{nil, "x", math.NaN()} {
		if got := f.Format(6, val, false); got != "  null" {
			t.Errorf("%v: expected %q, got %q", val, "  null", got)
		}
	}
}

// A null element must be padded to the requested width like any value,
// otherwise the table row comes out shorter than its column.
// The width is the number of characters. A NaN and infinity counted the bytes of their text.
func Test_NumericFormatter_WidthOfTexts(t *testing.T) {
	for _, c := range []struct {
		values []any
		want   int
	}{
		{[]any{math.NaN()}, 1},
		{[]any{nil}, 1},
		{[]any{math.Inf(1)}, 1},
		{[]any{math.Inf(-1)}, 2},
		{[]any{1.5, math.NaN(), math.Inf(-1)}, 5}, // 1.500
	} {
		f := NewNumericFormatter().SetNaText("—").SetInfText("∞")
		for _, value := range c.values {
			f.Push(value)
		}
		f.Compute()
		if got := f.GetMaxWidth(); got != c.want {
			t.Errorf("%v: expected the width %d, got %d", c.values, c.want, got)
		}
	}
}

func Test_StringFormatter_NaPadded(t *testing.T) {
	f := NewStringFormatter()
	want := enchanter.NA_TEXT + strings.Repeat(" ", 8-len(enchanter.NA_TEXT))
	if out := f.Format(8, "x", true); out != want {
		t.Errorf("NA cell: expected %q, got %q", want, out)
	}
	// A non-string value renders as a null too.
	if out := f.Format(8, nil, false); out != want {
		t.Errorf("non-string cell: expected %q, got %q", want, out)
	}
}
