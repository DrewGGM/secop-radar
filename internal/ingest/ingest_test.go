package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"secop-radar/internal/catalog"
	"secop-radar/internal/socrata"
)

// sourceColumns is a literal copy of docs/data-sources.md §4. A leading "*"
// marks the columns transformed in transit.
var sourceColumns = map[Dataset]string{
	DatasetContracts: "id_contrato, referencia_del_contrato, proceso_de_compra, estado_contrato, nombre_entidad, nit_entidad, codigo_entidad, departamento, ciudad, orden, sector, codigo_de_categoria_principal, descripcion_del_proceso, objeto_del_contrato, tipo_de_contrato, modalidad_de_contratacion, justificacion_modalidad_de, fecha_de_firma, fecha_de_inicio_del_contrato, fecha_de_fin_del_contrato, duraci_n_del_contrato, dias_adicionados, valor_del_contrato, origen_de_los_recursos, destino_gasto, es_grupo, es_pyme, urlproceso, ultima_actualizacion, codigo_proveedor, *tipodocproveedor, *documento_proveedor, *proveedor_adjudicado, *nombre_representante_legal, *identificaci_n_representante_legal",
	DatasetTenders:   "id_del_proceso, referencia_del_proceso, id_del_portafolio, entidad, nit_entidad, codigo_entidad, departamento_entidad, ciudad_entidad, ordenentidad, nombre_del_procedimiento, descripci_n_del_procedimiento, fase, estado_del_procedimiento, estado_resumen, modalidad_de_contratacion, precio_base, duracion, unidad_de_duracion, fecha_de_publicacion_del, fecha_de_ultima_publicaci, fecha_de_recepcion_de, fecha_de_apertura_de_respuesta, proveedores_invitados, respuestas_al_procedimiento, proveedores_unicos_con, numero_de_lotes, adjudicado, id_adjudicacion, fecha_adjudicacion, valor_total_adjudicacion, codigo_principal_de_categoria, categorias_adicionales, tipo_de_contrato, subtipo_de_contrato, urlproceso, codigoproveedor, *nit_del_proveedor_adjudicado, *nombre_del_proveedor",
	DatasetBids:      "id_procedimiento, fecha_publicaci_n, nit_entidad, codigo_entidad, codigo_proveedor, *nit_proveedor, *proveedor",
	DatasetSuppliers: "codigo, es_entidad, es_grupo, esta_activa, fecha_creacion, codigo_categoria_principal, descripcion_categoria_principal, departamento, municipio, tipo_empresa, espyme, *nit, *nombre, *nombre_representante_legal, *n_mero_doc_representante_legal",
}

// columns splits a §4 list into its columns, without the stars, and the
// starred ones.
func columns(literal string) (all, starred []string) {
	for c := range strings.SplitSeq(literal, ", ") {
		if name, ok := strings.CutPrefix(c, "*"); ok {
			starred = append(starred, name)
			c = name
		}
		all = append(all, c)
	}
	return all, starred
}

// transformedInTransit are the starred columns that supplierColumns protects.
func transformedInTransit(d Dataset) []string {
	c, ok := supplierColumns[d]
	if !ok {
		return nil
	}
	return []string{c.doc, c.name}
}

func TestAllowlist(t *testing.T) {
	for d, literal := range sourceColumns {
		all, starred := columns(literal)
		got := Allowlist(d)
		for _, c := range got {
			if !slices.Contains(all, c) {
				t.Errorf("Allowlist(%s) has %q, which is not a column of data-sources.md §4", d, c)
			}
			if slices.Contains(starred, c) && !slices.Contains(transformedInTransit(d), c) {
				t.Errorf("Allowlist(%s) has the starred column %q, which nothing transforms in transit", d, c)
			}
		}
		if d == DatasetTenders && !slices.Equal(got, all) {
			t.Errorf("Allowlist(tenders) = %v, want all of §4 %v", got, all)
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
	if q.Dataset != "p6dx-8zbt" || q.Order != "id_del_proceso,:id" || !slices.Equal(q.Select, Allowlist(DatasetTenders)) {
		t.Errorf("query = %+v", q)
	}
	if want := "fecha_de_ultima_publicaci >= '2026-11-18T00:00:00'"; q.Where != want {
		t.Errorf("Where = %q, want %q (source dates are Bogotá local time)", q.Where, want)
	}
}

func TestRunRejectsInvalidOptions(t *testing.T) {
	ok := Deps{Socrata: socrata.New(socrata.Options{BaseURL: "https://www.datos.gov.co"}), RawDir: t.TempDir()}
	ok.Config.Datasets = map[string]string{"tenders": "p6dx-8zbt"}
	ok.Config.PseudonymKey = testKey
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	noRaw, noSource, noKey, shortKey := ok, ok, ok, ok
	noRaw.RawDir = ""
	noSource.Socrata = nil
	noKey.Config.PseudonymKey = nil
	shortKey.Config.PseudonymKey = testKey[:16]
	for name, c := range map[string]struct {
		d Deps
		o Options
	}{
		"unsupported dataset": {ok, Options{Dataset: DatasetContracts, Since: since}},
		"missing since":       {ok, Options{Dataset: DatasetTenders}},
		"missing raw dir":     {noRaw, Options{Dataset: DatasetTenders, Since: since}},
		"missing client":      {noSource, Options{Dataset: DatasetTenders, Since: since}},
		"missing key":         {noKey, Options{Dataset: DatasetTenders, Since: since}},
		"short key":           {shortKey, Options{Dataset: DatasetTenders, Since: since}},
	} {
		if _, err := Run(t.Context(), c.d, c.o); err == nil {
			t.Errorf("%s: Run accepted the options", name)
		}
	}
}

func TestAwardedSupplier(t *testing.T) {
	yes, no := true, false
	legalRow := map[string]any{"codigoproveedor": "700000102", "nit_del_proveedor_adjudicado": "900123456", "nombre_del_proveedor": "OBRAS SAS"}
	with := func(k, v string) map[string]any {
		r := maps.Clone(legalRow)
		r[k] = v
		return r
	}
	pseud := strings.Repeat("ab", 32)
	cases := []struct {
		name    string
		row     map[string]any
		awarded *bool
		want    *catalog.Supplier
	}{
		{"legal", legalRow, &yes, &catalog.Supplier{SupplierID: "700000102", Kind: catalog.KindLegal, DocKey: "900123456", Name: ptrTo("OBRAS SAS")}},
		{"legal without a name", with("nombre_del_proveedor", "No Definido"), &yes, &catalog.Supplier{SupplierID: "700000102", Kind: catalog.KindLegal, DocKey: "900123456"}},
		{"natural", with("nit_del_proveedor_adjudicado", pseudonymPrefix+pseud), &yes, &catalog.Supplier{SupplierID: "700000102", Kind: catalog.KindNatural, DocKey: pseud}},
		{"not awarded", legalRow, &no, nil},
		{"award unknown", legalRow, nil, nil},
		{"code undefined", with("codigoproveedor", "No Definido"), &yes, nil},
		{"document dropped by transform", map[string]any{"codigoproveedor": "700000102"}, &yes, nil},
	}
	for _, tc := range cases {
		got, ok := awardedSupplier(tc.row, catalog.Tender{Awarded: tc.awarded})
		if ok != (tc.want != nil) || (ok && !jsonEqual(t, got, *tc.want)) {
			t.Errorf("%s: awardedSupplier = %+v, %v; want %+v", tc.name, got, ok, tc.want)
		}
	}
}

func ptrTo[T any](v T) *T { return &v }

func TestClassifySample(t *testing.T) {
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		rows := []map[string]string{
			{"nit_del_proveedor_adjudicado": "900.123.456-7", "nombre_del_proveedor": "OBRAS SAS"},
			{"nit_del_proveedor_adjudicado": "1012345678", "nombre_del_proveedor": "PERSONA NATURAL"},
			{"nit_del_proveedor_adjudicado": "0", "nombre_del_proveedor": "RELLENO"},
			{"nit_del_proveedor_adjudicado": "800123456", "nombre_del_proveedor": "SUMINISTROS LTDA"},
			{"nit_del_proveedor_adjudicado": "900123456", "nombre_del_proveedor": "OBRAS SAS"},
			{"nit_del_proveedor_adjudicado": "830123456", "nombre_del_proveedor": "TERCERA SAS"},
		}
		if err := json.NewEncoder(w).Encode(rows); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	var out bytes.Buffer
	st, err := ClassifySample(t.Context(), socrata.New(socrata.Options{BaseURL: srv.URL}), "p6dx-8zbt", 2, &out)
	if err != nil {
		t.Fatal(err)
	}
	if st != (SampleStats{Seen: 3, Legal: 2}) {
		t.Errorf("stats = %+v, want 3 distinct real documents read and 2 legal", st)
	}
	if want := "  1  OBRAS SAS\n  2  SUMINISTROS LTDA\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
	if len(queries) != 1 || queries[0].Get("$select") != "nit_del_proveedor_adjudicado,nombre_del_proveedor" ||
		!strings.Contains(queries[0].Get("$where"), "adjudicado = 'Si'") {
		t.Errorf("queries = %v", queries)
	}
}

func tenderSupplierRow(doc, name string) map[string]any {
	return map[string]any{"id_del_proceso": "CO1.REQ.1", "nit_del_proveedor_adjudicado": doc, "nombre_del_proveedor": name}
}

func TestPseudonymizeSupplierColumns(t *testing.T) {
	natural := pseudonymPrefix + Pseudonymize(testKey, labelNatural, naturalDocType, "1012345678")
	cases := []struct {
		name     string
		doc      string
		key      []byte
		wantDoc  any
		wantName any
	}{
		{"legal keeps its NIT and name", "900.123.456-7", testKey, "900123456", "Obras SAS"},
		{"natural becomes a pseudonym without name", "1.012.345.678", testKey, natural, nil},
		{"natural without key is dropped", "1012345678", nil, nil, nil},
		{"legal needs no key", "900123456", nil, "900123456", "Obras SAS"},
		{"filler is dropped", "No Definido", testKey, nil, nil},
		{"zero is dropped", "0", testKey, nil, nil},
		{"a pseudonym from a raw file stays", natural, nil, natural, nil},
		{"and is not hashed again", natural, testKey, natural, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := []map[string]any{tenderSupplierRow(tc.doc, "Obras SAS")}
			got := transform(DatasetTenders, pseudonymize(DatasetTenders, in, tc.key))[0]
			if got["nit_del_proveedor_adjudicado"] != tc.wantDoc || got["nombre_del_proveedor"] != tc.wantName {
				t.Errorf("row = %v, want doc %v and name %v", got, tc.wantDoc, tc.wantName)
			}
			if in[0]["nit_del_proveedor_adjudicado"] != tc.doc {
				t.Error("pseudonymize modified its input")
			}
			if again := transform(DatasetTenders, []map[string]any{got})[0]; !jsonEqual(t, again, got) {
				t.Errorf("reloading the raw row gives %v, want %v unchanged", again, got)
			}
		})
	}
}

func TestTransformDropsSupplierNotPseudonymized(t *testing.T) {
	for _, doc := range []string{"1012345678", "900.123.456", "nat:1234", "nat:" + strings.Repeat("A", 64), "800123456 "} {
		got := transform(DatasetTenders, []map[string]any{tenderSupplierRow(doc, "Nombre")})[0]
		if _, ok := got["nit_del_proveedor_adjudicado"]; ok {
			t.Errorf("transform kept the document %q, which is not in storable form", doc)
		}
		if _, ok := got["nombre_del_proveedor"]; ok {
			t.Errorf("transform kept the name next to the document %q", doc)
		}
	}
	pseud := pseudonymPrefix + strings.Repeat("ab", 32)
	got := transform(DatasetTenders, []map[string]any{tenderSupplierRow(pseud, "Nombre")})[0]
	if _, hasName := got["nombre_del_proveedor"]; got["nit_del_proveedor_adjudicado"] != pseud || hasName {
		t.Errorf("row = %v; a pseudonym is kept, without the name", got)
	}
}
