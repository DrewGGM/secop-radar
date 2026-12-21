package ingest

import (
	"context"
	"fmt"
	"io"

	"secop-radar/internal/catalog"
	"secop-radar/internal/socrata"
)

// SampleStats counts what ClassifySample read: the distinct awarded
// suppliers with a real document, and those it classified as legal persons.
type SampleStats struct {
	Seen  int
	Legal int
}

// ClassifySample prints to w the names of the first n distinct awarded
// suppliers of the tenders dataset that ClassifySupplier calls legal
// persons, for the manual review of A-8. Rows come in system id order, which
// does not follow dates, and a document that wins again is counted once. It
// writes nothing to disk and logs no document or name: w is meant to be the
// screen.
func ClassifySample(ctx context.Context, c *socrata.Client, dataset string, n int, w io.Writer) (SampleStats, error) {
	cols := supplierColumns[DatasetTenders]
	q := socrata.Query{
		Dataset:  dataset,
		Select:   []string{cols.doc, cols.name},
		Where:    fmt.Sprintf("adjudicado = 'Si' AND %s != 'No Definido'", cols.doc),
		Order:    ":id",
		PageSize: 1000,
	}
	smp := sampler{n: n, w: w, seen: map[string]bool{}}
	for p, err := range c.Pages(ctx, q) {
		if err != nil {
			return smp.st, fmt.Errorf("classify sample: %w", err)
		}
		for _, row := range p.Rows {
			if done, err := smp.add(sourceRow(row)); done || err != nil {
				return smp.st, err
			}
		}
	}
	return smp.st, nil
}

type sampler struct {
	n    int
	w    io.Writer
	seen map[string]bool
	st   SampleStats
}

// add classifies one row and prints its name if it is a new legal person; it
// reports done once n legal persons are printed.
func (s *sampler) add(r sourceRow) (done bool, err error) {
	cols := supplierColumns[DatasetTenders]
	doc := NormalizeDoc(r.text(cols.doc))
	if placeholderDoc(doc) || s.seen[doc] {
		return false, nil
	}
	s.seen[doc] = true
	s.st.Seen++
	if ClassifySupplier("NIT", doc) != catalog.KindLegal {
		return false, nil
	}
	s.st.Legal++
	if _, err := fmt.Fprintf(s.w, "%3d  %s\n", s.st.Legal, r.text(cols.name)); err != nil {
		return true, fmt.Errorf("classify sample: %w", err)
	}
	return s.st.Legal == s.n, nil
}
