package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/catalog"
	"secop-radar/internal/platform"
	"secop-radar/internal/socrata"
)

// Deps are the collaborators of Run. One socrata.Client must serve every
// ingestion so that its governor bounds the total load on the source. RawDir
// is the only raw-file root Run reads; from Config it uses only Datasets.
type Deps struct {
	Socrata *socrata.Client
	Catalog *catalog.Store
	RawDir  string
	Config  platform.Config
}

// Options selects one run. With FromRaw set, Run rebuilds the tables from that
// directory of raw files and never calls the API; otherwise it asks the API
// for the rows published or updated since Since.
type Options struct {
	Dataset Dataset
	Since   time.Time
	FromRaw string
}

// Report is what Run recorded in ingest_run.
type Report struct {
	RunID         uuid.UUID
	RowsSeen      int
	RowsChanged   int
	Status        string
	FailureReason string
}

const (
	statusSucceeded = "succeeded"
	statusFailed    = "failed"
	// finishTimeout bounds recording the outcome of a run whose own context
	// was cancelled, so a stopped run is still marked failed.
	finishTimeout = 10 * time.Second
)

var errBusy = errors.New("another ingestion of this dataset holds the lock")

const (
	// A session lock dies with its connection, so a crashed run never leaves
	// the dataset locked.
	tryLockSQL = `SELECT pg_try_advisory_lock(hashtextextended('radar.ingest.' || $1, 0))`
	// While the lock is held no other run of the dataset is alive, so a row
	// still 'running' belongs to a process that died before recording its end.
	closeAbandonedSQL = `UPDATE ingest_run SET status = 'failed', finished_at = now(), failure_reason = 'abandoned'
    WHERE dataset = $1 AND status = 'running'`
	startRunSQL  = `INSERT INTO ingest_run (run_id, dataset, started_at, status) VALUES ($1, $2, now(), 'running')`
	finishRunSQL = `UPDATE ingest_run SET finished_at = now(), status = $2, rows_seen = $3, rows_changed = $4,
    watermark = $5, failure_reason = NULLIF($6, '') WHERE run_id = $1`
)

// Run ingests one dataset under its advisory lock and records the run in
// ingest_run. Each page is transformed in memory, written as a raw file when
// it comes from the API, and upserted; a failed run keeps the pages already
// loaded, since every write is idempotent.
func Run(ctx context.Context, d Deps, o Options) (Report, error) {
	pages, rawRoot, err := pagesFor(ctx, d, o)
	if err != nil {
		return Report{}, fmt.Errorf("ingest %s: %w", o.Dataset, err)
	}
	pool := d.Catalog.Pool()
	release, err := lockDataset(ctx, pool, o.Dataset)
	if err != nil {
		return Report{}, fmt.Errorf("ingest %s: %w", o.Dataset, err)
	}
	defer release()

	rep, err := startRun(ctx, pool, o.Dataset)
	if err != nil {
		return Report{}, fmt.Errorf("ingest %s: %w", o.Dataset, err)
	}
	rawDir := ""
	if rawRoot != "" {
		rawDir = filepath.Join(rawRoot, string(o.Dataset), rep.RunID.String())
	}
	watermark, runErr := load(ctx, d.Catalog, o.Dataset, pages, rawDir, &rep)
	rep.Status = statusSucceeded
	if runErr != nil {
		// Rows arrive ordered by id, not by date, so the newest date seen
		// before a failure says nothing about the rows still unread: only a
		// succeeded run may leave a watermark to resume from.
		watermark = nil
		rep.Status, rep.FailureReason = statusFailed, failureReason(runErr)
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if _, err := pool.Exec(fctx, finishRunSQL, rep.RunID, rep.Status, rep.RowsSeen, rep.RowsChanged, watermark, rep.FailureReason); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("record run end: %w", err))
	}
	if runErr != nil {
		return rep, fmt.Errorf("ingest %s run %s: %w", o.Dataset, rep.RunID, runErr)
	}
	return rep, nil
}

// startRun closes the rows of runs that died and records the new one. Its id
// is a UUIDv7, so the raw directories named after it sort in the order the
// runs happened, the order a rebuild from raw files must follow.
func startRun(ctx context.Context, pool *pgxpool.Pool, d Dataset) (Report, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Report{}, fmt.Errorf("new run id: %w", err)
	}
	if _, err := pool.Exec(ctx, closeAbandonedSQL, string(d)); err != nil {
		return Report{}, fmt.Errorf("close abandoned runs: %w", err)
	}
	if _, err := pool.Exec(ctx, startRunSQL, id, string(d)); err != nil {
		return Report{}, fmt.Errorf("record run start: %w", err)
	}
	return Report{RunID: id}, nil
}

// failureReason makes the error storable: it can quote the source's own
// response, cut at a byte limit, and PostgreSQL text rejects both NUL bytes
// and broken UTF-8, which would leave the run marked 'running'.
func failureReason(err error) string {
	return strings.ToValidUTF8(strings.ReplaceAll(err.Error(), "\x00", ""), "\uFFFD")
}

// pagesFor picks the source of the run and, for the API, the root under which
// its raw files go.
func pagesFor(ctx context.Context, d Deps, o Options) (iter.Seq2[socrata.Page, error], string, error) {
	if o.Dataset != DatasetTenders {
		return nil, "", errors.New("dataset not supported yet")
	}
	if o.FromRaw != "" {
		return rawPages(o.FromRaw), "", nil
	}
	id := d.Config.Datasets[string(o.Dataset)]
	switch {
	case o.Since.IsZero():
		return nil, "", errors.New("an API run needs Since")
	case d.RawDir == "":
		return nil, "", errors.New("an API run needs RawDir for its raw files")
	case d.Socrata == nil || id == "":
		return nil, "", errors.New("an API run needs the SODA client and the dataset id")
	}
	return d.Socrata.Pages(ctx, tendersQuery(id, o.Since)), d.RawDir, nil
}

func lockDataset(ctx context.Context, pool *pgxpool.Pool, d Dataset) (release func(), err error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire lock connection: %w", err)
	}
	var locked bool
	if err := conn.QueryRow(ctx, tryLockSQL, string(d)).Scan(&locked); err != nil {
		conn.Release()
		return nil, fmt.Errorf("take advisory lock: %w", err)
	}
	if !locked {
		conn.Release()
		return nil, errBusy
	}
	// Closing the session drops the lock even if the context is cancelled;
	// returning the connection to the pool would keep it locked.
	return func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
		defer cancel()
		_ = conn.Hijack().Close(cctx) // the session is discarded either way
	}, nil
}

// load consumes pages and returns the newest source update seen, the run's
// watermark.
func load(ctx context.Context, st *catalog.Store, d Dataset, pages iter.Seq2[socrata.Page, error], rawDir string, rep *Report) (*time.Time, error) {
	var watermark *time.Time
	for p, err := range pages {
		if err != nil {
			return watermark, err
		}
		tenders, changed, err := loadPage(ctx, st, d, p, rawDir)
		if err != nil {
			return watermark, fmt.Errorf("page at offset %d: %w", p.Offset, err)
		}
		rep.RowsSeen += len(p.Rows)
		rep.RowsChanged += changed
		for _, t := range tenders {
			if t.SourceUpdatedAt != nil && (watermark == nil || t.SourceUpdatedAt.After(*watermark)) {
				watermark = t.SourceUpdatedAt
			}
		}
		slog.InfoContext(ctx, "ingest page", slog.String("run_id", rep.RunID.String()),
			slog.Int("offset", p.Offset), slog.Int("rows", len(p.Rows)), slog.Int("changed", changed))
	}
	return watermark, nil
}

// loadPage transforms one page before anything else touches it, then writes
// the raw file (when rawDir is set) and the catalog rows.
func loadPage(ctx context.Context, st *catalog.Store, d Dataset, p socrata.Page, rawDir string) ([]catalog.Tender, int, error) {
	rows := transform(d, p.Rows)
	if rawDir != "" {
		if err := writeRawPage(rawDir, p.Offset, rows); err != nil {
			return nil, 0, err
		}
	}
	tenders, buyers, err := mapTenders(rows)
	if err != nil {
		return nil, 0, err
	}
	if err := st.UpsertBuyers(ctx, buyers); err != nil {
		return nil, 0, err
	}
	stats, err := st.UpsertTenders(ctx, tenders)
	if err != nil {
		return nil, 0, err
	}
	return tenders, stats.Inserted + stats.Updated, nil
}

// bogota is the zone of the source's floating timestamps. Colombia has had no
// daylight saving time since 1993, so a fixed offset is exact and needs no
// tzdata in the container.
var bogota = time.FixedZone("COT", -5*60*60)

const floatingLayout = "2006-01-02T15:04:05"

// tendersQuery filters on the last-publication date, the dataset's incremental
// watermark (data-sources.md §5), and pages by id_del_proceso. That id repeats
// in the source (CO1.REQ.10457245 has two rows), and $offset over tied rows may
// skip or repeat one at a page border, so the system row id breaks the ties.
func tendersQuery(dataset string, since time.Time) socrata.Query {
	return socrata.Query{
		Dataset: dataset,
		Select:  Allowlist(DatasetTenders),
		Where:   fmt.Sprintf("fecha_de_ultima_publicaci >= '%s'", since.In(bogota).Format(floatingLayout)),
		Order:   "id_del_proceso,:id",
	}
}

func mapTenders(rows []map[string]any) ([]catalog.Tender, []catalog.Buyer, error) {
	tenders := make([]catalog.Tender, 0, len(rows))
	var buyers []catalog.Buyer
	for i, row := range rows {
		t, b, err := mapTender(row)
		if err != nil {
			return nil, nil, fmt.Errorf("row %d: %w", i, err)
		}
		tenders = append(tenders, t)
		if b.BuyerID != "" {
			buyers = append(buyers, b)
		}
	}
	return tenders, buyers, nil
}

var unspscPattern = regexp.MustCompile(`^V1\.(\d{8})$`)

// mapTender translates one transformed row. A value the source declares with
// a type but sends in another shape is an error: it means the schema moved.
// Errors name the column, never the value.
func mapTender(row map[string]any) (catalog.Tender, catalog.Buyer, error) {
	r := sourceRow(row)
	t := catalog.Tender{
		TenderID:    r.text("id_del_proceso"),
		PortfolioID: r.text("id_del_portafolio"),
		BuyerID:     r.text("codigo_entidad"),
		Title:       r.text("nombre_del_procedimiento"),
		Description: r.text("descripci_n_del_procedimiento"),
		Method:      r.text("modalidad_de_contratacion"),
		URL:         r.url("urlproceso"),
	}
	if t.TenderID == "" {
		return catalog.Tender{}, catalog.Buyer{}, errors.New("row without id_del_proceso")
	}
	if m := unspscPattern.FindStringSubmatch(r.text("codigo_principal_de_categoria")); m != nil {
		t.UNSPSC = m[1]
	}
	var errs []error
	t.BasePrice, errs = r.number("precio_base", errs)
	t.UniqueBidders, errs = r.integer("proveedores_unicos_con", errs)
	t.Awarded, errs = r.yesNo("adjudicado", errs)
	t.PublishedAt, errs = r.date("fecha_de_publicacion_del", errs)
	t.BidsDueAt, errs = r.date("fecha_de_recepcion_de", errs)
	t.SourceUpdatedAt, errs = r.date("fecha_de_ultima_publicaci", errs)
	if err := errors.Join(errs...); err != nil {
		return catalog.Tender{}, catalog.Buyer{}, fmt.Errorf("tender %s: %w", t.TenderID, err)
	}
	var b catalog.Buyer
	if t.BuyerID != "" {
		b = catalog.Buyer{
			BuyerID: t.BuyerID, NIT: r.text("nit_entidad"), Name: r.text("entidad"),
			Department: r.text("departamento_entidad"), City: r.text("ciudad_entidad"), Level: r.text("ordenentidad"),
		}
	}
	return t, b, nil
}

// sourceRow reads typed values out of a decoded SODA row, where every value
// is a string, a json.Number or, for url columns, an object.
type sourceRow map[string]any

// text drops NUL bytes, which PostgreSQL text cannot hold.
func (r sourceRow) text(col string) string {
	var s string
	switch v := r[col].(type) {
	case string:
		s = v
	case json.Number:
		s = v.String()
	}
	return strings.ReplaceAll(s, "\x00", "")
}

func (r sourceRow) number(col string, errs []error) (*float64, []error) {
	s := r.text(col)
	if s == "" {
		return nil, errs
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, append(errs, fmt.Errorf("column %s is not a number", col))
	}
	return &f, errs
}

func (r sourceRow) integer(col string, errs []error) (*int, []error) {
	f, errs := r.number(col, errs)
	if f == nil {
		return nil, errs
	}
	if *f != math.Trunc(*f) || math.Abs(*f) > math.MaxInt32 {
		return nil, append(errs, fmt.Errorf("column %s is not an integer", col))
	}
	n := int(*f)
	return &n, errs
}

func (r sourceRow) yesNo(col string, errs []error) (*bool, []error) {
	var b bool
	switch strings.ToLower(r.text(col)) {
	case "":
		return nil, errs
	case "si", "sí":
		b = true
	case "no":
		b = false
	default:
		return nil, append(errs, fmt.Errorf("column %s is neither Si nor No", col))
	}
	return &b, errs
}

func (r sourceRow) date(col string, errs []error) (*time.Time, []error) {
	s := r.text(col)
	if s == "" {
		return nil, errs
	}
	t, err := time.ParseInLocation(floatingLayout, s, bogota)
	if err != nil {
		return nil, append(errs, fmt.Errorf("column %s is not a floating timestamp", col))
	}
	return &t, errs
}

// url keeps only absolute http(s) links: the value ends up in an href, and a
// javascript: or relative URL from the source must never reach the page.
func (r sourceRow) url(col string) string {
	obj, _ := r[col].(map[string]any)
	s, _ := obj["url"].(string)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return s
}
