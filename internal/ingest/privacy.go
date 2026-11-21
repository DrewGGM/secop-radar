package ingest

import (
	"regexp"
	"strings"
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
// ("de ciudadanía", "No.", "N°", ":") and the first digit of the number. The
// keywords carry no leading word boundary on purpose: the source glues words
// together ("identificadoconNIT"), and scrubbing a little too much is the
// safe side.
var docStart = regexp.MustCompile(`(?i)(?:c\.?\s?c\.?|c[eé]dulas?(?:\s+de\s+(?:ciudadan[ií]a|extranjer[ií]a))?|nit|documento(?:\s+de\s+identidad)?|identificaci[oó]n)` +
	`[\s.:#°º]*(?:(?:no|nro|n[uú]mero|n)[\s.:#°º]*)?\d`)

const (
	minDocDigits = 6
	maxDocDigits = 11
	docToken     = "[DOC]"
)

// ScrubText replaces every number of 6 to 11 digits announced by "C.C.",
// "CC", "cédula", "NIT", "documento" or "identificación" with [DOC]. The
// number may group its thousands with dots, commas or spaces and may end in a
// verification digit ("900.123.456-7"). Applying it twice gives the same text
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
// when a group of exactly three digits follows, so a list such as
// "12345678,98765432" or a year after the number ("1012345678 2021") does not
// glue two numbers into one that is too long to be scrubbed.
func numberEnd(s string, i int) (end, digits int) {
	for i < len(s) {
		switch {
		case isDigit(s[i]):
			digits++
			i++
		case (s[i] == '.' || s[i] == ',' || s[i] == ' ') && thousandsGroup(s, i+1):
			i++
		default:
			return i, digits
		}
	}
	return i, digits
}

func thousandsGroup(s string, i int) bool {
	return digitAt(s, i) && digitAt(s, i+1) && digitAt(s, i+2) && !digitAt(s, i+3)
}

// checkDigitEnd extends a match over a trailing "-7", " - 7" or "-7" style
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
	if i < len(s) && s[i] == ' ' {
		return i + 1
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
