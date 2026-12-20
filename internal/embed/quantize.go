package embed

import (
	"encoding/binary"
	"math"
)

// Binarize keeps the sign of each component: bit i is set when v[i] > 0. Bits
// are packed most significant first, the order of a PostgreSQL bit string, so
// len(Binarize(v)) is len(v)/8 rounded up (ADR-0003: 128 bytes for 1,024
// dimensions).
func Binarize(v []float32) []byte {
	out := make([]byte, (len(v)+7)/8)
	for i, x := range v {
		if x > 0 {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

// unitTolerance is how far from 1 the norm of a vector may be for Truncate to
// take it as already normalized; float32 rounding keeps a normalized vector
// well inside it.
const unitTolerance = 1e-6

// Truncate keeps the first dims components of v, or all of them if v is
// shorter, and scales them to norm 1 (ADR-0003: the 256 dimensions of the
// rerank stage). A vector whose kept components are already of norm 1 is
// returned as a copy, so truncating twice gives the same result as once. A
// zero vector stays zero.
func Truncate(v []float32, dims int) []float32 {
	out := make([]float32, min(dims, len(v)))
	copy(out, v)
	var sq float64
	for _, x := range out {
		sq += float64(x) * float64(x)
	}
	norm := math.Sqrt(sq)
	if norm == 0 || math.Abs(norm-1) <= unitTolerance {
		return out
	}
	for i, x := range out {
		out[i] = float32(float64(x) / norm)
	}
	return out
}

// HalfBytes encodes v in IEEE 754 half precision, two little-endian bytes per
// component, rounding to the nearest value with ties to even. It is the form
// of the full vectors that `radar embed --dump-full` writes (ADR-0003).
func HalfBytes(v []float32) []byte {
	out := make([]byte, 2*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint16(out[2*i:], toHalf(x))
	}
	return out
}

// toHalf converts one float32 to the bits of a float16. Magnitudes above the
// largest half become infinity and those below the smallest subnormal become
// zero; NaN stays NaN.
func toHalf(f float32) uint16 {
	bits := math.Float32bits(f)
	sign := uint16(bits>>16) & 0x8000
	exp := int(bits>>23) & 0xff
	mant := bits & 0x7fffff
	switch {
	case exp == 0xff && mant != 0:
		return sign | 0x7e00
	case exp == 0xff:
		return sign | 0x7c00
	}
	e := exp - 127 + 15
	switch {
	case e >= 0x1f:
		return sign | 0x7c00
	case e <= 0:
		return sign | subnormalHalf(mant|0x800000, 14-e)
	}
	// Normal: drop 13 mantissa bits with ties to even; a carry out of the
	// mantissa moves into the exponent, which is the correct rounding.
	h := uint32(e)<<10 | mant>>13
	return sign | uint16(roundEven(h, mant&0x1fff, 0x1000)) //nolint:gosec // at most 0x7c00: e < 0x1f, and a carry reaches infinity at most
}

// subnormalHalf shifts a 24-bit significand right by shift with ties to even;
// anything shifted past the last subnormal bit is zero.
func subnormalHalf(sig uint32, shift int) uint16 {
	if shift > 24 {
		return 0
	}
	rest := sig & (1<<shift - 1)
	return uint16(roundEven(sig>>shift, rest, 1<<(shift-1))) //nolint:gosec // at most 0x400: shift >= 14 leaves 10 bits plus a carry
}

// roundEven rounds kept up when the dropped bits rest are more than half, or
// exactly half and kept is odd.
func roundEven(kept, rest, half uint32) uint32 {
	if rest > half || (rest == half && kept&1 == 1) {
		return kept + 1
	}
	return kept
}
