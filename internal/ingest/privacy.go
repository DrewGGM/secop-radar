package ingest

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// freeText are the columns written by people rather than by the platform,
// where a contractor's document number can appear (ADR-0004 §3).
var freeText = map[string]bool{
	"objeto_del_contrato":           true,
	"descripcion_del_proceso":       true,
	"descripci_n_del_procedimiento": true,
	"nombre_del_procedimiento":      true,
}

// docStart matches a document type, the connectors that usually follow it
// ("de ciudadanía", "No.", "Núm.", "N°", ":") and the first digit of the
// number. The keywords carry no leading word boundary on purpose: the source
// glues words together ("identificadoconNIT"), and scrubbing a little too
// much is the safe side. Spaces include \p{Zs} because text pasted from Word
// or PDF brings non-breaking spaces, which \s does not cover in Go.
var docStart = regexp.MustCompile(`(?i)(?:c\.?[\s\p{Zs}]?c\.?` +
	`|c[eé]dulas?(?:[\s\p{Zs}]+(?:de[\s\p{Zs}]+)?(?:ciudadan[ií]a|extranjer[ií]a))?` +
	`|nit|documento(?:[\s\p{Zs}]+de[\s\p{Zs}]+identidad)?|identificaci[oó]n)` +
	`[\s\p{Zs}.:#°º]*(?:(?:no|nro|n[uú]m(?:ero)?|n)[\s\p{Zs}.:#°º]*)?\d`)

const (
	minDocDigits = 6
	maxDocDigits = 11
	docToken     = "[DOC]"
)

// ScrubText replaces every number of 6 to 11 digits announced by "C.C.",
// "CC", "cédula", "NIT", "documento" or "identificación" with [DOC]. The
// number may group its thousands with dots, commas, spaces or apostrophes
// ("1'012.345.678") and may end in a verification digit ("900.123.456-7"). Applying it twice gives the same text
// as applying it once, so raw files can be transformed again on reload.
func ScrubText(s string) string {
	starts := docStart.FindAllStringIndex(s, -1)
	if starts == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range starts {
		start := m[1] - 1
		end, digits := numberEnd(s, start)
		if digits < minDocDigits || digits > maxDocDigits {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(docToken)
		last = checkDigitEnd(s, end)
	}
	b.WriteString(s[last:])
	return b.String()
}

// numberEnd scans the number that starts at i. A separator belongs to it only
// when a group of exactly three digits follows and that group keeps the number
// within maxDocDigits, so a list such as "12345678,98765432", a year after the
// number ("1012345678 2021") or a quantity after it ("1.012.345.678 120 días")
// does not glue two numbers into one that is too long to be scrubbed.
func numberEnd(s string, i int) (end, digits int) {
	for i < len(s) {
		if isDigit(s[i]) {
			digits++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if !groupSeparator(r) || !thousandsGroup(s, i+size) || digits+3 > maxDocDigits {
			return i, digits
		}
		i += size
	}
	return i, digits
}

// groupSeparator accepts the apostrophe, straight or typographic, because the
// traditional Colombian notation marks millions with it.
func groupSeparator(r rune) bool {
	return r == '.' || r == ',' || r == '\'' || r == '\u2019' || unicode.Is(unicode.Zs, r)
}

func thousandsGroup(s string, i int) bool {
	return digitAt(s, i) && digitAt(s, i+1) && digitAt(s, i+2) && !digitAt(s, i+3)
}

// checkDigitEnd extends a match over a trailing "-7", "- 7" or " - 7"
// verification digit, but not over "-78", which is something else.
func checkDigitEnd(s string, i int) int {
	j := skipSpace(s, i)
	if j >= len(s) || s[j] != '-' {
		return i
	}
	j = skipSpace(s, j+1)
	if digitAt(s, j) && !digitAt(s, j+1) {
		return j + 1
	}
	return i
}

func skipSpace(s string, i int) int {
	if r, size := utf8.DecodeRuneInString(s[i:]); i < len(s) && unicode.Is(unicode.Zs, r) {
		return i + size
	}
	return i
}

func digitAt(s string, i int) bool { return i < len(s) && isDigit(s[i]) }

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// transform keeps only the allowlisted columns of d and scrubs free text. It
// runs on every page, from the API or from raw files, before the first write:
// a column the source adds, or a raw file from an older run, cannot bring in
// anything the allowlist does not name. A free-text value that is not a
// string cannot be scrubbed, so it is dropped.
func transform(d Dataset, rows []map[string]any) []map[string]any {
	allowed := allowlists[d]
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		clean := make(map[string]any, len(allowed))
		for _, col := range allowed {
			v, ok := row[col]
			if !ok {
				continue
			}
			if freeText[col] {
				s, isText := v.(string)
				if !isText {
					continue
				}
				v = ScrubText(s)
			}
			clean[col] = v
		}
		out = append(out, clean)
	}
	return out
}
