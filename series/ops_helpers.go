package series

import (
	"math/bits"

	"github.com/caerbannogwhite/enchanter/utils"
)

// ownBits returns byte i of the null mask of n elements, without the bits behind
// the last element. Those have no meaning here: a series that was extended from
// this one can share the byte, and they are the nulls of its elements.
func ownBits(mask []uint8, i, n int) uint8 {
	if rest := n - i*8; rest < 8 {
		return mask[i] & (1<<uint(rest) - 1)
	}
	return mask[i]
}

// hasNull reports whether one of the n elements is null.
func hasNull(mask []uint8, n int) bool {
	for i := range mask {
		if ownBits(mask, i, n) != 0 {
			return true
		}
	}
	return false
}

// countNulls returns how many of the n elements are null.
func countNulls(mask []uint8, n int) int {
	count := 0
	for i := range mask {
		count += bits.OnesCount8(ownBits(mask, i, n))
	}
	return count
}

// binaryNullMask builds the null mask of a binary element-wise operation and
// reports whether the result is nullable.
//
// aScalar and bScalar are compile-time facts of the generated call site — the
// code generator emits one call per length case with literal booleans — so the
// dispatch below runs once per operation, not per element. The cases reproduce
// exactly what the generator used to emit inline for each of the four
// nullability combinations:
//
//   - both operands nullable: the masks are OR-combined, broadcasting a scalar
//     operand's single bit across the result;
//   - one operand nullable: its mask is broadcast (scalar) or copied (vector)
//     into a fresh mask of the result's size;
//   - neither nullable: the mask is empty and the result is not nullable.
func binaryNullMask(aNullable bool, aMask []uint8, aScalar bool, bNullable bool, bMask []uint8, bScalar bool, size int) ([]uint8, bool) {
	switch {
	case aNullable && bNullable:
		mask := utils.BinVecInit(size, false)
		switch {
		case aScalar && bScalar:
			utils.BinVecOrSS(aMask, bMask, mask)
		case aScalar:
			utils.BinVecOrSV(aMask, bMask, mask)
		case bScalar:
			utils.BinVecOrVS(aMask, bMask, mask)
		default:
			utils.BinVecOrVV(aMask, bMask, mask)
		}
		return mask, true

	case aNullable:
		if aScalar {
			return utils.BinVecInit(size, aMask[0]&1 == 1), true
		}
		mask := utils.BinVecInit(size, false)
		copy(mask, aMask)
		return mask, true

	case bNullable:
		if bScalar {
			return utils.BinVecInit(size, bMask[0]&1 == 1), true
		}
		mask := utils.BinVecInit(size, false)
		copy(mask, bMask)
		return mask, true

	default:
		return utils.BinVecInit(0, false), false
	}
}

// copyMask returns the null mask of a result that has the nulls of its source.
// The mask cannot be shared: SetNullMask and Set change it in place.
func copyMask(mask []uint8) []uint8 {
	return append(make([]uint8, 0, len(mask)), mask...)
}

// markNull marks element i as null or as not null, in place. The mask is empty
// when the series is not nullable.
func markNull(mask []uint8, i int, null bool) {
	if null {
		mask[i>>3] |= 1 << uint(i%8)
	} else if len(mask) > 0 {
		mask[i>>3] &^= 1 << uint(i%8)
	}
}

// naOperandNullMask builds the null mask of a Coalesce whose other operand
// is NAs. Coalesce is the one operation whose result stays typed with an NA
// operand, since it exists to replace nulls: the result carries a copy of
// the typed operand's null mask — broadcast when that operand is a scalar.
// Every other binary operation with an NA operand returns NAs.
func naOperandNullMask(nullable bool, mask []uint8, scalar bool, size int) []uint8 {
	if !nullable {
		return make([]uint8, 0)
	}
	if scalar {
		return utils.BinVecInit(size, mask[0]&1 == 1)
	}
	m := utils.BinVecInit(size, false)
	copy(m, mask)
	return m
}

// coalesceNullMask builds the null mask of Coalesce and reports whether the
// result is nullable. A result position is null only when both operands are
// null there, so if either operand has no nulls the result has none.
//
// Like binaryNullMask, the scalar flags are compile-time facts of the
// generated call site, and a scalar operand's single mask bit is broadcast
// across the result.
func coalesceNullMask(aNullable bool, aMask []uint8, aScalar bool, bNullable bool, bMask []uint8, bScalar bool, size int) ([]uint8, bool) {
	if !aNullable || !bNullable {
		return utils.BinVecInit(0, false), false
	}

	mask := utils.BinVecInit(size, false)
	switch {
	case aScalar && bScalar:
		utils.BinVecAndSS(aMask, bMask, mask)
	case aScalar:
		utils.BinVecAndSV(aMask, bMask, mask)
	case bScalar:
		utils.BinVecAndVS(aMask, bMask, mask)
	default:
		utils.BinVecAndVV(aMask, bMask, mask)
	}
	return mask, true
}
