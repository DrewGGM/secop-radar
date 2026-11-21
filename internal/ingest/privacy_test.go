package ingest

import (
	"encoding/json"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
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
	"[DOC]", "(", ")", "Ciudadania",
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
		once := ScrubText(s)
		if twice := ScrubText(once); twice != once {
			t.Fatalf("ScrubText not idempotent on %q: once %q, twice %q", s, once, twice)
		}
	}
}

func FuzzScrubText(f *testing.F) {
	for _, s := range scrubTokens {
		f.Add(s + " 1.012.345.678 " + s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		once := ScrubText(s)
		if twice := ScrubText(once); twice != once {
			t.Fatalf("ScrubText not idempotent on %q: once %q, twice %q", s, once, twice)
		}
	})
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
