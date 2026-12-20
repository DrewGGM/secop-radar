package ingest

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

// contractTextsRun is the dataset name of texts-only runs in ingest_run.
// Their watermark covers only the text columns, so a full contracts run
// (T-014) must never resume from it; both still take the contracts lock,
// since they write the same document_text rows.
const contractTextsRun Dataset = "contract_texts"

const (
	docKindContract = "contract"
	// textsPageSize is assumption A-5, the page size asked of the API.
	textsPageSize = 50000
	// sourceTimestamp keeps the milliseconds of ultima_actualizacion, so a
	// keyset bound selects exactly the rows from the last one read.
	sourceTimestamp = "2006-01-02T15:04:05.000"
)

// contractTextColumns are the only columns a texts-only run asks for.
var contractTextColumns = []string{"id_contrato", "objeto_del_contrato", "descripcion_del_proceso", "ultima_actualizacion"}

// Percentiles are nearest-rank percentiles of a length distribution.
type Percentiles struct{ P10, P50, P90, P99 int }

// TextsReport is what one texts-only run measured: page sizes for A-5,
// throughput for A-6 and the length of the contract object. Since is the
// watermark it resumed from; Watermark the newest ultima_actualizacion loaded.
type TextsReport struct {
	RunID                         uuid.UUID
	Since, Watermark              *time.Time
	RowsSeen, LinksWritten        int
	Pages, FullPages, MaxPageRows int
	Elapsed                       time.Duration
	ObjectEmpty                   int
	ObjectChars, ObjectWords      Percentiles
	Status, FailureReason         string
}

// RowsPerSecond is the sustained rate of the run, writes included.
func (r TextsReport) RowsPerSecond() float64 {
	if r.Elapsed <= 0 {
		return 0
	}
	return float64(r.RowsSeen) / r.Elapsed.Seconds()
}

const (
	textsWatermarkSQL = `SELECT max(watermark) FROM ingest_run WHERE dataset = $1`
	// Progress is saved after every page, so a run that is killed still
	// leaves the point the next one resumes from.
	textsProgressSQL = `UPDATE ingest_run SET rows_seen = $2, rows_changed = $3, watermark = $4 WHERE run_id = $1`
	insertTextsSQL   = `INSERT INTO indexed_text (text_id, body)
SELECT * FROM unnest($1::bytea[], $2::text[])
ON CONFLICT (text_id) DO NOTHING`
	linkTextsSQL = `INSERT INTO document_text (doc_kind, doc_id, text_id)
SELECT $1::text, * FROM unnest($2::text[], $3::bytea[])
ON CONFLICT (doc_kind, doc_id) DO UPDATE SET text_id = EXCLUDED.text_id
WHERE document_text.text_id <> EXCLUDED.text_id`
	unlinkTextsSQL = `DELETE FROM document_text WHERE doc_kind = $1 AND doc_id = ANY($2::text[])`
)

// RunContractTexts indexes the object and process description of every
// contract, scrubbed, without writing raw files. Pages are read by keyset in
// ultima_actualizacion order, so whatever a run loaded, even if it then
// failed, is a watermark the next run resumes from.
func RunContractTexts(ctx context.Context, d Deps, clock platform.Clock) (TextsReport, error) {
	dataset := d.Config.Datasets[string(DatasetContracts)]
	if d.Socrata == nil || d.Catalog == nil || dataset == "" {
		return TextsReport{}, errors.New("ingest contract texts: needs the SODA client, the catalog and the dataset id")
	}
	pool := d.Catalog.Pool()
	release, err := lockDataset(ctx, pool, DatasetContracts)
	if err != nil {
		return TextsReport{}, fmt.Errorf("ingest contract texts: %w", err)
	}
	defer release()
	var since *time.Time
	if err := pool.QueryRow(ctx, textsWatermarkSQL, string(contractTextsRun)).Scan(&since); err != nil {
		return TextsReport{}, fmt.Errorf("ingest contract texts: read watermark: %w", err)
	}
	run, err := startRun(ctx, pool, contractTextsRun)
	if err != nil {
		return TextsReport{}, fmt.Errorf("ingest contract texts: %w", err)
	}
	l := &textsLoad{pool: pool, rep: TextsReport{RunID: run.RunID, Since: since, Watermark: since}, chars: histogram{}, words: histogram{}}
	start := clock.Now()
	runErr := l.consume(ctx, prefetch(ctx, func(ctx context.Context) iter.Seq2[textPage, error] {
		return contractTextPages(ctx, d.Socrata, dataset, since, textsPageSize)
	}))
	l.rep.Elapsed = clock.Now().Sub(start)
	return l.finish(ctx, runErr)
}

// textsLoad accumulates one run while its pages are written.
type textsLoad struct {
	pool  *pgxpool.Pool
	rep   TextsReport
	chars histogram
	words histogram
}

func (l *textsLoad) consume(ctx context.Context, pages iter.Seq2[textPage, error]) error {
	for p, err := range pages {
		if err != nil {
			return err
		}
		n, err := writeTexts(ctx, l.pool, p.rows)
		if err != nil {
			return fmt.Errorf("%s page after %d rows: %w", p.phase, l.rep.RowsSeen, err)
		}
		l.record(p, n)
		if _, err := l.pool.Exec(ctx, textsProgressSQL, l.rep.RunID, l.rep.RowsSeen, l.rep.LinksWritten, l.rep.Watermark); err != nil {
			return fmt.Errorf("record progress: %w", err)
		}
		slog.InfoContext(ctx, "ingest page", slog.String("run_id", l.rep.RunID.String()), slog.String("phase", p.phase),
			slog.Int("requested", textsPageSize), slog.Int("returned", p.fetched), slog.Int("rows", len(p.rows)),
			slog.Int("rows_seen", l.rep.RowsSeen), slog.Int("links_written", n))
	}
	return nil
}

func (l *textsLoad) record(p textPage, written int) {
	r := &l.rep
	r.Pages++
	r.MaxPageRows = max(r.MaxPageRows, p.fetched)
	if p.fetched == textsPageSize {
		r.FullPages++
	}
	r.RowsSeen += len(p.rows)
	r.LinksWritten += written
	for _, row := range p.rows {
		if row.at != nil && (r.Watermark == nil || row.at.After(*r.Watermark)) {
			r.Watermark = row.at
		}
		if row.objectChars == 0 {
			r.ObjectEmpty++
			continue
		}
		l.chars.add(row.objectChars)
		l.words.add(row.objectWords)
	}
}

// finish records the end of the run. The watermark is kept even when the run
// failed: rows arrive in date order, so every date before it was loaded.
func (l *textsLoad) finish(ctx context.Context, runErr error) (TextsReport, error) {
	r := &l.rep
	r.ObjectChars, r.ObjectWords = l.chars.percentiles(), l.words.percentiles()
	r.Status = statusSucceeded
	if runErr != nil {
		r.Status, r.FailureReason = statusFailed, failureReason(runErr)
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if _, err := l.pool.Exec(fctx, finishRunSQL, r.RunID, r.Status, r.RowsSeen, r.LinksWritten, r.Watermark, r.FailureReason); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("record run end: %w", err))
	}
	if runErr != nil {
		return *r, fmt.Errorf("ingest contract texts run %s: %w", r.RunID, runErr)
	}
	return *r, nil
}

// textRow is one contract reduced to what the index needs; body is empty
// when the contract has neither object nor description.
type textRow struct {
	id                       string
	body                     string
	at                       *time.Time
	objectChars, objectWords int
}

// textPage holds the rows of one response not read before in the run;
// fetched is how many the API returned.
type textPage struct {
	phase   string
	fetched int
	rows    []textRow
}

// textRows transforms a page before anything else reads it, then keeps the
// text of each contract under its normalized form.
func textRows(raw []map[string]any) ([]textRow, error) {
	rows := transform(DatasetContracts, raw)
	out := make([]textRow, 0, len(rows))
	for i, row := range rows {
		r := sourceRow(row)
		id := r.text("id_contrato")
		if id == "" {
			return nil, fmt.Errorf("row %d: row without id_contrato", i)
		}
		at, errs := r.date("ultima_actualizacion", nil)
		if _, ok := row["ultima_actualizacion"].(string); len(errs) > 0 || (!ok && row["ultima_actualizacion"] != nil) {
			return nil, fmt.Errorf("contract %s: column ultima_actualizacion is not a floating timestamp", id)
		}
		object := r.text("objeto_del_contrato")
		out = append(out, textRow{
			id: id, at: at, body: contractText(object, r.text("descripcion_del_proceso")),
			objectChars: utf8.RuneCountInString(object), objectWords: len(strings.Fields(object)),
		})
	}
	return out, nil
}

// contractText is the cleaned object followed by the cleaned process
// description, which most contracts repeat word for word; the repetition is
// dropped so it does not double every term's weight.
func contractText(object, description string) string {
	o, d := cleanText(object), cleanText(description)
	switch {
	case d == "" || d == o:
		return o
	case o == "":
		return d
	default:
		return o + " " + d
	}
}

// cleanText normalizes s and scrubs it again: normalizing turns a vertical
// tab or a line separator between "C.C." and its number into a space, and
// only then does ScrubText recognize the number. A NUL is already gone: the
// transformation drops it, gluing the number to the word.
func cleanText(s string) string {
	return search.NormalizeText(ScrubText(search.NormalizeText(s)))
}

// textBatch is one page column by column, the shape unnest needs, with each
// contract and each distinct text once.
type textBatch struct {
	docIDs, bodies    []string
	docTexts, textIDs [][]byte
	emptyIDs          []string
}

func newTextBatch(rows []textRow) textBatch {
	var b textBatch
	seenDoc, seenText := map[string]bool{}, map[string]bool{}
	for _, r := range slices.Backward(rows) {
		if seenDoc[r.id] {
			continue
		}
		seenDoc[r.id] = true
		if r.body == "" {
			b.emptyIDs = append(b.emptyIDs, r.id)
			continue
		}
		id := search.TextID(r.body)
		b.docIDs, b.docTexts = append(b.docIDs, r.id), append(b.docTexts, id)
		if !seenText[r.body] {
			seenText[r.body] = true
			b.textIDs, b.bodies = append(b.textIDs, id), append(b.bodies, r.body)
		}
	}
	return b
}

// writeTexts stores a page in one transaction, so a link never points at a
// text that was not written. A contract whose text was emptied loses its
// link. It returns the links created, changed or removed.
func writeTexts(ctx context.Context, pool *pgxpool.Pool, rows []textRow) (int, error) {
	b := newTextBatch(rows)
	written := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insertTextsSQL, b.textIDs, b.bodies); err != nil {
			return fmt.Errorf("insert %d texts: %w", len(b.textIDs), err)
		}
		linked, err := tx.Exec(ctx, linkTextsSQL, docKindContract, b.docIDs, b.docTexts)
		if err != nil {
			return fmt.Errorf("link %d contracts: %w", len(b.docIDs), err)
		}
		unlinked, err := tx.Exec(ctx, unlinkTextsSQL, docKindContract, b.emptyIDs)
		if err != nil {
			return fmt.Errorf("unlink %d contracts without text: %w", len(b.emptyIDs), err)
		}
		written = int(linked.RowsAffected() + unlinked.RowsAffected())
		return nil
	})
	return written, err
}

// histogram counts how many rows have each length.
type histogram map[int]int

func (h histogram) add(v int) { h[v]++ }

func (h histogram) percentiles() Percentiles {
	total := 0
	for _, n := range h {
		total += n
	}
	if total == 0 {
		return Percentiles{}
	}
	keys := slices.Sorted(maps.Keys(h))
	at := func(p float64) int {
		rank, seen := int(math.Ceil(p*float64(total)/100)), 0
		for _, k := range keys {
			if seen += h[k]; seen >= rank {
				return k
			}
		}
		return keys[len(keys)-1]
	}
	return Percentiles{P10: at(10), P50: at(50), P90: at(90), P99: at(99)}
}
