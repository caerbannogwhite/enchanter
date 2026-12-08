package utils

import "sync/atomic"

// A Tail guards the free room behind a slice when several values can hold the
// slice. Appending to two of them would write to the same place. The holders
// share one Tail, and a holder appends in place only after it has claimed the
// room. Otherwise it copies the slice first and starts a new Tail.
//
// This keeps appending in a loop fast: every step claims the room behind the
// step before. A Tail can be used from several goroutines.
type Tail struct {
	used atomic.Int64
}

// NewTail returns the Tail of an array with the first n elements in use.
func NewTail(n int) *Tail {
	t := &Tail{}
	t.used.Store(int64(n))
	return t
}

// Claim asks for the elements from n to m, where n is the length of the
// caller's slice. It succeeds for the first caller only. A nil Tail grants
// nothing.
func (t *Tail) Claim(n, m int) bool {
	return t != nil && t.used.CompareAndSwap(int64(n), int64(m))
}
