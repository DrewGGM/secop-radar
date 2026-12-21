package ingest

import (
	"encoding/json"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"secop-radar/internal/catalog"
	"secop-radar/internal/search"
)

func TestScrubTextReplacesDocuments(t *testing.T) {
	cases := map[string]string{
		"objeto con C.C. 1.012.345.678 de Bogotá":      "objeto con C.C. [DOC] de Bogotá",
		"identificado con C.C. N° 52.345.678, por":     "identificado con C.C. N° [DOC], por",
		"CON CEDULA DE CIUDADANÍA NO. 7.654.321 COMO":  "CON CEDULA DE CIUDADANÍA NO. [DOC] COMO",
		"cédula de extranjería 1234567":                "cédula de extranjería [DOC]",
		"MURILLO C.C.No. 1.098.765.432":                "MURILLO C.C.No. [DOC]",
		"Upegui C.C 43123456 quien":                    "Upegui C.C [DOC] quien",
		"(C.C. 1.098.765.432), pe":                     "(C.C. [DOC]), pe",
		"identificada con NIT 900.123.456-7, repre":    "identificada con NIT [DOC], repre",
		"identificadoconNIT No. 900123456-7 por":       "identificadoconNIT No. [DOC] por",
		"documento de identidad: 12345678901":          "documento de identidad: [DOC]",
		"identificación # 123456":                      "identificación # [DOC]",
		"cc 12345678,98765432":                         "cc [DOC],98765432",
		"NIT 900123456 - 7 y CC 1012345678 2021":       "NIT [DOC] y CC [DOC] 2021",
		"dos: C.C. 11111111 y C.C. 22.222.222.":        "dos: C.C. [DOC] y C.C. [DOC].",
		"nit 900123456-78":                             "nit [DOC]-78",
		"Cédula   numero   1012345678":                 "Cédula   numero   [DOC]",
		"varias cedulas no. 123456":                    "varias cedulas no. [DOC]",
		"identificación\n1012345678":                   "identificación\n[DOC]",
		"C.C. 1 012 345 678 sin puntos":                "C.C. [DOC] sin puntos",
		"C.C. 1012345678 2021":                         "C.C. [DOC] 2021",
		"mínimo C.C. 12345 y máximo C.C. 123456789012": "mínimo C.C. 12345 y máximo C.C. 123456789012",
		// Formats pasted from Word or PDF and the traditional Colombian notation.
		"C.C.\u00a01.012.345.678":                "C.C.\u00a0[DOC]",
		"C.C. 1\u00a0012\u00a0345\u00a0678 fin":  "C.C. [DOC] fin",
		"cédula\u202f1012345678":                 "cédula\u202f[DOC]",
		"C.C. Núm. 1012345678":                   "C.C. Núm. [DOC]",
		"C.C. Num. 1012345678":                   "C.C. Num. [DOC]",
		"Cedula Ciudadania 1012345678":           "Cedula Ciudadania [DOC]",
		"cédula\u00a0de\u00a0ciudadanía 7654321": "cédula\u00a0de\u00a0ciudadanía [DOC]",
		"C.C. 1'012.345.678 de Cali":             "C.C. [DOC] de Cali",
		"C.C. 1\u2019012.345.678":                "C.C. [DOC]",
		// A quantity right after the document must not make it too long to scrub.
		"C.C. 1.012.345.678 120 días":      "C.C. [DOC] 120 días",
		"C.C. 1.012.345.678\u00a0120 días": "C.C. [DOC]\u00a0120 días",
		"C.C. 1.012.345.678'120 días":      "C.C. [DOC]'120 días",
		"C.C. 1.012.345.678 100 horas":     "C.C. [DOC] 100 horas",
		"NIT 900123456\u00a0-\u00a07":      "NIT [DOC]",
	}
	for in, want := range cases {
		if got := ScrubText(in); got != want {
			t.Errorf("ScrubText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestScrubTextCatchesWhatNormalizingUncovers covers Q-33 and its kin: text
// that search.NormalizeText or the index's unaccent would turn into a plain
// document number must be scrubbed before.
func TestScrubTextCatchesWhatNormalizingUncovers(t *testing.T) {
	cases := map[string]string{
		"C.C.\v1.012.345.678 de Pasto":           "C.C.\v[DOC] de Pasto",
		"C.C.\u20281012345678":                   "C.C.\u2028[DOC]",
		"cédula\u2029de\u2029ciudadanía 7654321": "cédula\u2029de\u2029ciudadanía [DOC]",
		"C.\vC. 1012345678":                      "C.\vC. [DOC]",
		"C..C.. 1012345678":                      "C..C.. [DOC]",
		"C.C. \t\u2028 1012345678":               "C.C. \t\u2028 [DOC]",
		"C.C. 1\v012\v345\v678 fin":              "C.C. [DOC] fin",
		"C.C. 1..012..345..678":                  "C.C. [DOC]",
		"C.C. 1  012  345  678":                  "C.C. [DOC]",
		"NIT 900123456\u2028-\u20287":            "NIT [DOC]",
		"C.C. 1.012.345.678\v120 días":           "C.C. [DOC]\v120 días",
		// Lower-casing turns "İ" into "i"; unaccent turns full-width digits
		// into ASCII ones.
		"documento de İdentidad 1012345678": "documento de İdentidad [DOC]",
		"İdentificación 1012345678":         "İdentificación [DOC]",
		"NİT 900123456":                     "NİT [DOC]",
		"cédula de cİudadanía 1012345678":   "cédula de cİudadanía [DOC]",
		"C.C. １０１２３４５６７８ fin":               "C.C. [DOC] fin",
		"C.C. １.０１２.３４５.６７８":                "C.C. [DOC]",
		// Grave accents typed for acute ones.
		"cèdula 1012345678":         "cèdula [DOC]",
		"identificaciòn 1012345678": "identificaciòn [DOC]",
		// Connectors seen in the wild.
		"C.C.-1012345678":    "C.C.-[DOC]",
		"C.C.,1012345678":    "C.C.,[DOC]",
		"C . C . 1012345678": "C . C . [DOC]",
		"NIT-900123456-7":    "NIT-[DOC]",
	}
	for in, want := range cases {
		if got := ScrubText(in); got != want {
			t.Errorf("ScrubText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrubTextKeepsOtherNumbers(t *testing.T) {
	for _, in := range []string{
		"CEDULA CATASTRAL No. 01-02-0003-0004-000",
		"Matricula Inmobiliaria No. 01C-1234567",
		"código BPIN 2024000100123",
		"valor de $ 21.200.000 incluido IVA",
		"Carrera 12 No. 34-56",
		"SC23-3202008-15-041 Prestación de servicios",
		"",
	} {
		if got := ScrubText(in); got != in {
			t.Errorf("ScrubText(%q) = %q, want it unchanged", in, got)
		}
	}
}

// scrubTokens are the pieces random texts are built from: keywords, the
// separators the rule cares about and numbers of every relevant length.
var scrubTokens = []string{
	"C.C.", "CC", "cc", "c", "cédula", "CEDULA DE CIUDADANÍA", "NIT", "nit", "documento", "identificación",
	"No.", "N°", "nº", "número", "Núm.", " ", "  ", "\u00a0", "'", "\u2019", ".", ",", "-", " - ", ":", "#", "\n",
	"[DOC]", "(", ")", "Ciudadania", "\v", "\u2028", "\u2029", "\t", "\x00", "..", "''", "İ", "NİT", "１２３４５６７", "\u200b",
	"1", "12", "123", "12345", "1234567", "1.012.345.678", "900123456-7", "12345678901", "123456789012345",
	"abc", "de", "é", "Í",
}

func TestScrubTextIsIdempotent(t *testing.T) {
	rng := rand.New(rand.NewPCG(4, 2)) //nolint:gosec // a fixed seed keeps failures reproducible
	for range 20000 {
		var b strings.Builder
		for range 1 + rng.IntN(12) {
			b.WriteString(scrubTokens[rng.IntN(len(scrubTokens))])
		}
		s := b.String()
		checkScrubbed(t, s)
	}
}

// checkScrubbed asserts the two properties the stored and the indexed text
// rely on: scrubbing again changes nothing, and neither does scrubbing the
// normalized form that search indexes (Q-33).
func checkScrubbed(t *testing.T, s string) {
	t.Helper()
	once := ScrubText(s)
	if twice := ScrubText(once); twice != once {
		t.Fatalf("ScrubText not idempotent on %q: once %q, twice %q", s, once, twice)
	}
	n := search.NormalizeText(once)
	if again := ScrubText(n); again != n {
		t.Fatalf("normalizing ScrubText(%q) uncovers a document: %q scrubs to %q", s, n, again)
	}
}

func FuzzScrubText(f *testing.F) {
	for _, s := range scrubTokens {
		f.Add(s + " 1.012.345.678 " + s)
	}
	f.Fuzz(checkScrubbed)
}

func TestTransformKeepsOnlyAllowlistedColumns(t *testing.T) {
	rows := []map[string]any{{
		"id_del_proceso":               "CO1.REQ.1",
		"precio_base":                  json.Number("1000"),
		"urlproceso":                   map[string]any{"url": "https://community.secop.gov.co/x"},
		"nit_del_proveedor_adjudicado": "1012345678",
		"nombre_del_proveedor":         "Persona Natural",
		":id":                          "row-abc",
	}}
	got := transform(DatasetTenders, rows)
	want := map[string]any{
		"id_del_proceso": "CO1.REQ.1",
		"precio_base":    json.Number("1000"),
		"urlproceso":     map[string]any{"url": "https://community.secop.gov.co/x"},
	}
	if len(got) != 1 || !jsonEqual(t, got[0], want) {
		t.Fatalf("transform = %v, want [%v]", got, want)
	}
}

func TestTransformScrubsFreeText(t *testing.T) {
	rows := []map[string]any{{
		"nombre_del_procedimiento":      "Contrato con C.C. 1.098.765.432",
		"descripci_n_del_procedimiento": map[string]any{"text": "C.C. 1098765432"},
		"entidad":                       "ALCALDIA C.C. 1098765432",
	}}
	got := transform(DatasetTenders, rows)[0]
	if got["nombre_del_procedimiento"] != "Contrato con C.C. [DOC]" {
		t.Errorf("title = %q, want the document scrubbed", got["nombre_del_procedimiento"])
	}
	if _, ok := got["descripci_n_del_procedimiento"]; ok {
		t.Error("a free-text column that is not a string must be dropped, not kept unscrubbed")
	}
	if got["entidad"] != "ALCALDIA C.C. 1098765432" {
		t.Errorf("entidad = %q; only the free-text columns of ADR-0004 are scrubbed", got["entidad"])
	}
}

// documentNear is independent of docStart on purpose: a keyword followed
// closely by a long run of digits, whatever ScrubText thinks of it.
var documentNear = regexp.MustCompile(`(?i)(c\.?\s?c|c[eé]dula|nit|documento|identificaci[oó]n)\D{0,20}\d[\d.,]{4,}`)

func TestRecordedPageHasNoDocumentAfterTransform(t *testing.T) {
	rows := recordedRows(t)
	rows[3]["descripci_n_del_procedimiento"] = "Servicios del contratista identificado con C.C. 1.098.765.432 de Pasto"
	for i, row := range transform(DatasetTenders, rows) {
		for col := range freeText {
			if s, _ := row[col].(string); documentNear.MatchString(s) {
				t.Errorf("row %d column %s still has a document: %q", i, col, documentNear.FindString(s))
			}
		}
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "098.765.432") {
			t.Errorf("row %d keeps the injected document: %s", i, b)
		}
	}
}

func TestTransformDropsInvisibleCharactersBeforeScrubbing(t *testing.T) {
	for _, mark := range []string{"\x00", "\u200b", "\u00ad", "\ufeff"} {
		rows := []map[string]any{{"nombre_del_procedimiento": "Contrato C.C. 1012" + mark + "345678 x"}}
		if got := transform(DatasetTenders, rows)[0]["nombre_del_procedimiento"]; got != "Contrato C.C. [DOC] x" {
			t.Errorf("title = %q; %q inside the number must not hide it from the scrub", got, mark)
		}
	}
}

func TestTransformFoldsFullWidthBeforeScrubbing(t *testing.T) {
	rows := []map[string]any{{"nombre_del_procedimiento": "ＣＥＤＵＬＡ　１０１２３４５６７８ y ＣＣ 1012345678"}}
	if got := transform(DatasetTenders, rows)[0]["nombre_del_procedimiento"]; got != "CEDULA　[DOC] y CC [DOC]" {
		t.Errorf("title = %q; a full-width keyword must be recognized as the index will read it", got)
	}
}

func TestTransformScrubsTheLegalSupplierName(t *testing.T) {
	rows := []map[string]any{tenderSupplierRow("900123456", "OBRAS DE C.C. 1012345678 SAS")}
	if got := transform(DatasetTenders, rows)[0]["nombre_del_proveedor"]; got != "OBRAS DE C.C. [DOC] SAS" {
		t.Errorf("name = %q, want the document scrubbed", got)
	}
}

func TestNormalizeDoc(t *testing.T) {
	cases := map[string]string{
		"900.123.456-7":           "900123456",
		"900123456 - 7":           "900123456",
		"900123456\u00a0-\u00a07": "900123456",
		"9001234567":              "9001234567",
		" 1.012.345.678 ":         "1012345678",
		"900-123-456":             "900123456",
		"pa123456":                "PA123456",
		"9９00123456":              "9900123456",
		"No Definido":             "NODEFINIDO",
		"":                        "",
	}
	for in, want := range cases {
		if got := NormalizeDoc(in); got != want {
			t.Errorf("NormalizeDoc(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClassifySupplier(t *testing.T) {
	cases := []struct {
		docType, doc string
		want         catalog.SupplierKind
	}{
		{"NIT", "900123456", catalog.KindLegal},
		{"NIT", "800123456", catalog.KindLegal},
		{"Nit", "900123456-7", catalog.KindLegal},
		{" NIT ", "900.123.456-7", catalog.KindLegal},
		{"NIT", "900.123.456", catalog.KindLegal},
		{"NIT", "700123456", catalog.KindNatural},
		{"NIT", "9001234567", catalog.KindNatural},
		{"NIT", "90012345", catalog.KindNatural},
		{"NIT", "1012345678", catalog.KindNatural},
		{"NIT", "80123456-3", catalog.KindNatural},
		{"Cédula de Ciudadanía", "900123456", catalog.KindNatural},
		{"Cédula de Ciudadanía", "1012345678", catalog.KindNatural},
		{"", "900123456", catalog.KindNatural},
		{"No Definido", "900123456", catalog.KindNatural},
		{"NIT", "No Definido", catalog.KindNatural},
		{"NIT", "", catalog.KindNatural},
		{"NIT", "9OO123456", catalog.KindNatural},
	}
	for _, tc := range cases {
		if got := ClassifySupplier(tc.docType, tc.doc); got != tc.want {
			t.Errorf("ClassifySupplier(%q, %q) = %s, want %s", tc.docType, tc.doc, got, tc.want)
		}
	}
}

// docTokens build random documents and types for the deny-by-default
// property.
var docTokens = []string{"9", "8", "0", "1", "123", "456", ".", "-", " ", "\u00a0", "A", "No Definido", "NIT", "nit", "CC"}

func TestClassifySupplierDeniesByDefault(t *testing.T) {
	rng := rand.New(rand.NewPCG(8, 13)) //nolint:gosec // a fixed seed keeps failures reproducible
	random := func() string {
		var b strings.Builder
		for range rng.IntN(14) {
			b.WriteString(docTokens[rng.IntN(len(docTokens))])
		}
		return b.String()
	}
	for range 50000 {
		docType, doc := random(), random()
		n := NormalizeDoc(doc)
		follows := strings.EqualFold(strings.TrimSpace(docType), "NIT") && len(n) == 9 && strings.Trim(n, "0123456789") == "" && (n[0] == '8' || n[0] == '9')
		if got := ClassifySupplier(docType, doc); got != catalog.KindNatural && !follows {
			t.Fatalf("ClassifySupplier(%q, %q) = %s, but the document does not follow the rule", docType, doc, got)
		}
	}
}

var testKey = []byte("0123456789abcdef0123456789abcdef")

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestPseudonymize(t *testing.T) {
	a := Pseudonymize(testKey, labelNatural, "Cédula de Ciudadanía", "1.012.345.678")
	if !hex64.MatchString(a) {
		t.Fatalf("Pseudonymize = %q, want 64 hexadecimal characters", a)
	}
	if b := Pseudonymize(testKey, labelNatural, "Cédula de Ciudadanía", "1012345678"); b != a {
		t.Errorf("Pseudonymize is not determined by the normalized document: %q and %q", a, b)
	}
	others := []string{
		Pseudonymize(testKey, labelRep, "Cédula de Ciudadanía", "1012345678"),
		Pseudonymize(testKey, labelNatural, "NIT", "1012345678"),
		Pseudonymize(testKey, labelNatural, "Cédula de Ciudadanía", "1012345679"),
		Pseudonymize([]byte("another key of thirty-two bytes!"), labelNatural, "Cédula de Ciudadanía", "1012345678"),
		// The separators keep a part from sliding into the next one.
		Pseudonymize(testKey, labelNatural+"c", "édula de Ciudadanía", "1012345678"),
	}
	for i, o := range others {
		if o == a {
			t.Errorf("variant %d hashes like the original", i)
		}
	}
}

func TestRepID(t *testing.T) {
	for _, filler := range []string{"0", "No Definido", "1234", "12.34", "", "N/A"} {
		if id, ok := RepID(testKey, filler); ok || id != "" {
			t.Errorf("RepID(%q) = %q, %v; a filler makes no representative", filler, id, ok)
		}
	}
	id, ok := RepID(testKey, "52.345.678")
	if !ok || !hex64.MatchString(id) {
		t.Fatalf("RepID = %q, %v; want a 64-hex id", id, ok)
	}
	if id == Pseudonymize(testKey, labelNatural, "", "52345678") {
		t.Error("a representative's id must differ from the pseudonym of the same person as a contractor")
	}
}
