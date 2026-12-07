package series

import (
	"fmt"
	"testing"
)

// Every comparison of two series gives the comparison of their values. This
// holds for every type, also when one side has a single value, and for numbers
// of different types.
func Test_Comparisons(t *testing.T) {
	compare := map[string]func(a, b int) bool{
		"Eq": func(a, b int) bool { return a == b },
		"Ne": func(a, b int) bool { return a != b },
		"Lt": func(a, b int) bool { return a < b },
		"Le": func(a, b int) bool { return a <= b },
		"Gt": func(a, b int) bool { return a > b },
		"Ge": func(a, b int) bool { return a >= b },
	}
	kinds := appendKinds()

	// All pairs of the numbers 0 to 3.
	left, right := []int{}, []int{}
	for a := 0; a <= 3; a++ {
		for b := 0; b <= 3; b++ {
			left, right = append(left, a), append(right, b)
		}
	}

	check := func(nameA, nameB, method string) {
		value := func(v int) int { return v }
		if nameA == "Bools" { // made from odd and even numbers
			value = func(v int) int { return v % 2 }
		}
		one := func(a, b []int) bool {
			res := callBinary(kinds[nameA].series(a, nil), method, kinds[nameB].series(b, nil))
			if res.Err() != nil {
				t.Errorf("%s.%s(%s): %v", nameA, method, nameB, res.Err())
				return false
			}
			want := make([]bool, max(len(a), len(b)))
			for i := range want {
				want[i] = compare[method](value(a[i%len(a)]), value(b[i%len(b)]))
			}
			if got := res.Data(); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%s.%s(%s)\nleft     %v\nright    %v\nexpected %v\ngot      %v", nameA, method, nameB, a, b, want, got)
				return false
			}
			return true
		}

		if !one(left, right) {
			return
		}
		for i := range left {
			if !one(left[i:i+1], right) || !one(left, right[i:i+1]) || !one(left[i:i+1], right[i:i+1]) {
				return
			}
		}
	}

	for method := range compare {
		for name := range kinds {
			if name != "Bools" || method == "Eq" || method == "Ne" { // bools have no order
				check(name, name, method)
			}
		}
		for _, nameA := range []string{"Ints", "Int64s", "Float64s"} {
			for _, nameB := range []string{"Ints", "Int64s", "Float64s"} {
				check(nameA, nameB, method)
			}
		}
	}
}
