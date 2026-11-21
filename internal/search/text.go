// Package search owns indexed_text and document_text and answers searches
// over them; each retrieval strategy is a named Variant so it can be measured
// on its own (FR-8).
package search

import (
	"crypto/sha256"
	"strings"
	"unicode"
)

// NormalizeText is the form under which a text is identified and indexed:
// lower case, one space between words, no leading or trailing space, and a
// run of the same punctuation mark or symbol reduced to one. Invalid UTF-8
// becomes U+FFFD, so the result is always storable in PostgreSQL. Applying it
// twice gives the same result as applying it once.
func NormalizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	var last rune = -1
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			pendingSpace = b.Len() > 0
			continue
		}
		r = unicode.ToLower(r)
		if !pendingSpace && r == last && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}

// TextID is the SHA-256 of a normalized text: identical texts across many
// documents share one indexed_text row (architecture.md §6, texto único).
func TextID(normalized string) []byte {
	sum := sha256.Sum256([]byte(normalized))
	return sum[:]
}
