package search

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/quick"
	"time"
	"unicode/utf8"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
)

func TestNormalizeText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"   \t\n ", ""},
		{"Suministro de PAPELERÍA", "suministro de papelería"},
		{"  suministro \t de\n\npapelería  ", "suministro de papelería"},
		{"¡¡¡Urgente!!! obra...", "¡urgente! obra."},
		{"a -- b ** c", "a - b * c"},
		{"tinta, papel; sobres", "tinta, papel; sobres"},
		{"! ! !", "! ! !"},
		{"$$$ 1000", "$ 1000"},
		{"línea\x00uno\x1fdos", "línea uno dos"},
		{"10.000.000", "10.000.000"},
		{"ⒶⓐⒶ", "ⓐ"},
		{"bad \xff\xfe utf8", "bad � utf8"},
	}
	for _, c := range cases {
		if got := NormalizeText(c.in); got != c.want {
			t.Errorf("NormalizeText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeTextIsIdempotent(t *testing.T) {
	once := func(s string) bool {
		n := NormalizeText(s)
		return NormalizeText(n) == n
	}
	if err := quick.Check(once, &quick.Config{MaxCount: 5000}); err != nil {
		t.Fatal(err)
	}
}

func FuzzNormalizeText(f *testing.F) {
	for _, s := range []string{"", "  A  b  ", "¡¡hola!!", "x\xffy", "! !\t!", "ⒶⓐⒶ", "a\u0085b c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := NormalizeText(s)
		if again := NormalizeText(n); again != n {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, n, again)
		}
		if !utf8.ValidString(n) {
			t.Fatalf("NormalizeText(%q) = %q is not valid UTF-8", s, n)
		}
		if strings.HasPrefix(n, " ") || strings.HasSuffix(n, " ") || strings.Contains(n, "  ") {
			t.Fatalf("NormalizeText(%q) = %q has stray spaces", s, n)
		}
	})
}

func TestTextIDIsSHA256OfTheText(t *testing.T) {
	const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if got := hex.EncodeToString(TextID("")); got != emptySHA256 {
		t.Errorf("TextID(\"\") = %s, want %s", got, emptySHA256)
	}
	a, b := TextID("suministro de papelería"), TextID("suministro de papelería")
	if len(a) != 32 || hex.EncodeToString(a) != hex.EncodeToString(b) {
		t.Errorf("TextID is not a stable 32-byte digest: %x, %x", a, b)
	}
	if hex.EncodeToString(a) == hex.EncodeToString(TextID("suministro de papeleria")) {
		t.Error("different texts share a TextID")
	}
}

func TestTenderText(t *testing.T) {
	cases := []struct{ title, description, want string }{
		{"Compra de PAPEL", "Compra de papel", "compra de papel"},
		{"Compra de papel", "", "compra de papel"},
		{"", "Resmas  carta", "resmas carta"},
		{"Compra de papel", "Resmas carta!!", "compra de papel resmas carta!"},
		{"", "  ", ""},
	}
	for _, c := range cases {
		got := tenderText(c.title, c.description)
		if got != c.want {
			t.Errorf("tenderText(%q, %q) = %q, want %q", c.title, c.description, got, c.want)
		}
		if NormalizeText(got) != got {
			t.Errorf("tenderText(%q, %q) = %q is not normalized", c.title, c.description, got)
		}
	}
}

func TestParseVariant(t *testing.T) {
	contracts := Variants(CorpusContracts, false)
	for in, want := range map[string]Variant{"": VariantFTS, "fts": VariantFTS, "dense": VariantDense} {
		got, err := ParseVariant(in, contracts)
		if err != nil || got != want {
			t.Errorf("ParseVariant(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"xyz", "FTS", " fts", "bm25", "dense_bin_only"} {
		_, err := ParseVariant(in, contracts)
		if !errors.Is(err, ErrInvalidVariant) {
			t.Errorf("ParseVariant(%q) err = %v, want ErrInvalidVariant", in, err)
			continue
		}
		if !strings.Contains(err.Error(), "variantes válidas: fts, dense") {
			t.Errorf("ParseVariant(%q) err = %q does not list the valid variants", in, err)
		}
	}
	if _, err := ParseVariant("<script>", contracts); err == nil || strings.Contains(err.Error(), "script") {
		t.Errorf("ParseVariant err = %v; want an error that does not repeat the value received", err)
	}
}

func TestVariantsByCorpusAndDeployment(t *testing.T) {
	cases := []struct {
		corpus Corpus
		lab    bool
		want   []Variant
	}{
		{CorpusTenders, true, []Variant{VariantFTS}},
		{CorpusContracts, false, []Variant{VariantFTS, VariantDense}},
		{CorpusContracts, true, []Variant{VariantFTS, VariantDense, VariantDenseBinOnly, VariantDenseHalfHNSW}},
	}
	for _, c := range cases {
		if got := Variants(c.corpus, c.lab); !slices.Equal(got, c.want) {
			t.Errorf("Variants(%q, %v) = %v, want %v", c.corpus, c.lab, got, c.want)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	for _, offset := range []int{1, 20, maxOffset} {
		got, err := decodeCursor(encodeCursor(offset))
		if err != nil || got != offset {
			t.Errorf("decodeCursor(encodeCursor(%d)) = %d, %v", offset, got, err)
		}
	}
	if got, err := decodeCursor(""); err != nil || got != 0 {
		t.Errorf("decodeCursor(\"\") = %d, %v; want 0, nil", got, err)
	}
}

// The last page a cursor reaches carries no cursor, rather than one the next
// request would refuse.
func TestNextCursorStopsAtMaxOffset(t *testing.T) {
	if got, err := decodeCursor(nextCursor(maxOffset)); err != nil || got != maxOffset {
		t.Errorf("cursor of offset %d decodes to %d, %v", maxOffset, got, err)
	}
	if got := nextCursor(maxOffset + 1); got != "" {
		t.Errorf("nextCursor(%d) = %q, want none", maxOffset+1, got)
	}
}

func TestDecodeCursorRejectsForeignCursors(t *testing.T) {
	for _, c := range []string{"!!", encodeCursor(0), encodeCursor(maxOffset + 1), "LTE", "YWJj", "'; DROP TABLE tender; --"} {
		if _, err := decodeCursor(c); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) err = %v, want ErrInvalidCursor", c, err)
		}
	}
}

func TestClampLimit(t *testing.T) {
	for in, want := range map[int]int{-5: defaultLimit, 0: defaultLimit, 1: 1, 50: 50, MaxLimit: MaxLimit, 1000: MaxLimit} {
		if got := clampLimit(in); got != want {
			t.Errorf("clampLimit(%d) = %d, want %d", in, got, want)
		}
	}
}

// The service validates a request before it touches the database, so a nil
// pool is enough to check the rejections.
func TestSearchRejectsInvalidRequests(t *testing.T) {
	s := NewService(nil, nil, platform.NewClock(nil))
	cases := []struct {
		name string
		req  Request
		want error
	}{
		{"unknown variant", Request{Corpus: CorpusTenders, Query: "papel", Variant: "xyz"}, ErrInvalidVariant},
		{"foreign cursor", Request{Corpus: CorpusTenders, Query: "papel", Cursor: "!!"}, ErrInvalidCursor},
		{"dense over tenders", Request{Corpus: CorpusTenders, Query: "papel", Variant: VariantDense}, ErrInvalidVariant},
		{"dense without a provider", Request{Corpus: CorpusContracts, Query: "papel", Variant: VariantDense}, embed.ErrUnavailable},
	}
	for _, c := range cases {
		if _, err := s.Search(t.Context(), c.req); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if _, err := s.Search(t.Context(), Request{Query: "papel"}); err == nil {
		t.Error("Search accepted a request without a corpus")
	}
}

// TestNewClock covers internal/platform/clock.go from here because T-005
// could not add a test file to platform; it moves to platform with the next
// task allowed to (docs/open-questions.md).
func TestNewClock(t *testing.T) {
	at := time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)
	snapshot := at
	clock := platform.NewClock(&snapshot)
	snapshot = snapshot.Add(time.Hour)
	if got := clock.Now(); !got.Equal(at) {
		t.Errorf("snapshot clock Now() = %v, want %v even after the snapshot variable changed", got, at)
	}
	before := time.Now()
	got := platform.NewClock(nil).Now()
	if got.Before(before) || got.After(time.Now()) {
		t.Errorf("wall clock Now() = %v, not between the surrounding time.Now calls", got)
	}
}
