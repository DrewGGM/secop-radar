package ingest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"secop-radar/internal/catalog"
)

// freeText are the columns written by people rather than by the platform,
// where a contractor's document number can appear (ADR-0004 §3), and the
// name of an awarded legal person, which is kept and may carry one too.
var freeText = map[string]bool{
	"objeto_del_contrato":           true,
	"descripcion_del_proceso":       true,
	"descripci_n_del_procedimiento": true,
	"nombre_del_procedimiento":      true,
	"nombre_del_proveedor":          true,
}

// blank is what search.NormalizeText turns into a space: every space and
// every control character, among them the vertical tab and the line and
// paragraph separators (U+2028, U+2029) that text pasted from Word or PDF
// brings, which \s does not cover in Go. ScrubText accepts any run of them
// wherever it accepts a space, and a run of dots where it accepts one dot,
// so normalizing a scrubbed text never uncovers a number (Q-33).
const blank = `[\s\p{Z}\p{Cc}]`

// letterI and letterIAccent are the letter i of the keywords. Lower-casing
// turns the dotted capital "İ" into "i", which (?i) alone does not match.
// The accent classes take the grave accent too, a common typo.
const (
	letterI       = `[iİ]`
	letterIAccent = `[iíìİ]`
)

// docStart matches a document type, the connectors that usually follow it
// ("de ciudadanía", "No.", "Núm.", "N°", ":", "-") and the first digit of
// the number. The keywords carry no leading word boundary on purpose: the
// source glues words together ("identificadoconNIT"), and scrubbing a little
// too much is the safe side. A digit is any decimal digit, not only ASCII:
// the index folds full-width digits into ASCII ones.
var docStart = regexp.MustCompile(`(?i)(?:c(?:\.|` + blank + `)*c\.*` +
	`|c[eéè]dulas?(?:` + blank + `+(?:de` + blank + `+)?(?:c` + letterI + `udadan` + letterIAccent + `a|extranjer` + letterIAccent + `a))?` +
	`|n` + letterI + `t|documento(?:` + blank + `+de` + blank + `+` + letterI + `dent` + letterI + `dad)?|` + letterI + `dent` + letterI + `f` + letterI + `cac` + letterI + `[oóò]n)` +
	`[\s\p{Z}\p{Cc}.,:#°º-]*(?:(?:no|nro|n[uúù]m(?:ero)?|n)[\s\p{Z}\p{Cc}.,:#°º-]*)?\p{Nd}`)

const (
	minDocDigits = 6
	maxDocDigits = 11
	docToken     = "[DOC]"
)

// ScrubText replaces every number of 6 to 11 digits announced by "C.C.",
// "CC", "cédula", "NIT", "documento" or "identificación" with [DOC]. The
// number may group its thousands with dots, commas, spaces or apostrophes
// ("1'012.345.678") and may end in a verification digit ("900.123.456-7").
// Applying it twice gives the same text as applying it once, so raw files can
// be transformed again on reload.
func ScrubText(s string) string {
	starts := docStart.FindAllStringIndex(s, -1)
	if starts == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range starts {
		_, size := utf8.DecodeLastRuneInString(s[:m[1]])
		start := m[1] - size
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
		if size := digitAt(s, i); size > 0 {
			digits++
			i += size
			continue
		}
		next := separatorEnd(s, i)
		if next == i || !thousandsGroup(s, next) || digits+3 > maxDocDigits {
			return i, digits
		}
		i = next
	}
	return i, digits
}

// separatorEnd returns where the thousands separator that starts at i ends,
// or i when there is none. The separators are the dot, the comma, the
// apostrophe, straight or typographic, which the traditional Colombian
// notation puts before the millions, and blanks. A run of blanks or of one
// mark counts as one separator, because normalizing reduces it to one.
func separatorEnd(s string, i int) int {
	r, size := utf8.DecodeRuneInString(s[i:])
	switch {
	case isBlank(r):
		return blankEnd(s, i)
	case r == '.' || r == ',' || r == '\'' || r == '\u2019':
		j := i + size
		for strings.HasPrefix(s[j:], string(r)) {
			j += size
		}
		return j
	}
	return i
}

// thousandsGroup reports whether exactly three digits start at i.
func thousandsGroup(s string, i int) bool {
	for range 3 {
		size := digitAt(s, i)
		if size == 0 {
			return false
		}
		i += size
	}
	return digitAt(s, i) == 0
}

// checkDigitEnd extends a match over a trailing "-7", "- 7" or " - 7"
// verification digit, but not over "-78", which is something else.
func checkDigitEnd(s string, i int) int {
	j := blankEnd(s, i)
	if j >= len(s) || s[j] != '-' {
		return i
	}
	j = blankEnd(s, j+1)
	if size := digitAt(s, j); size > 0 && digitAt(s, j+size) == 0 {
		return j + size
	}
	return i
}

// blankEnd skips the run of blanks that starts at i.
func blankEnd(s string, i int) int {
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isBlank(r) {
			break
		}
		i += size
	}
	return i
}

func isBlank(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// digitAt returns the size of the decimal digit at i, or 0 if there is none.
func digitAt(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	if !unicode.IsDigit(r) {
		return 0
	}
	return size
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// transform keeps only the allowlisted columns of d, scrubs free text and
// keeps a supplier document only in a storable form. It runs on every page,
// from the API or from raw files, before the first write: a column the source
// adds, or a raw file from an older run, cannot bring in anything the
// allowlist does not name. A free-text value that is not a string cannot be
// scrubbed, so it is dropped. In a string, NUL bytes and invisible format
// characters (U+200B, U+00AD, U+FEFF) go before the scrub: sourceRow.text
// drops NUL bytes later, and either would otherwise hide a number from the
// scrub while it still reads, or later becomes, one number.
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
				v = ScrubText(foldWidth(invisible.ReplaceAllString(s, "")))
			}
			clean[col] = v
		}
		if c, ok := supplierColumns[d]; ok {
			keepStorableSupplier(clean, c)
		}
		out = append(out, clean)
	}
	return out
}

var invisible = regexp.MustCompile(`[\x00\p{Cf}]`)

// foldWidth turns full-width letters, digits and marks (U+FF01 to U+FF5E)
// into their ASCII forms, as the index's unaccent does, so that a keyword or
// a number written with them is recognized before the first write.
func foldWidth(s string) string {
	return strings.Map(func(r rune) rune {
		if '\uFF01' <= r && r <= '\uFF5E' {
			return r - 0xFEE0
		}
		return r
	}, s)
}

// supplierCols names the columns of a dataset that identify a supplier. They
// are allowlisted, but only in transit: pseudonymize turns them into their
// storable form, and transform drops anything else.
type supplierCols struct {
	// doc holds the document number. In tenders it is the NIT column of the
	// awarded supplier, which the source fills with the cédula of a natural
	// person: the column has no document type, so it is read as a NIT and the
	// rule of ClassifySupplier decides.
	doc  string
	name string
}

// naturalDocType is the document type every natural pseudonym is computed
// with, whatever the source says: the tenders carry no type, and the same
// person must get the same doc_key from every dataset, or a withdrawal
// request (FR-27) could not find all of its rows.
const naturalDocType = ""

var supplierColumns = map[Dataset]supplierCols{
	DatasetTenders: {doc: "nit_del_proveedor_adjudicado", name: "nombre_del_proveedor"},
}

// pseudonymPrefix marks a document already replaced by the pseudonym of a
// natural person, the form raw files keep.
const pseudonymPrefix = "nat:"

var storedPseudonym = regexp.MustCompile(`^nat:[0-9a-f]{64}$`)

// keepStorableSupplier leaves in row a supplier document only as the NIT of a
// legal person, with its name, or as the pseudonym of a natural person,
// without one. Anything else, such as a document that did not go through
// pseudonymize, is dropped with its name.
func keepStorableSupplier(row map[string]any, c supplierCols) {
	doc, _ := row[c.doc].(string)
	switch {
	case storedPseudonym.MatchString(doc):
		delete(row, c.name)
	case legalNIT(doc):
	default:
		delete(row, c.doc)
		delete(row, c.name)
	}
}

// pseudonymize replaces, in rows straight from the API, each supplier
// document with its storable form: the normalized NIT of a legal person, or
// "nat:" and the pseudonym of a natural person, whose name it drops. A
// placeholder document ("No Definido", "0") identifies nobody and is dropped
// with its name, and so is every natural document when key is nil. A value
// that is a pseudonym already, as in a raw file, stays. The input rows are
// not modified.
func pseudonymize(d Dataset, rows []map[string]any, key []byte) []map[string]any {
	c, ok := supplierColumns[d]
	if !ok {
		return rows
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		out[i] = row
		doc, isText := row[c.doc].(string)
		if !isText || storedPseudonym.MatchString(doc) {
			continue
		}
		r := maps.Clone(row)
		switch n := NormalizeDoc(doc); {
		case ClassifySupplier("NIT", doc) == catalog.KindLegal:
			r[c.doc] = n
		case placeholderDoc(n) || key == nil:
			delete(r, c.doc)
			delete(r, c.name)
		default:
			r[c.doc] = pseudonymPrefix + Pseudonymize(key, labelNatural, naturalDocType, doc)
			delete(r, c.name)
		}
		out[i] = r
	}
	return out
}

// The labels of Pseudonymize keep a person's representative id apart from
// the pseudonym of the same document as a contractor (ADR-0004 §3), and
// minRealDocDigits is the fewest digits a real document has: shorter values
// are the source's fillers.
const (
	labelNatural     = "nat"
	labelRep         = "rep"
	minRealDocDigits = 5
)

// verificationDigit is a NIT's trailing "-7", with or without blanks.
var verificationDigit = regexp.MustCompile(`(\d)[\s\p{Z}]*-[\s\p{Z}]*\d[\s\p{Z}]*$`)

// NormalizeDoc reduces a document number to its letters, upper-cased, and
// its digits, after dropping a verification digit written after a hyphen
// ("900.123.456-7" becomes "900123456"). A verification digit glued to the
// number cannot be told apart and stays.
func NormalizeDoc(s string) string {
	s = foldWidth(s)
	if m := verificationDigit.FindStringSubmatchIndex(s); m != nil {
		s = s[:m[3]]
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case '0' <= r && r <= '9':
			b.WriteRune(r)
		case unicode.IsLetter(r):
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// ClassifySupplier denies by default (ADR-0004 §2): a supplier is a legal
// person only when its document is of type NIT and, normalized, has 9 digits
// and starts with 8 or 9. Anything else, an empty or unknown type included,
// is a natural person.
func ClassifySupplier(docType, docNumber string) catalog.SupplierKind {
	if strings.EqualFold(strings.TrimSpace(docType), "NIT") && legalNIT(NormalizeDoc(docNumber)) {
		return catalog.KindLegal
	}
	return catalog.KindNatural
}

func legalNIT(n string) bool {
	if len(n) != 9 || (n[0] != '8' && n[0] != '9') {
		return false
	}
	for i := range len(n) {
		if !isDigit(n[i]) {
			return false
		}
	}
	return true
}

// Pseudonymize is HMAC-SHA256 under key (32 bytes) of the label, the document
// type and the normalized number, in hexadecimal. NUL bytes separate the
// parts, so no two different inputs hash the same message.
func Pseudonymize(key []byte, label, docType, docNumber string) string {
	mac := hmac.New(sha256.New, key)
	for _, part := range []string{label, strings.ToLower(strings.TrimSpace(docType)), NormalizeDoc(docNumber)} {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// RepID is the pseudonym of a legal representative, under the fixed label
// "rep" and no type, because the representative's document type is not
// allowlisted. It reports false for a filler ("0", "No Definido", fewer than
// 5 digits), which must create no representative and no edge.
func RepID(key []byte, docNumber string) (string, bool) {
	if placeholderDoc(NormalizeDoc(docNumber)) {
		return "", false
	}
	return Pseudonymize(key, labelRep, "", docNumber), true
}

func placeholderDoc(normalized string) bool {
	digits := 0
	for i := range len(normalized) {
		if isDigit(normalized[i]) {
			digits++
		}
	}
	return digits < minRealDocDigits
}
