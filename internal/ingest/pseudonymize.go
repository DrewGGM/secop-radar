package ingest

import (
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"secop-radar/internal/catalog"
)

// supplierCols names the columns of a dataset that identify a supplier and,
// in contracts, its legal representative. They are allowlisted, but only in
// transit: pseudonymize turns them into their storable form, and transform
// drops anything else.
type supplierCols struct {
	// doc holds the document number and docType its type. In tenders doc is
	// the NIT column of the awarded supplier, which the source fills with the
	// cédula of a natural person: there is no type column, so the document
	// is read as a NIT and the rule of ClassifySupplier decides.
	doc, docType, name string
	// repDoc and repName are the legal representative's, kept only for a
	// legal person.
	repDoc, repName string
}

// naturalDocType is the document type every natural pseudonym is computed
// with, whatever the source says: the tenders carry no type, and the same
// person must get the same doc_key from every dataset, or a withdrawal
// request (FR-27) could not find all of its rows.
const naturalDocType = ""

var supplierColumns = map[Dataset]supplierCols{
	DatasetTenders: {doc: "nit_del_proveedor_adjudicado", name: "nombre_del_proveedor"},
	DatasetContracts: {
		doc: "documento_proveedor", docType: "tipodocproveedor", name: "proveedor_adjudicado",
		repDoc: "identificaci_n_representante_legal", repName: "nombre_representante_legal",
	},
}

// pseudonymPrefix and repPrefix mark a document already replaced by the
// pseudonym of a natural person or of a legal representative, the forms raw
// files keep.
const (
	pseudonymPrefix = "nat:"
	repPrefix       = "rep:"
	namePlaceholder = "[NOMBRE]"
)

var (
	storedPseudonym = regexp.MustCompile(`^nat:[0-9a-f]{64}$`)
	storedRepID     = regexp.MustCompile(`^rep:[0-9a-f]{64}$`)
)

// typeOf is the document type of row's supplier; a dataset without a type
// column has NIT documents.
func (c supplierCols) typeOf(row map[string]any) string {
	if c.docType == "" {
		return "NIT"
	}
	t, _ := row[c.docType].(string)
	return t
}

// keepStorableSupplier leaves in row a supplier document only as the NIT of a
// legal person, with its name and its representative's pseudonym and name,
// or as the pseudonym of a natural person, without any of them. Anything
// else, such as a document that did not go through pseudonymize, is dropped
// with its name and representative.
func keepStorableSupplier(row map[string]any, c supplierCols) {
	doc, _ := row[c.doc].(string)
	legal := false
	switch {
	case storedPseudonym.MatchString(doc):
		delete(row, c.name)
	case legalNIT(doc) && ClassifySupplier(c.typeOf(row), doc) == catalog.KindLegal:
		legal = true
	default:
		delete(row, c.doc)
		delete(row, c.name)
	}
	if rep, _ := row[c.repDoc].(string); c.repDoc != "" && (!legal || !storedRepID.MatchString(rep)) {
		delete(row, c.repDoc)
		delete(row, c.repName)
	}
}

// pseudonymize replaces, in rows straight from the API, each supplier
// document with its storable form: the normalized NIT of a legal person, or
// "nat:" and the pseudonym of a natural person, whose name it drops and
// strips from the row's free text. The representative of a legal person
// gets "rep:" and its RepID; any other is dropped. A placeholder document
// ("No Definido", "0") identifies nobody and is dropped with its name, and
// so is every natural document and representative when key is nil. A value
// that is a pseudonym already, as in a raw file, stays. The input rows are
// not modified.
func pseudonymize(d Dataset, rows []map[string]any, key []byte) []map[string]any {
	c, ok := supplierColumns[d]
	if !ok {
		return rows
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		r := maps.Clone(row)
		c.pseudonymizeRep(r, key, c.pseudonymizeDoc(r, key))
		out[i] = r
	}
	return out
}

// pseudonymizeDoc rewrites the supplier document of r and reports whether
// it is a legal person's.
func (c supplierCols) pseudonymizeDoc(r map[string]any, key []byte) bool {
	doc, _ := r[c.doc].(string)
	if doc == "" || storedPseudonym.MatchString(doc) {
		return false
	}
	switch n := NormalizeDoc(doc); {
	case ClassifySupplier(c.typeOf(r), doc) == catalog.KindLegal:
		r[c.doc] = n
		return true
	case placeholderDoc(n) || key == nil:
		delete(r, c.doc)
	default:
		name, _ := r[c.name].(string)
		stripFromFreeText(r, n, namePattern(name))
		r[c.doc] = pseudonymPrefix + Pseudonymize(key, labelNatural, naturalDocType, doc)
	}
	delete(r, c.name)
	return false
}

func (c supplierCols) pseudonymizeRep(r map[string]any, key []byte, legal bool) {
	if c.repDoc == "" {
		return
	}
	rep, _ := r[c.repDoc].(string)
	if storedRepID.MatchString(rep) {
		if legal {
			return
		}
	} else {
		// The representative is a person, whoever it signs for: its name is
		// public, its document is not.
		stripFromFreeText(r, NormalizeDoc(rep), nil)
	}
	if legal && key != nil {
		if id, ok := RepID(key, rep); ok {
			r[c.repDoc] = repPrefix + id
			return
		}
	}
	delete(r, c.repDoc)
	delete(r, c.repName)
}

// stripFromFreeText replaces, in the free text of r, a person the row names
// in its own columns: the document number doc with [DOC] and, when name is
// set, the name with [NOMBRE]. ScrubText only catches a number announced by
// a keyword; the row's own natural supplier and legal representative are
// known, so they go wherever they appear (Q-43). Invisible characters go
// first, as in transform, so they cannot split a number or a name.
func stripFromFreeText(r map[string]any, doc string, name *regexp.Regexp) {
	for col := range freeText {
		s, ok := r[col].(string)
		if !ok {
			continue
		}
		s = replaceNumber(invisible.ReplaceAllString(foldWidth(s), ""), doc)
		if name != nil {
			s = replaceName(s, name)
		}
		r[col] = s
	}
}

// accents are the forms of a vowel and of n that the index's unaccent folds
// together, so a name matches however the text accents it.
var accents = map[rune]string{'a': "aáàäâ", 'e': "eéèëê", 'i': "iíìïîİ", 'o': "oóòöô", 'u': "uúùüû", 'n': "nñ"}

// unaccented maps every accented form back to its letter.
var unaccented = func() map[rune]rune {
	m := map[rune]rune{}
	for base, forms := range accents {
		for _, f := range forms {
			m[f] = base
		}
	}
	return m
}()

// namePattern matches name, in any case and accent, with any blanks
// between its words or none (an invisible character removed may glue them),
// after the start of the text or a character that is not a letter or digit,
// which the first group keeps; it is nil for an empty name. Composed accents
// only, and the words in the source's order (Q-43).
func namePattern(name string) *regexp.Regexp {
	words := strings.Fields(invisible.ReplaceAllString(foldWidth(name), ""))
	if len(words) == 0 {
		return nil
	}
	for i, w := range words {
		var b strings.Builder
		for _, r := range strings.ToLower(w) {
			if forms, ok := accents[unaccented[r]]; ok {
				b.WriteString("[" + forms + "]")
				continue
			}
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
		words[i] = b.String()
	}
	return regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + strings.Join(words, blank+`*`))
}

// replaceName replaces with [NOMBRE] every match of name that ends a word.
// The end is checked here rather than in the pattern, which would consume
// the character between two copies of the name and miss the second one.
func replaceName(s string, name *regexp.Regexp) string {
	var b strings.Builder
	last := 0
	for _, m := range name.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[3], m[1]
		if next, _ := utf8.DecodeRuneInString(s[end:]); end < len(s) && (unicode.IsLetter(next) || unicode.IsDigit(next)) {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(namePlaceholder)
		last = end
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// replaceNumber replaces with [DOC] every number in s, read as numberEnd
// reads one, whose digits are exactly the digits of doc ("CC79555444" is
// 79555444). A document of fewer than 6 digits is left alone, as ScrubText
// leaves it: it would also match amounts and codes.
func replaceNumber(s, doc string) string {
	want := strings.Map(asciiDigit, doc)
	if len(want) < minDocDigits {
		return s
	}
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); {
		size := digitAt(s, i)
		if size == 0 || (i > 0 && digitAt(s, i-1) > 0) {
			i++
			continue
		}
		end, _ := numberEnd(s, i)
		if strings.Map(asciiDigit, s[i:end]) == want {
			b.WriteString(s[last:i])
			b.WriteString(docToken)
			last = end
		}
		i = end
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// asciiDigit keeps the ASCII digits of a string and drops everything else.
func asciiDigit(r rune) rune {
	if '0' <= r && r <= '9' {
		return r
	}
	return -1
}
