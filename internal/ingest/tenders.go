package ingest

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"path/filepath"
	"regexp"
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
// is the only raw-file root Run reads; from Config it uses only Datasets and
// PseudonymKey, which an API run needs to keep natural suppliers.
type Deps struct {
	Socrata *socrata.Client
	Catalog *catalog.Store
	RawDir  string
	Config  platform.Config
}

// Options selects one run of tenders or contracts. With FromRaw set, Run
// rebuilds the tables from that directory of raw files and never calls the
// API; otherwise it asks the API for the rows published or updated since
// Since, and for every row without that date.
type Options struct {
	Dataset Dataset
	Since   time.Time
	FromRaw string
}

// Report is what Run recorded in ingest_run. OrphanContracts counts the
// contracts whose process (PortfolioID) no stored tender has.
type Report struct {
	RunID           uuid.UUID
	RowsSeen        int
	RowsChanged     int
	OrphanContracts int
	Status          string
	FailureReason   string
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
	unlockSQL  = `SELECT pg_advisory_unlock(hashtextextended('radar.ingest.' || $1, 0))`
	// While the lock is held no other run of the dataset is alive, so a row
	// still 'running' belongs to a process that died before recording its end.
	closeAbandonedSQL = `UPDATE ingest_run SET status = 'failed', finished_at = now(), failure_reason = 'abandoned'
    WHERE dataset = $1 AND status = 'running'`
	startRunSQL  = `INSERT INTO ingest_run (run_id, dataset, started_at, status) VALUES ($1, $2, now(), 'running')`
	finishRunSQL = `UPDATE ingest_run SET finished_at = now(), status = $2, rows_seen = $3, rows_changed = $4,
    watermark = $5, failure_reason = NULLIF($6, '') WHERE run_id = $1`
	// Progress is saved after every page, so a run that is stopped or killed
	// still leaves the watermark the next one can start from.
	progressSQL = `UPDATE ingest_run SET rows_seen = $2, rows_changed = $3, watermark = $4, orphan_contracts = $5
    WHERE run_id = $1`
)

// Run ingests one dataset under its advisory lock and records the run in
// ingest_run. Each page is transformed in memory, written as a raw file when
// it comes from the API, and upserted; a failed run keeps the pages already
// loaded, since every write is idempotent, and its watermark: rows arrive in
// date order, so every date before it was loaded, and a run started with
// that Since resumes the walk.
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
	rawDir, key := "", []byte(nil)
	if o.FromRaw == "" {
		rawDir, key = filepath.Join(rawRoot, string(o.Dataset), rep.RunID.String()), d.Config.PseudonymKey
	}
	watermark, runErr := load(ctx, d.Catalog, o.Dataset, pages, rawDir, key, &rep)
	rep.Status = statusSucceeded
	if runErr != nil {
		rep.Status, rep.FailureReason = statusFailed, failureReason(runErr)
		// Raw directories written before T-014 hold their pages in id order,
		// so a failed rebuild says nothing about the rows still unread.
		if o.FromRaw != "" {
			watermark = nil
		}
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
	if _, ok := keysets[o.Dataset]; !ok {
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
	case len(d.Config.PseudonymKey) != platform.PseudonymKeyBytes:
		return nil, "", errors.New("an API run needs the 32-byte pseudonym key, or it would drop every natural supplier")
	}
	return prefetch(ctx, func(ctx context.Context) iter.Seq2[socrata.Page, error] {
		return keysetPages(ctx, d.Socrata, newKeyset(o.Dataset, id, o.Since))
	}), d.RawDir, nil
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
	// The lock is released before the session closes: the server notices a
	// closed connection only later, and a run started right after this one
	// would find the dataset still locked. Closing the session drops the
	// lock anyway if the unlock fails; returning the connection to the pool
	// would keep it locked.
	return func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
		defer cancel()
		_, _ = conn.Exec(cctx, unlockSQL, string(d)) // closing the session below releases it too
		_ = conn.Hijack().Close(cctx)                // the session is discarded either way
	}, nil
}

// orphans is the orphan_contracts that the progress of a run records: NULL
// for any dataset but contracts, and for a contracts run until it loads a
// page.
func orphans(d Dataset, n int) *int {
	if d != DatasetContracts {
		return nil
	}
	return &n
}

// pageLoad is what writing one page did: the records that changed, the
// contracts without a known process and the newest source update in it.
type pageLoad struct {
	changed, orphans int
	newest           *time.Time
}

func (pl *pageLoad) see(t *time.Time) {
	if t != nil && (pl.newest == nil || t.After(*pl.newest)) {
		pl.newest = t
	}
}

// load consumes pages, saving the progress after each one, and returns the
// newest source update seen, the run's watermark.
func load(ctx context.Context, st *catalog.Store, d Dataset, pages iter.Seq2[socrata.Page, error], rawDir string, key []byte, rep *Report) (*time.Time, error) {
	total := pageLoad{}
	for p, err := range pages {
		if err != nil {
			return total.newest, err
		}
		pl, err := loadPage(ctx, st, d, p, rawDir, key)
		if err != nil {
			return total.newest, fmt.Errorf("page at offset %d: %w", p.Offset, err)
		}
		rep.RowsSeen += len(p.Rows)
		rep.RowsChanged += pl.changed
		rep.OrphanContracts += pl.orphans
		total.see(pl.newest)
		// A rebuild from raw files (no rawDir to write) saves no watermark:
		// raw directories written before T-014 are in id order.
		mark := total.newest
		if rawDir == "" {
			mark = nil
		}
		if _, err := st.Pool().Exec(ctx, progressSQL, rep.RunID, rep.RowsSeen, rep.RowsChanged, mark, orphans(d, rep.OrphanContracts)); err != nil {
			return total.newest, fmt.Errorf("record progress: %w", err)
		}
		slog.InfoContext(ctx, "ingest page", slog.String("run_id", rep.RunID.String()), slog.Int("offset", p.Offset),
			slog.Int("rows", len(p.Rows)), slog.Int("changed", pl.changed), slog.Int("rows_seen", rep.RowsSeen))
	}
	return total.newest, nil
}

// loadPage transforms one page before anything else touches it, then writes
// the raw file (when rawDir is set) and the catalog rows. key pseudonymizes
// the supplier documents of a page from the API; a page from raw files has
// them pseudonymized already and gets a nil key. Writing the suppliers and
// the awarded links, representatives or suppliers does not count as a
// change: RowsChanged counts tenders or contracts.
func loadPage(ctx context.Context, st *catalog.Store, d Dataset, p socrata.Page, rawDir string, key []byte) (pageLoad, error) {
	rows := transform(d, pseudonymize(d, p.Rows, key))
	if rawDir != "" {
		if err := writeRawPage(rawDir, p.Offset, rows); err != nil {
			return pageLoad{}, err
		}
	}
	if d == DatasetContracts {
		return loadContracts(ctx, st, rows)
	}
	return loadTenders(ctx, st, rows)
}

func loadTenders(ctx context.Context, st *catalog.Store, rows []map[string]any) (pageLoad, error) {
	m, err := mapTenders(rows)
	if err != nil {
		return pageLoad{}, err
	}
	if err := st.UpsertBuyers(ctx, m.buyers); err != nil {
		return pageLoad{}, err
	}
	if _, err := st.UpsertSuppliers(ctx, m.suppliers); err != nil {
		return pageLoad{}, err
	}
	stats, err := st.UpsertTenders(ctx, m.tenders)
	if err != nil {
		return pageLoad{}, err
	}
	if err := st.LinkAwardedSuppliers(ctx, m.links); err != nil {
		return pageLoad{}, err
	}
	pl := pageLoad{changed: stats.Inserted + stats.Updated}
	for _, t := range m.tenders {
		pl.see(t.SourceUpdatedAt)
	}
	return pl, nil
}

// tenderPage is a page mapped to catalog records.
type tenderPage struct {
	tenders   []catalog.Tender
	buyers    []catalog.Buyer
	suppliers []catalog.Supplier
	links     []catalog.AwardedSupplier
}

func mapTenders(rows []map[string]any) (tenderPage, error) {
	m := tenderPage{tenders: make([]catalog.Tender, 0, len(rows)), links: make([]catalog.AwardedSupplier, 0, len(rows))}
	for i, row := range rows {
		t, b, err := mapTender(row)
		if err != nil {
			return tenderPage{}, fmt.Errorf("row %d: %w", i, err)
		}
		m.tenders = append(m.tenders, t)
		if b.BuyerID != "" {
			m.buyers = append(m.buyers, b)
		}
		if sp, ok := awardedSupplier(row, t); ok {
			m.suppliers = append(m.suppliers, sp)
			m.links = append(m.links, catalog.AwardedSupplier{TenderID: t.TenderID, SupplierID: sp.SupplierID, SourceUpdatedAt: t.SourceUpdatedAt})
		}
	}
	return m, nil
}

// awardedSupplier reads the winner of an awarded tender from a transformed
// row: its SECOP code, which the contracts carry too, and its document in
// the storable form transform leaves.
func awardedSupplier(row map[string]any, t catalog.Tender) (catalog.Supplier, bool) {
	r := sourceRow(row)
	cols := supplierColumns[DatasetTenders]
	code, doc := r.text("codigoproveedor"), r.text(cols.doc)
	if t.Awarded == nil || !*t.Awarded || doc == "" || code == "" || strings.EqualFold(code, "No Definido") {
		return catalog.Supplier{}, false
	}
	sp := catalog.Supplier{SupplierID: code, Kind: catalog.KindLegal, DocKey: doc}
	if key, isPseudonym := strings.CutPrefix(doc, pseudonymPrefix); isPseudonym {
		sp.Kind, sp.DocKey = catalog.KindNatural, key
		return sp, true
	}
	if name := r.text(cols.name); name != "" && !strings.EqualFold(name, "No Definido") {
		sp.Name = &name
	}
	return sp, true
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
