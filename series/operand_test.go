package series

import (
	"slices"
	"strings"
	"testing"
)

// When the argument of an operation is an error, the result has its reason. Most operations
// compared the contexts first, and an error has none. So a wrong column name on the right
// side of a condition gave an error about two contexts, and so did an int32.
func Test_Operations_KeepTheErrorOfTheArgument(t *testing.T) {
	for name, newSource := range newSources() {
		for _, method := range append(slices.Clone(binaryMethods()), "Append", "Filter") {
			for reason, arg := range map[string]any{"column not found": Errors{"column not found"}, "int32": int32(2)} {
				got, ok := callBinary(newSource(), method, arg).(Errors)
				if !ok || !strings.Contains(got.msg, reason) {
					t.Errorf("%s.%s(%v): expected an error with %q, got %v", name, method, arg, reason, got)
				}
			}
		}
	}
}

// The result of an operation is not grouped when its argument is. Coalesce on a series
// with nulls only returned the groups of its argument.
func Test_Operations_WithAGroupedArgument(t *testing.T) {
	for name, newSource := range newSources() {
		for argName, newArg := range newSources() {
			for _, method := range binaryMethods() {
				for _, arg := range []Series{newArg(), newArg().TakeIndices([]int{0})} {
					want := visible(callBinary(newSource(), method, arg))
					got := callBinary(newSource(), method, arg.Group())
					if got.IsGrouped() || visible(got) != want {
						t.Errorf("%s.%s(%s of %d elements): expected %s, not grouped, got %s, grouped: %v",
							name, method, argName, arg.Len(), want, visible(got), got.IsGrouped())
					}
				}
			}
		}
	}
}
