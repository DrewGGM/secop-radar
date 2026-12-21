package ingest

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"secop-radar/internal/catalog"
)

// contractPage is a page of contracts mapped to catalog records.
type contractPage struct {
	contracts []catalog.Contract
	buyers    []catalog.Buyer
	suppliers []catalog.Supplier
	reps      []catalog.LegalRep
	links     []catalog.SupplierRep
}

func mapContracts(rows []map[string]any) (contractPage, error) {
	m := contractPage{contracts: make([]catalog.Contract, 0, len(rows))}
	for i, row := range rows {
		k, b, err := mapContract(row)
		if err != nil {
			return contractPage{}, fmt.Errorf("row %d: %w", i, err)
		}
		if b.BuyerID != "" {
			m.buyers = append(m.buyers, b)
		}
		m.addSupplier(&k, row)
		m.contracts = append(m.contracts, k)
	}
	return m, nil
}

// addSupplier adds the contractor of row, and its representative, to the
// page and to k. A representative is linked on the signing date, or on the
// source update when the contract has none.
func (m *contractPage) addSupplier(k *catalog.Contract, row map[string]any) {
	sp, ok := contractSupplier(row)
	if !ok {
		return
	}
	k.SupplierID = sp.SupplierID
	m.suppliers = append(m.suppliers, sp)
	rep, ok := contractRep(row)
	if !ok {
		return
	}
	// Without a date there is no link, and without a link no stored
	// representative for the contract to point at.
	seen := coalesceTime(k.SignedAt, k.SourceUpdatedAt)
	if seen == nil {
		return
	}
	k.RepID = rep.RepID
	m.reps = append(m.reps, rep)
	m.links = append(m.links, catalog.SupplierRep{SupplierID: sp.SupplierID, RepID: rep.RepID, SeenAt: *seen})
}

func coalesceTime(a, b *time.Time) *time.Time {
	if a != nil {
		return a
	}
	return b
}

// decimal is the shape of a SODA number: the contract value keeps its text,
// so numeric stores every digit (Q-14).
var decimal = regexp.MustCompile(`^-?[0-9]{1,30}(\.[0-9]{1,10})?$`)

// mapContract translates one transformed row, with the rules of mapTender:
// a value in the wrong shape is an error that names the column, never the
// value.
func mapContract(row map[string]any) (catalog.Contract, catalog.Buyer, error) {
	r := sourceRow(row)
	k := catalog.Contract{
		ContractID:  r.text("id_contrato"),
		PortfolioID: r.text("proceso_de_compra"),
		BuyerID:     r.text("codigo_entidad"),
		Object:      r.text("objeto_del_contrato"),
		Method:      r.text("modalidad_de_contratacion"),
		URL:         r.url("urlproceso"),
	}
	if k.ContractID == "" {
		return catalog.Contract{}, catalog.Buyer{}, errors.New("row without id_contrato")
	}
	if m := unspscPattern.FindStringSubmatch(r.text("codigo_de_categoria_principal")); m != nil {
		k.UNSPSC = m[1]
	}
	var errs []error
	if v := r.text("valor_del_contrato"); v != "" {
		if !decimal.MatchString(v) {
			errs = append(errs, errors.New("column valor_del_contrato is not a decimal"))
		}
		k.Value = &v
	}
	k.SignedAt, errs = r.date("fecha_de_firma", errs)
	k.SourceUpdatedAt, errs = r.date("ultima_actualizacion", errs)
	if err := errors.Join(errs...); err != nil {
		return catalog.Contract{}, catalog.Buyer{}, fmt.Errorf("contract %s: %w", k.ContractID, err)
	}
	var b catalog.Buyer
	if k.BuyerID != "" {
		b = catalog.Buyer{
			BuyerID: k.BuyerID, NIT: r.text("nit_entidad"), Name: r.text("nombre_entidad"),
			Department: r.text("departamento"), City: r.text("ciudad"), Level: r.text("orden"),
		}
	}
	return k, b, nil
}

// contractSupplier reads the contractor from a transformed row: its SECOP
// code and its document in the storable form transform leaves.
func contractSupplier(row map[string]any) (catalog.Supplier, bool) {
	r := sourceRow(row)
	cols := supplierColumns[DatasetContracts]
	code, doc := r.text("codigo_proveedor"), r.text(cols.doc)
	if doc == "" || code == "" || strings.EqualFold(code, "No Definido") {
		return catalog.Supplier{}, false
	}
	sp := catalog.Supplier{SupplierID: code, Kind: catalog.KindLegal, DocKey: doc}
	// An es_pyme outside Si and No leaves the size unknown rather than
	// failing the page: it describes the supplier, not the contract.
	if sme, errs := r.yesNo("es_pyme", nil); errs == nil {
		sp.IsSME = sme
	}
	if key, isPseudonym := strings.CutPrefix(doc, pseudonymPrefix); isPseudonym {
		sp.Kind, sp.DocKey = catalog.KindNatural, key
		return sp, true
	}
	if name := r.text(cols.name); name != "" && !strings.EqualFold(name, "No Definido") {
		sp.Name = &name
	}
	return sp, true
}

// contractRep reads the legal representative that transform left, which it
// does only for a legal person.
func contractRep(row map[string]any) (catalog.LegalRep, bool) {
	r := sourceRow(row)
	cols := supplierColumns[DatasetContracts]
	id, ok := strings.CutPrefix(r.text(cols.repDoc), repPrefix)
	if !ok {
		return catalog.LegalRep{}, false
	}
	rep := catalog.LegalRep{RepID: id}
	if name := r.text(cols.repName); !strings.EqualFold(name, "No Definido") {
		rep.Name = name
	}
	return rep, true
}

// loadContracts writes a transformed page in the order its references need:
// buyers and suppliers, then contracts, then representatives, whose count of
// contracts reads the contracts just written. It returns the contracts that
// changed and those whose process is not in the catalog.
func loadContracts(ctx context.Context, st *catalog.Store, rows []map[string]any) (pageLoad, error) {
	m, err := mapContracts(rows)
	if err != nil {
		return pageLoad{}, err
	}
	if err := st.UpsertBuyers(ctx, m.buyers); err != nil {
		return pageLoad{}, err
	}
	if _, err := st.UpsertSuppliers(ctx, m.suppliers); err != nil {
		return pageLoad{}, err
	}
	stats, err := st.UpsertContracts(ctx, m.contracts)
	if err != nil {
		return pageLoad{}, err
	}
	if err := st.UpsertLegalReps(ctx, m.reps, m.links); err != nil {
		return pageLoad{}, err
	}
	orphans, err := st.CountOrphanContracts(ctx, m.contracts)
	if err != nil {
		return pageLoad{}, err
	}
	pl := pageLoad{changed: stats.Inserted + stats.Updated, orphans: orphans}
	for _, k := range m.contracts {
		pl.see(k.SourceUpdatedAt)
	}
	return pl, nil
}
