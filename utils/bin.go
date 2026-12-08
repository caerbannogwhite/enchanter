package utils

func BinVecInit(size int, flag bool) []uint8 {
	vec := make([]uint8, (size+7)>>3)
	if flag {
		for i := range vec {
			vec[i] = 0xFF
		}
		if size%8 != 0 {
			vec[len(vec)-1] >>= uint(8 - (size % 8))
		}
	}
	return vec
}

func BinVecFromBools(v []bool) []uint8 {
	binVec := make([]uint8, (len(v)+7)>>3)
	for i := 0; i < len(v); i++ {
		if v[i] {
			binVec[i>>3] |= 1 << uint(i%8)
		}
	}
	return binVec
}

func BinVecSet(v []uint8, i int, flag bool) {
	if flag {
		v[i>>3] |= 1 << uint(i%8)
	} else {
		v[i>>3] &= ^(1 << uint(i%8))
	}
}

func BinVecResize(v []uint8, size int) []uint8 {
	if size <= len(v)<<3 {
		return v
	}
	v2 := make([]uint8, (size+7)>>3)
	copy(v2, v)
	return v2
}

// BinVecAppend returns the first n bits of v followed by the first k bits of
// add. A nil add stands for k zeros.
//
// No byte of v changes, because another vector can share them. New bytes go
// behind v, and v is copied when its last byte has to change.
func BinVecAppend(v []uint8, n int, add []uint8, k int) []uint8 {
	if k == 0 {
		return v
	}

	// at returns byte j of add without the bits past the first k.
	at := func(j int) uint8 {
		if add == nil || j < 0 || j*8 >= k {
			return 0
		}
		if rest := k - j*8; rest < 8 {
			return add[j] & (1<<uint(rest) - 1)
		}
		return add[j]
	}

	start := n >> 3      // the first byte with new bits
	shift := uint(n % 8) // the number of old bits in it
	keep := start        // the bytes of v that can stay
	old := uint8(0)
	if shift > 0 {
		old = v[start] & (1<<shift - 1)
		if v[start] == old|at(0)<<shift {
			keep++
		}
	}
	if len(v) != keep {
		v = v[:keep:keep] // no capacity left, so append makes a copy
	}

	for i := keep; i < (n+k+7)>>3; i++ {
		b := at(i-start)<<shift | at(i-start-1)>>(8-shift)
		if i == start {
			b |= old
		}
		v = append(v, b)
	}
	return v
}

func BinVecFilterByIndices(srcVec []uint8, indices []int) []uint8 {
	dstVec := make([]uint8, (len(indices)+7)>>3)
	for dstIdx, srcIdx := range indices {
		if srcIdx%8 > dstIdx%8 {
			dstVec[dstIdx>>3] |= ((srcVec[srcIdx>>3] & (1 << uint(srcIdx%8))) >> uint(srcIdx%8-dstIdx%8))
		} else {
			dstVec[dstIdx>>3] |= ((srcVec[srcIdx>>3] & (1 << uint(srcIdx%8))) << uint(dstIdx%8-srcIdx%8))
		}
	}
	return dstVec
}

func BinVecCount(v []uint8) int {
	count := 0
	for _, x := range v {
		for x != 0 {
			count += int(x & 1)
			x >>= 1
		}
	}
	return count
}

// This function computes the bitwise OR of two scalar binary vectors.
// The result is stored in the third argument.
func BinVecOrSS(a, b, res []uint8) {
	res[0] = a[0] | b[0]
}

// This function computes the bitwise OR of a scalar and a vector binary
// vector, broadcasting the scalar. Only the first bit of the scalar counts.
// The result is stored in the third argument.
func BinVecOrSV(a, b, res []uint8) {
	if a[0]&1 == 0 {
		copy(res, b)
	} else {
		for i := range res {
			res[i] = 0xFF
		}
	}
}

// This function computes the bitwise OR of a vector and a scalar binary
// vector, broadcasting the scalar. Only the first bit of the scalar counts.
// The result is stored in the third argument.
func BinVecOrVS(a, b, res []uint8) {
	if b[0]&1 == 0 {
		copy(res, a)
	} else {
		for i := range res {
			res[i] = 0xFF
		}
	}
}

// This function computes the bitwise OR of two binary vectors.
// The result is stored in the third argument.
func BinVecOrVV(a, b, res []uint8) {
	for i := range res {
		res[i] = a[i] | b[i]
	}
}

// This function computes the bitwise AND of two scalar binary vectors.
// The result is stored in the third argument.
func BinVecAndSS(a, b, res []uint8) {
	res[0] = a[0] & b[0]
}

// This function computes the bitwise AND of a scalar and a vector binary
// vector, broadcasting the scalar. Only the first bit of the scalar counts.
// The result is stored in the third argument.
func BinVecAndSV(a, b, res []uint8) {
	if a[0]&1 == 0 {
		for i := range res {
			res[i] = 0
		}
	} else {
		copy(res, b)
	}
}

// This function computes the bitwise AND of a vector and a scalar binary
// vector, broadcasting the scalar. Only the first bit of the scalar counts.
// The result is stored in the third argument.
func BinVecAndVS(a, b, res []uint8) {
	if b[0]&1 == 0 {
		for i := range res {
			res[i] = 0
		}
	} else {
		copy(res, a)
	}
}

// This function computes the bitwise AND of two binary vectors.
// The result is stored in the third argument.
func BinVecAndVV(a, b, res []uint8) {
	for i := range res {
		res[i] = a[i] & b[i]
	}
}
