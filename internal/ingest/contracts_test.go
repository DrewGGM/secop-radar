package ingest

import (
	"slices"
	"strings"
	"testing"
	"time"

	"secop-radar/internal/catalog"
)

// contractRow is a contracts row from the API; with sets more columns.
func contractRow(docType, doc string, with map[string]any) map[string]any {
	row := map[string]any{
		"id_contrato": "CO1.PCCNTR.1", "proceso_de_compra": "CO1.BDOS.1", "codigo_entidad": "700000001",
		"nombre_entidad": "ALCALDIA DE PRUEBA", "codigo_proveedor": "700000201",
		"tipodocproveedor": docType, "documento_proveedor": doc, "proveedor_adjudicado": "PERSONA DE PRUEBA",
		"nombre_representante_legal": "REPRESENTANTE DE PRUEBA", "identificaci_n_representante_legal": "79.555.444",
		"objeto_del_contrato": "Prestación de servicios", "ultima_actualizacion": "2026-12-01T10:00:00.000",
	}
	for k, v := range with {
		row[k] = v
	}
	return row
}

func storeContract(row map[string]any, key []byte) map[string]any {
	return transform(DatasetContracts, pseudonymize(DatasetContracts, []map[string]any{row}, key))[0]
}

func TestPseudonymizeContractColumns(t *testing.T) {
	natural := pseudonymPrefix + Pseudonymize(testKey, labelNatural, naturalDocType, "1012345678")
	repID, _ := RepID(testKey, "79555444")
	rep := repPrefix + repID
	cases := []struct {
		name                    string
		docType, doc            string
		key                     []byte
		wantDoc, wantName       any
		wantRepDoc, wantRepName any
	}{
		{"legal keeps NIT, name and representative", "NIT", "900.123.456-7", testKey, "900123456", "PERSONA DE PRUEBA", rep, "REPRESENTANTE DE PRUEBA"},
		{"natural keeps no name and no representative", "Cédula de Ciudadanía", "1.012.345.678", testKey, natural, nil, nil, nil},
		{"a NIT-shaped cédula is natural", "Cédula de Ciudadanía", "900123456", testKey, pseudonymPrefix + Pseudonymize(testKey, labelNatural, naturalDocType, "900123456"), nil, nil, nil},
		{"unknown type is natural", "No Definido", "900123456", testKey, pseudonymPrefix + Pseudonymize(testKey, labelNatural, naturalDocType, "900123456"), nil, nil, nil},
		{"legal without key keeps no clear representative", "NIT", "900123456", nil, "900123456", "PERSONA DE PRUEBA", nil, nil},
		{"filler supplier keeps nothing", "NIT", "No Definido", testKey, nil, nil, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := contractRow(tc.docType, tc.doc, nil)
			got := storeContract(in, tc.key)
			if got["documento_proveedor"] != tc.wantDoc || got["proveedor_adjudicado"] != tc.wantName ||
				got["identificaci_n_representante_legal"] != tc.wantRepDoc || got["nombre_representante_legal"] != tc.wantRepName {
				t.Errorf("row = %v", got)
			}
			if in["documento_proveedor"] != tc.doc {
				t.Error("pseudonymize modified its input")
			}
			if again := storeContract(got, nil); !jsonEqual(t, again, got) {
				t.Errorf("reloading the raw row gives %v, want %v unchanged", again, got)
			}
		})
	}
}

func TestPseudonymizeDropsFillerRepresentative(t *testing.T) {
	for _, filler := range []string{"0", "No Definido", "1234"} {
		got := storeContract(contractRow("NIT", "900123456", map[string]any{"identificaci_n_representante_legal": filler}), testKey)
		if _, ok := got["identificaci_n_representante_legal"]; ok {
			t.Errorf("%q: the filler representative was kept", filler)
		}
		if _, ok := got["nombre_representante_legal"]; ok {
			t.Errorf("%q: the name of a representative without id was kept", filler)
		}
	}
}

func TestTransformDropsRepresentativeNotPseudonymized(t *testing.T) {
	for _, rep := range []string{"79555444", "rep:1234", "nat:" + strings.Repeat("ab", 32)} {
		got := transform(DatasetContracts, []map[string]any{contractRow("NIT", "900123456", map[string]any{"identificaci_n_representante_legal": rep})})[0]
		if _, ok := got["identificaci_n_representante_legal"]; ok {
			t.Errorf("transform kept the representative %q, which is not in storable form", rep)
		}
	}
	stored := repPrefix + strings.Repeat("ab", 32)
	natural := pseudonymPrefix + strings.Repeat("cd", 32)
	got := transform(DatasetContracts, []map[string]any{contractRow("Cédula de Ciudadanía", natural, map[string]any{"identificaci_n_representante_legal": stored})})[0]
	if _, ok := got["identificaci_n_representante_legal"]; ok {
		t.Error("transform kept a representative of a natural person")
	}
}

func TestPseudonymizeStripsTheNaturalSupplierFromFreeText(t *testing.T) {
	row := contractRow("Cédula de Ciudadanía", "1012345678", map[string]any{
		"proveedor_adjudicado":    "Juan  Pérez Gómez",
		"objeto_del_contrato":     "Contrato con JUAN PÉREZ GÓMEZ, documento sin palabra clave 1.012.345.678 y año 2026",
		"descripcion_del_proceso": "Pago a 1012345678; otro número 10123456789",
	})
	got := storeContract(row, testKey)
	if want := "Contrato con [NOMBRE], documento sin palabra clave [DOC] y año 2026"; got["objeto_del_contrato"] != want {
		t.Errorf("object = %q, want %q", got["objeto_del_contrato"], want)
	}
	if want := "Pago a [DOC]; otro número 10123456789"; got["descripcion_del_proceso"] != want {
		t.Errorf("description = %q, want %q", got["descripcion_del_proceso"], want)
	}
	legal := storeContract(contractRow("NIT", "900123456", map[string]any{"objeto_del_contrato": "Obra de PERSONA DE PRUEBA 900123456"}), testKey)
	if legal["objeto_del_contrato"] != "Obra de PERSONA DE PRUEBA 900123456" {
		t.Errorf("a legal supplier's name and NIT were stripped: %q", legal["objeto_del_contrato"])
	}
}

func TestMapContract(t *testing.T) {
	row := storeContract(contractRow("NIT", "900123456", map[string]any{
		"valor_del_contrato": "99999999999999.99", "fecha_de_firma": "2026-11-30T00:00:00.000",
		"codigo_de_categoria_principal": "V1.80111600", "es_pyme": "Si", "modalidad_de_contratacion": "Contratación directa",
		"urlproceso": map[string]any{"url": "https://community.secop.gov.co/x"},
	}), testKey)
	m, err := mapContracts([]map[string]any{row})
	if err != nil {
		t.Fatal(err)
	}
	k := m.contracts[0]
	repID, _ := RepID(testKey, "79555444")
	signed := time.Date(2026, 11, 30, 0, 0, 0, 0, bogota)
	updated := time.Date(2026, 12, 1, 10, 0, 0, 0, bogota)
	want := catalog.Contract{
		ContractID: "CO1.PCCNTR.1", PortfolioID: "CO1.BDOS.1", BuyerID: "700000001", SupplierID: "700000201",
		RepID: repID, Object: "Prestación de servicios", Method: "Contratación directa", Value: ptrTo("99999999999999.99"),
		SignedAt: &signed, UNSPSC: "80111600", URL: "https://community.secop.gov.co/x", SourceUpdatedAt: &updated,
	}
	if !jsonEqual(t, k, want) {
		t.Errorf("contract = %+v, want %+v", k, want)
	}
	sme := true
	wantSupplier := catalog.Supplier{SupplierID: "700000201", Kind: catalog.KindLegal, DocKey: "900123456", Name: ptrTo("PERSONA DE PRUEBA"), IsSME: &sme}
	if len(m.suppliers) != 1 || !jsonEqual(t, m.suppliers[0], wantSupplier) {
		t.Errorf("suppliers = %+v", m.suppliers)
	}
	if len(m.reps) != 1 || m.reps[0] != (catalog.LegalRep{RepID: repID, Name: "REPRESENTANTE DE PRUEBA"}) {
		t.Errorf("reps = %+v", m.reps)
	}
	wantLinks := []catalog.SupplierRep{{SupplierID: "700000201", RepID: repID, SeenAt: signed}}
	if !jsonEqual(t, m.links, wantLinks) || !jsonEqual(t, m.buyers, []catalog.Buyer{{BuyerID: "700000001", Name: "ALCALDIA DE PRUEBA"}}) {
		t.Errorf("links = %+v, buyers = %+v; want one link on the signing date and the buyer", m.links, m.buyers)
	}
}

func TestMapContractOfANaturalPerson(t *testing.T) {
	m, err := mapContracts([]map[string]any{storeContract(contractRow("Cédula de Ciudadanía", "1012345678", nil), testKey)})
	if err != nil {
		t.Fatal(err)
	}
	if sp := m.suppliers[0]; sp.Kind != catalog.KindNatural || sp.Name != nil || len(sp.DocKey) != 64 {
		t.Errorf("supplier = %+v, want a natural pseudonym without name", sp)
	}
	if m.contracts[0].RepID != "" || len(m.reps) != 0 || len(m.links) != 0 {
		t.Errorf("a natural person got a representative: %+v", m)
	}
}

func TestMapContractRejectsInvalidValues(t *testing.T) {
	for col, bad := range map[string]string{"valor_del_contrato": "1e9", "fecha_de_firma": "30/11/2026", "ultima_actualizacion": "ayer"} {
		row := storeContract(contractRow("NIT", "900123456", map[string]any{col: bad}), testKey)
		_, err := mapContracts([]map[string]any{row})
		if err == nil || !strings.Contains(err.Error(), col) || strings.Contains(err.Error(), bad) {
			t.Errorf("%s=%q: err = %v, want one naming the column and not the value", col, bad, err)
		}
	}
	if _, err := mapContracts([]map[string]any{{"objeto_del_contrato": "x"}}); err == nil {
		t.Error("a row without id_contrato was accepted")
	}
}

// keysetRow is a tenders row as the API sends it to a keyset walk.
func keysetRow(id, sysID, at string) map[string]any {
	row := map[string]any{"id_del_proceso": id, ":id": sysID}
	if at != "" {
		row["fecha_de_ultima_publicaci"] = at
	}
	return row
}

func walk(t *testing.T, src *scriptedSource, size int) ([]string, error) {
	t.Helper()
	k := newKeyset(DatasetTenders, "p6dx-8zbt", time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC))
	k.query.PageSize = size
	var ids []string
	for p, err := range keysetPages(t.Context(), src.start(t), k) {
		if err != nil {
			return ids, err
		}
		for _, r := range p.Rows {
			ids = append(ids, r[":id"].(string))
		}
	}
	return ids, nil
}

func TestKeysetWalksDatedThenUndatedRows(t *testing.T) {
	t1, t2 := "2026-11-20T00:00:00.000", "2026-11-21T00:00:00.000"
	src := &scriptedSource{pages: [][]map[string]any{
		{keysetRow("P1", "r1", t1), keysetRow("P2", "r2", t2)},
		// r2 is read again at its date, and r3 shares it.
		{keysetRow("P2", "r2", t2), keysetRow("P3", "r3", t2)},
		{keysetRow("P3", "r3", t2)},
		{keysetRow("P4", "r4", ""), keysetRow("P4", "r5", "")},
		// The repeated process id is told apart by the system id.
		{keysetRow("P4", "r5", ""), keysetRow("P5", "r6", "")},
		{keysetRow("P5", "r6", "")},
	}}
	ids, err := walk(t, src, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"r1", "r2", "r3", "r4", "r5", "r6"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	want := []string{
		"fecha_de_ultima_publicaci IS NOT NULL AND fecha_de_ultima_publicaci >= '2026-11-18T00:00:00.000'",
		"fecha_de_ultima_publicaci IS NOT NULL AND fecha_de_ultima_publicaci >= '" + t2 + "'",
		"fecha_de_ultima_publicaci IS NOT NULL AND fecha_de_ultima_publicaci >= '" + t2 + "'",
		"fecha_de_ultima_publicaci IS NULL",
		"fecha_de_ultima_publicaci IS NULL AND id_del_proceso >= 'P4'",
		"fecha_de_ultima_publicaci IS NULL AND id_del_proceso >= 'P5'",
	}
	if got := src.wheres(); !slices.Equal(got, want) {
		t.Errorf("where clauses = %q, want %q", got, want)
	}
	if q := src.queries[0]; q.Get("$order") != "fecha_de_ultima_publicaci,:id" || q.Get("$offset") != "0" ||
		!strings.HasSuffix(q.Get("$select"), ",nombre_del_proveedor,:id") {
		t.Errorf("first query = %v", q)
	}
	if got := src.queries[3].Get("$order"); got != "id_del_proceso,:id" {
		t.Errorf("undated order = %q", got)
	}
}

func TestKeysetFailsWithoutProgress(t *testing.T) {
	at := "2026-11-20T00:00:00.000"
	full := []map[string]any{keysetRow("P1", "r1", at), keysetRow("P2", "r2", at)}
	src := &scriptedSource{pages: [][]map[string]any{full, full}}
	if _, err := walk(t, src, 2); err == nil || !strings.Contains(err.Error(), "more than 2 rows share") {
		t.Errorf("err = %v, want the page of tied dates reported", err)
	}
}

func TestKeysetRejectsRowsWithoutKeys(t *testing.T) {
	for name, row := range map[string]map[string]any{
		"no date in the dated phase": keysetRow("P1", "r1", ""),
		"no system id":               {"id_del_proceso": "P1", "fecha_de_ultima_publicaci": "2026-11-20T00:00:00.000"},
	} {
		src := &scriptedSource{pages: [][]map[string]any{{row}}}
		if _, err := walk(t, src, 2); err == nil {
			t.Errorf("%s: the walk accepted the row", name)
		}
	}
}

func TestKeysetSelectsTheContractIDOnce(t *testing.T) {
	k := newKeyset(DatasetContracts, "jbjy-vk9h", time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC))
	if !slices.Equal(k.query.Select, Allowlist(DatasetContracts)) {
		t.Errorf("select = %v, want the allowlist, whose id_contrato breaks ties", k.query.Select)
	}
	if q := k.next(); q.Order != "ultima_actualizacion,id_contrato" {
		t.Errorf("order = %q", q.Order)
	}
}

func TestStripFromFreeTextSeesThroughInvisiblesAndAccents(t *testing.T) {
	row := contractRow("Cédula de Ciudadanía", "1012345678", map[string]any{
		"proveedor_adjudicado":    "ANA PÉREZ",
		"objeto_del_contrato":     "Pago a 1012\u00AD345678 de Ana Perez; mañana y ANAPEREZ quedan",
		"referencia_del_contrato": "CPS-01 ANA\u200BPEREZ 1012345678",
	})
	got := storeContract(row, testKey)
	if want := "Pago a [DOC] de [NOMBRE]; mañana y [NOMBRE] quedan"; got["objeto_del_contrato"] != want {
		t.Errorf("object = %q, want %q", got["objeto_del_contrato"], want)
	}
	if want := "CPS-01 [NOMBRE] [DOC]"; got["referencia_del_contrato"] != want {
		t.Errorf("reference = %q, want %q", got["referencia_del_contrato"], want)
	}
}

func TestPseudonymizeStripsTheRepresentativeDocumentFromFreeText(t *testing.T) {
	got := storeContract(contractRow("NIT", "900123456", map[string]any{
		"objeto_del_contrato": "Firma REPRESENTANTE DE PRUEBA 79555444",
	}), testKey)
	if want := "Firma REPRESENTANTE DE PRUEBA [DOC]"; got["objeto_del_contrato"] != want {
		t.Errorf("object = %q, want %q (the representative's name is public, its document is not)", got["objeto_del_contrato"], want)
	}
}

func TestStripFromFreeTextCatchesRepeatsAndLetteredDocuments(t *testing.T) {
	got := storeContract(contractRow("Cédula de Ciudadanía", "CC 1012345678", map[string]any{
		"proveedor_adjudicado":               "ANA PÉREZ",
		"objeto_del_contrato":                "ANA PEREZ ANA PEREZ,ana pérez; 1012345678 y $800.000",
		"identificaci_n_representante_legal": "79.555.444",
		"descripcion_del_proceso":            "Representante 79555444",
	}), testKey)
	if want := "[NOMBRE] [NOMBRE],[NOMBRE]; [DOC] y $800.000"; got["objeto_del_contrato"] != want {
		t.Errorf("object = %q, want %q", got["objeto_del_contrato"], want)
	}
	if want := "Representante [DOC]"; got["descripcion_del_proceso"] != want {
		t.Errorf("description = %q, want %q (a natural supplier's listed representative is a person too)", got["descripcion_del_proceso"], want)
	}
}
