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
