package ingest

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"secop-radar/internal/catalog"
	"secop-radar/internal/socrata"
)

// sourceColumns is a literal copy of docs/data-sources.md §4. A leading "*"
// marks the columns transformed in transit, which arrive in T-013.
var sourceColumns = map[Dataset]string{
	DatasetContracts: "id_contrato, referencia_del_contrato, proceso_de_compra, estado_contrato, nombre_entidad, nit_entidad, codigo_entidad, departamento, ciudad, orden, sector, codigo_de_categoria_principal, descripcion_del_proceso, objeto_del_contrato, tipo_de_contrato, modalidad_de_contratacion, justificacion_modalidad_de, fecha_de_firma, fecha_de_inicio_del_contrato, fecha_de_fin_del_contrato, duraci_n_del_contrato, dias_adicionados, valor_del_contrato, origen_de_los_recursos, destino_gasto, es_grupo, es_pyme, urlproceso, ultima_actualizacion, codigo_proveedor, *tipodocproveedor, *documento_proveedor, *proveedor_adjudicado, *nombre_representante_legal, *identificaci_n_representante_legal",
	DatasetTenders:   "id_del_proceso, referencia_del_proceso, id_del_portafolio, entidad, nit_entidad, codigo_entidad, departamento_entidad, ciudad_entidad, ordenentidad, nombre_del_procedimiento, descripci_n_del_procedimiento, fase, estado_del_procedimiento, estado_resumen, modalidad_de_contratacion, precio_base, duracion, unidad_de_duracion, fecha_de_publicacion_del, fecha_de_ultima_publicaci, fecha_de_recepcion_de, fecha_de_apertura_de_respuesta, proveedores_invitados, respuestas_al_procedimiento, proveedores_unicos_con, numero_de_lotes, adjudicado, id_adjudicacion, fecha_adjudicacion, valor_total_adjudicacion, codigo_principal_de_categoria, categorias_adicionales, tipo_de_contrato, subtipo_de_contrato, urlproceso, codigoproveedor, *nit_del_proveedor_adjudicado, *nombre_del_proveedor",
	DatasetBids:      "id_procedimiento, fecha_publicaci_n, nit_entidad, codigo_entidad, codigo_proveedor, *nit_proveedor, *proveedor",
	DatasetSuppliers: "codigo, es_entidad, es_grupo, esta_activa, fecha_creacion, codigo_categoria_principal, descripcion_categoria_principal, departamento, municipio, tipo_empresa, espyme, *nit, *nombre, *nombre_representante_legal, *n_mero_doc_representante_legal",
}

// untransformed drops the starred columns from a §4 list.
func untransformed(literal string) []string {
	var plain []string
	for c := range strings.SplitSeq(literal, ", ") {
		if !strings.HasPrefix(c, "*") {
			plain = append(plain, c)
		}
	}
	return plain
}

func TestAllowlist(t *testing.T) {
	for d, literal := range sourceColumns {
		plain := untransformed(literal)
		got := Allowlist(d)
		for _, c := range got {
			if !slices.Contains(plain, c) {
				t.Errorf("Allowlist(%s) has %q, which is not an unstarred column of data-sources.md §4", d, c)
			}
		}
		if d == DatasetTenders && !slices.Equal(got, plain) {
			t.Errorf("Allowlist(tenders) = %v, want §4 without starred columns %v", got, plain)
		}
	}
	if Allowlist("unknown") != nil {
		t.Error("Allowlist of an unknown dataset must be nil")
	}
}

func TestAllowlistReturnsCopy(t *testing.T) {
	Allowlist(DatasetTenders)[0] = "n_mero_de_cuenta"
	if Allowlist(DatasetTenders)[0] != "id_del_proceso" {
		t.Fatal("a caller widened the shared allowlist")
	}
}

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
	"No.", "N°", "nº", "número", " ", "  ", ".", ",", "-", " - ", ":", "#", "\n", "[DOC]", "(", ")",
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

// documentNear is independent of docPattern on purpose: a keyword followed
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

func recordedRows(t *testing.T) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "socrata", "tenders_page.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Rows []map[string]any `json:"rows"`
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&recorded); err != nil {
		t.Fatal(err)
	}
	if len(recorded.Rows) < 10 {
		t.Fatalf("recorded page has %d rows, want a real page", len(recorded.Rows))
	}
	return recorded.Rows
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if err := errors.Join(errA, errB); err != nil {
		t.Fatal(err)
	}
	return string(ja) == string(jb)
}

func TestMapTender(t *testing.T) {
	row := map[string]any{
		"id_del_proceso": "CO1.REQ.42", "id_del_portafolio": "CO1.BDOS.7",
		"entidad": "ALCALDIA DE PASTO", "nit_entidad": "891280000", "codigo_entidad": json.Number("700694045"),
		"departamento_entidad": "Nariño", "ciudad_entidad": "Pasto", "ordenentidad": "Territorial",
		"nombre_del_procedimiento": "Obra\x00 vial", "descripci_n_del_procedimiento": "Pavimentación",
		"modalidad_de_contratacion": "Licitación pública", "precio_base": "21200000.5",
		"fecha_de_publicacion_del": "2026-11-18T12:38:03.323", "fecha_de_recepcion_de": "2026-11-20T18:00:00.000",
		"fecha_de_ultima_publicaci": "2026-11-19T08:00:00", "codigo_principal_de_categoria": "V1.82141500",
		"proveedores_unicos_con": json.Number("3"), "adjudicado": "Si",
		"urlproceso": map[string]any{"url": "https://community.secop.gov.co/Public/Tendering/x"},
	}
	tender, buyer, err := mapTender(row)
	if err != nil {
		t.Fatalf("mapTender: %v", err)
	}
	price, bidders, awarded := 21200000.5, 3, true
	minus5 := time.FixedZone("", -5*60*60) // the source's wall clock is Bogotá's
	published := time.Date(2026, 11, 18, 12, 38, 3, 323e6, minus5)
	due := time.Date(2026, 11, 20, 18, 0, 0, 0, minus5)
	updated := time.Date(2026, 11, 19, 8, 0, 0, 0, minus5)
	want := catalog.Tender{
		TenderID: "CO1.REQ.42", PortfolioID: "CO1.BDOS.7", BuyerID: "700694045",
		Title: "Obra vial", Description: "Pavimentación", Method: "Licitación pública",
		BasePrice: &price, PublishedAt: &published, BidsDueAt: &due, UNSPSC: "82141500",
		UniqueBidders: &bidders, Awarded: &awarded,
		URL: "https://community.secop.gov.co/Public/Tendering/x", SourceUpdatedAt: &updated,
	}
	if !jsonEqual(t, tender, want) {
		t.Errorf("tender = %+v, want %+v", tender, want)
	}
	wantBuyer := catalog.Buyer{BuyerID: "700694045", NIT: "891280000", Name: "ALCALDIA DE PASTO", Department: "Nariño", City: "Pasto", Level: "Territorial"}
	if buyer != wantBuyer {
		t.Errorf("buyer = %+v, want %+v", buyer, wantBuyer)
	}
}

func TestMapTenderLeavesUnknownValuesEmpty(t *testing.T) {
	tender, buyer, err := mapTender(map[string]any{
		"id_del_proceso":                "CO1.REQ.1",
		"codigo_principal_de_categoria": "UNSPECIFIED",
		"urlproceso":                    map[string]any{"url": "javascript://community.secop.gov.co/%0Aalert(1)"},
		"adjudicado":                    "No",
	})
	if err != nil {
		t.Fatalf("mapTender: %v", err)
	}
	if tender.UNSPSC != "" || tender.URL != "" || tender.BasePrice != nil || tender.PublishedAt != nil || tender.BuyerID != "" {
		t.Errorf("tender = %+v, want unknown values empty", tender)
	}
	if tender.Awarded == nil || *tender.Awarded {
		t.Errorf("Awarded = %v, want false", tender.Awarded)
	}
	if buyer != (catalog.Buyer{}) {
		t.Errorf("buyer = %+v, want none without codigo_entidad", buyer)
	}
}

func TestMapTenderRejectsInvalidRows(t *testing.T) {
	for name, row := range map[string]map[string]any{
		"missing id":     {"entidad": "X"},
		"bad date":       {"id_del_proceso": "CO1.REQ.1", "fecha_de_recepcion_de": "mañana"},
		"bad number":     {"id_del_proceso": "CO1.REQ.1", "precio_base": "mucho"},
		"fractional int": {"id_del_proceso": "CO1.REQ.1", "proveedores_unicos_con": json.Number("1.5")},
		"bad awarded":    {"id_del_proceso": "CO1.REQ.1", "adjudicado": "Quizás"},
	} {
		if _, _, err := mapTender(row); err == nil {
			t.Errorf("%s: mapTender accepted %v", name, row)
		}
	}
}

func TestRawPagesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	pages := map[int][]map[string]any{
		0:      {{"id_del_proceso": "a", "precio_base": json.Number("1")}, {"id_del_proceso": "b"}},
		50000:  {{"id_del_proceso": "c"}},
		100000: {{"id_del_proceso": "d", "urlproceso": map[string]any{"url": "https://x.example"}}},
	}
	for offset, rows := range pages {
		if err := writeRawPage(dir, offset, rows); err != nil {
			t.Fatalf("writeRawPage: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "50000.ndjson.gz")); err != nil {
		t.Fatalf("raw file not named by offset: %v", err)
	}
	var got []socrata.Page
	for p, err := range rawPages(dir) {
		if err != nil {
			t.Fatalf("rawPages: %v", err)
		}
		got = append(got, p)
	}
	want := []socrata.Page{{Offset: 0, Rows: pages[0]}, {Offset: 2, Rows: pages[50000]}, {Offset: 3, Rows: pages[100000]}}
	if !jsonEqual(t, got, want) {
		t.Fatalf("rawPages = %v, want %v", got, want)
	}
}

func TestRawPagesReportsBrokenDirectory(t *testing.T) {
	// halfBroken has a good page before the broken one: the error must still
	// surface after the first page was yielded.
	halfBroken, notGzip := t.TempDir(), t.TempDir()
	if err := writeRawPage(halfBroken, 0, nil); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{halfBroken, notGzip} {
		if err := os.WriteFile(filepath.Join(dir, "1.ndjson.gz"), []byte("not gzip"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{t.TempDir(), halfBroken, notGzip} {
		var failed bool
		for _, err := range rawPages(dir) {
			failed = failed || err != nil
		}
		if !failed {
			t.Errorf("rawPages(%s) reported no error", dir)
		}
	}
	if err := writeRawPage(filepath.Join(notGzip, "1.ndjson.gz"), 0, nil); err == nil {
		t.Error("writeRawPage wrote under a regular file")
	}
}

func TestTendersQuery(t *testing.T) {
	since := time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC)
	q := tendersQuery("p6dx-8zbt", since)
	if q.Dataset != "p6dx-8zbt" || q.Order != "id_del_proceso" || !slices.Equal(q.Select, Allowlist(DatasetTenders)) {
		t.Errorf("query = %+v", q)
	}
	if want := "fecha_de_ultima_publicaci >= '2026-11-18T00:00:00'"; q.Where != want {
		t.Errorf("Where = %q, want %q (source dates are Bogotá local time)", q.Where, want)
	}
}

func TestRunRejectsInvalidOptions(t *testing.T) {
	ok := Deps{Socrata: socrata.New(socrata.Options{BaseURL: "https://www.datos.gov.co"}), RawDir: t.TempDir()}
	ok.Config.Datasets = map[string]string{"tenders": "p6dx-8zbt"}
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	noRaw, noSource := ok, ok
	noRaw.RawDir = ""
	noSource.Socrata = nil
	for name, c := range map[string]struct {
		d Deps
		o Options
	}{
		"unsupported dataset": {ok, Options{Dataset: DatasetContracts, Since: since}},
		"missing since":       {ok, Options{Dataset: DatasetTenders}},
		"missing raw dir":     {noRaw, Options{Dataset: DatasetTenders, Since: since}},
		"missing client":      {noSource, Options{Dataset: DatasetTenders, Since: since}},
	} {
		if _, err := Run(t.Context(), c.d, c.o); err == nil {
			t.Errorf("%s: Run accepted the options", name)
		}
	}
}
