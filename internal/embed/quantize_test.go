package embed

import (
	"encoding/binary"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"testing/quick"
)

// vector is a random vector of quick's choosing with the model's size.
type vector []float32

func (vector) Generate(r *rand.Rand, _ int) reflect.Value {
	v := make(vector, dims)
	for i := range v {
		v[i] = float32(r.NormFloat64())
	}
	return reflect.ValueOf(v)
}

// A fixed seed makes a failure reproducible.
var quickConfig = &quick.Config{MaxCount: 500, Rand: rand.New(rand.NewSource(11))} //nolint:gosec // test data, not a secret

func TestBinarizeKeepsOneBitPerDimension(t *testing.T) {
	prop := func(v vector) bool {
		b := Binarize(v)
		if len(b) != 128 {
			return false
		}
		for i, x := range v {
			if (b[i/8]&(0x80>>(i%8)) != 0) != (x > 0) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig); err != nil {
		t.Fatal(err)
	}
}

func TestBinarizePacksMostSignificantFirst(t *testing.T) {
	got := Binarize([]float32{1, -1, 0, 2, -3, 0.5, 0, 0, 7})
	if want := []byte{0b1001_0100, 0b1000_0000}; !slices.Equal(got, want) {
		t.Fatalf("Binarize = %08b, want %08b", got, want)
	}
}

func norm(v []float32) float64 {
	var sq float64
	for _, x := range v {
		sq += float64(x) * float64(x)
	}
	return math.Sqrt(sq)
}

func TestTruncateIsUnitAndIdempotent(t *testing.T) {
	prop := func(v vector) bool {
		once := Truncate(v, 256)
		return len(once) == 256 && math.Abs(norm(once)-1) <= 1e-5 && slices.Equal(Truncate(once, 256), once)
	}
	if err := quick.Check(prop, quickConfig); err != nil {
		t.Fatal(err)
	}
}

func TestTruncateKeepsTheLeadingDirection(t *testing.T) {
	got := Truncate([]float32{3, 4, 100}, 2)
	if want := []float32{0.6, 0.8}; !slices.Equal(got, want) {
		t.Fatalf("Truncate = %v, want %v", got, want)
	}
	if got := Truncate([]float32{0, 0, 5}, 2); !slices.Equal(got, []float32{0, 0}) {
		t.Fatalf("zero prefix = %v, want zeros", got)
	}
	if got := Truncate([]float32{2}, 256); !slices.Equal(got, []float32{1}) {
		t.Fatalf("short vector = %v, want [1]", got)
	}
	v := []float32{1, 0}
	Truncate(v, 1)[0] = 9
	if v[0] != 1 {
		t.Fatal("Truncate wrote into its input")
	}
}

// halfToFloat decodes float16 bits independently of toHalf.
func halfToFloat(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp, mant := int(h>>10)&0x1f, float64(h&0x3ff)
	switch exp {
	case 0:
		return sign * math.Ldexp(mant, -24)
	case 0x1f:
		if mant != 0 {
			return math.NaN()
		}
		return sign * math.Inf(1)
	default:
		return sign * math.Ldexp(1024+mant, exp-25)
	}
}

func TestToHalfRoundTripsEveryHalf(t *testing.T) {
	for h := range 1 << 16 {
		f := halfToFloat(uint16(h))
		if math.IsNaN(f) {
			continue
		}
		if got := toHalf(float32(f)); got != uint16(h) {
			t.Fatalf("toHalf(%g) = %#04x, want %#04x", f, got, h)
		}
	}
}

func TestToHalfRounds(t *testing.T) {
	cases := []struct {
		in   float32
		want uint16
	}{
		{0.1, 0x2e66},
		{1 + 0x1p-11, 0x3c00},   // tie, kept even
		{1 + 3*0x1p-11, 0x3c02}, // tie, rounded up to even
		{1 + 0x1p-11 + 0x1p-20, 0x3c01},
		{65519, 0x7bff}, // below the halfway point to infinity
		{65520, 0x7c00}, // rounds to infinity
		{-1e10, 0xfc00},
		{0x1p-25, 0x0000}, // tie between zero and the smallest subnormal
		{0x1p-25 + 0x1p-35, 0x0001},
		{0x1p-14 - 0x1p-25, 0x0400}, // the largest subnormal rounds up to the smallest normal
		{1e-30, 0x0000},
		{float32(math.Copysign(0, -1)), 0x8000},
		{float32(math.NaN()), 0x7e00},
	}
	for _, tc := range cases {
		if got := toHalf(tc.in); got != tc.want {
			t.Errorf("toHalf(%g) = %#04x, want %#04x", tc.in, got, tc.want)
		}
	}
}

func TestHalfBytesIsLittleEndian(t *testing.T) {
	b := HalfBytes([]float32{1, -2})
	if len(b) != 4 || binary.LittleEndian.Uint16(b) != 0x3c00 || binary.LittleEndian.Uint16(b[2:]) != 0xc000 {
		t.Fatalf("HalfBytes = % x", b)
	}
}
