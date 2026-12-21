// Command radar is the single secop-radar binary; each job is a subcommand.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/catalog"
	"secop-radar/internal/httpapi"
	"secop-radar/internal/ingest"
	"secop-radar/internal/platform"
	"secop-radar/internal/search"
	"secop-radar/internal/socrata"
	"secop-radar/web"
)

const usage = `uso: radar <subcomando> [opciones]

subcomandos:
  serve     sirve la API HTTP y la interfaz web en RADAR_HTTP_ADDR
  migrate   aplica las migraciones pendientes a RADAR_DATABASE_URL
  ingest    --dataset (tenders | contracts) (--since <fecha> | --from-raw <dir>)
            trae los procesos o contratos actualizados desde <fecha>
            (AAAA-MM-DD o RFC 3339) y todos los que no tienen fecha, o
            reconstruye las tablas desde los archivos crudos de <dir> sin
            llamar a la API; una ejecución detenida se retoma con --since
            igual a la marca de agua que dejó en ingest_run
  ingest    --dataset contracts --texts-only
            indexa el objeto y la descripción de los contratos, sin
            archivos crudos; retoma desde la marca de agua de la última
            ejecución y vuelve a leer los contratos sin fecha
            (estas dos formas exigen RADAR_PSEUDONYM_KEY; --from-raw no,
            porque los archivos crudos ya guardan los seudónimos)
  ingest    classify-sample [--n <proveedores>]
            muestra en pantalla, sin escribir en disco, el nombre de los
            primeros proveedores adjudicados que la regla de ADR-0004
            clasifica como persona jurídica, para revisarlos a mano
  index     indexa el título y la descripción de los procesos para la
            búsqueda léxica
  embed     --provider (tei | workersai) [--batch <textos>] [--dump-full <ruta>]
            vectoriza los textos indexados que aún no tienen vector; se
            puede interrumpir y retomar. --dump-full añade los vectores
            completos a un archivo fuera del repositorio
  embed     bench (--n <textos> | --compare <textos>)
            mide textos por segundo del servidor local de embeddings, o la
            similitud coseno entre el servidor local y Workers AI`

// shutdownGrace leaves in-flight requests time to finish when the platform
// stops the container.
const shutdownGrace = 10 * time.Second

func main() {
	os.Exit(run(os.Args[1:]))
}

// action is a parsed subcommand, ready to run with the loaded configuration.
type action func(platform.Config) error

// commands parse their own arguments, so a usage error is reported before the
// configuration is even read.
var commands = map[string]func(args []string) (action, error){
	"serve":   noArgs(serve),
	"migrate": noArgs(migrate),
	"ingest":  parseIngest,
	"index":   noArgs(index),
	"embed":   parseEmbed,
}

// run returns the process exit code: 1 for a runtime or configuration error,
// 2 for a usage error.
func run(args []string) int {
	if len(args) == 0 || commands[args[0]] == nil {
		_, _ = fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	act, err := commands[args[0]](args[1:])
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%v\n\n%s\n", err, usage)
		return 2
	}
	cfg, err := platform.Load()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	slog.SetDefault(newLogger(os.Stdout, cfg.LogLevel))
	if err := act(cfg); err != nil {
		slog.Error("command failed", slog.String("command", args[0]), slog.String("error", err.Error()))
		return 1
	}
	return 0
}

func noArgs(a action) func([]string) (action, error) {
	return func(args []string) (action, error) {
		if len(args) > 0 {
			return nil, fmt.Errorf("argumentos inesperados: %v", args)
		}
		return a, nil
	}
}

func parseIngest(args []string) (action, error) {
	if len(args) > 0 && args[0] == "classify-sample" {
		return parseClassifySample(args[1:])
	}
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataset := fs.String("dataset", "", "conjunto que se ingiere")
	since := fs.String("since", "", "fecha mínima de última publicación")
	fromRaw := fs.String("from-raw", "", "directorio de archivos crudos")
	textsOnly := fs.Bool("texts-only", false, "solo los textos de los contratos")
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("ingest: %w", err)
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("ingest: argumentos inesperados: %v", fs.Args())
	}
	if *textsOnly {
		return textsOnlyAction(*dataset, *since, *fromRaw)
	}
	o, err := ingestOptions(*dataset, *since, *fromRaw)
	if err != nil {
		return nil, err
	}
	return func(cfg platform.Config) error { return runIngest(cfg, o) }, nil
}

func ingestOptions(dataset, since, fromRaw string) (ingest.Options, error) {
	d := ingest.Dataset(dataset)
	if d != ingest.DatasetTenders && d != ingest.DatasetContracts {
		return ingest.Options{}, fmt.Errorf("ingest: --dataset=%q no es válido; tenders o contracts", dataset)
	}
	o := ingest.Options{Dataset: d, FromRaw: fromRaw}
	switch {
	case (since == "") == (fromRaw == ""):
		return ingest.Options{}, errors.New("ingest: indique exactamente uno de --since o --from-raw")
	case since != "":
		t, err := parseSince(since)
		if err != nil {
			return ingest.Options{}, err
		}
		o.Since = t
	}
	return o, nil
}

func parseClassifySample(args []string) (action, error) {
	fs := flag.NewFlagSet("classify-sample", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Int("n", 200, "proveedores jurídicos que se muestran")
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("ingest classify-sample: %w", err)
	}
	if fs.NArg() > 0 || *n < 1 {
		return nil, errors.New("ingest classify-sample: solo admite --n con un número positivo")
	}
	return func(cfg platform.Config) error { return classifySample(cfg, *n, os.Stdout) }, nil
}

func textsOnlyAction(dataset, since, fromRaw string) (action, error) {
	if ingest.Dataset(dataset) != ingest.DatasetContracts || since != "" || fromRaw != "" {
		return nil, errors.New("ingest: --texts-only va solo con --dataset contracts, sin --since ni --from-raw")
	}
	return runContractTexts, nil
}

// parseSince accepts a calendar date, read as UTC midnight, or an RFC 3339
// instant.
func parseSince(v string) (time.Time, error) {
	if t, err := time.Parse(time.DateOnly, v); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("ingest: --since=%q no es una fecha AAAA-MM-DD ni RFC 3339", v)
	}
	return t, nil
}

// newLogger writes JSON lines whose timestamp key is "ts", the field name the
// observability baseline fixes.
func newLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey {
				a.Key = "ts"
			}
			return a
		},
	}))
}

// withDB runs f with a context cancelled by SIGINT or SIGTERM and an open
// pool, closed when f returns.
func withDB(cfg platform.Config, f func(ctx context.Context, pool *pgxpool.Pool) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platform.OpenDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return f(ctx, pool)
}

func serve(cfg platform.Config) error {
	emb, err := newEmbedder(cfg, cfg.EmbedProvider)
	if err != nil {
		return err
	}
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		srv := httpapi.NewServer(cfg, httpapi.Deps{
			DB:     pool,
			Search: search.NewService(pool, emb, platform.NewClock(cfg.Snapshot)),
			UI:     web.Dist(),
		})
		errc := make(chan error, 1)
		go func() { errc <- srv.ListenAndServe() }()
		slog.Info("serving", slog.String("addr", cfg.HTTPAddr), slog.String("deployment", cfg.Deployment))

		select {
		case err := <-errc:
			return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
		case <-ctx.Done():
		}
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
		}
		return nil
	})
}

// errSnapshotIngest keeps ingestion off a database frozen for evaluation:
// ingestion works on the wall clock, and new rows would make the snapshot
// irreproducible (ADR-0007).
var errSnapshotIngest = errors.New("ingest: RADAR_SNAPSHOT está definido; la ingesta trabaja con el reloj real y no corre con el reloj fijo de una instantánea")

func runIngest(cfg platform.Config, o ingest.Options) error {
	if cfg.Snapshot != nil {
		return errSnapshotIngest
	}
	// A rebuild from raw files needs no key: they keep the pseudonyms.
	if o.FromRaw == "" {
		key, err := platform.LoadPseudonymKey()
		if err != nil {
			return fmt.Errorf("ingest: %w", err)
		}
		cfg.PseudonymKey = key
	}
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		rep, err := ingest.Run(ctx, ingest.Deps{
			Socrata: socrata.New(socrata.Options{BaseURL: cfg.SocrataBaseURL, AppToken: cfg.SocrataAppToken}),
			Catalog: catalog.NewStore(pool),
			RawDir:  cfg.RawDir,
			Config:  cfg,
		}, o)
		if err != nil {
			return err
		}
		slog.Info("ingest finished", slog.String("run_id", rep.RunID.String()), slog.String("dataset", string(o.Dataset)),
			slog.Int("rows_seen", rep.RowsSeen), slog.Int("rows_changed", rep.RowsChanged),
			slog.Int("orphan_contracts", rep.OrphanContracts))
		return nil
	})
}

func runContractTexts(cfg platform.Config) error {
	if cfg.Snapshot != nil {
		return errSnapshotIngest
	}
	// No supplier column is read here, but every ingestion from the API
	// demands the key (ADR-0004 §4), and the full contracts run reads them.
	if _, err := platform.LoadPseudonymKey(); err != nil {
		return fmt.Errorf("ingest: %w", err)
	}
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		rep, err := ingest.RunContractTexts(ctx, ingest.Deps{
			Socrata: socrata.New(socrata.Options{BaseURL: cfg.SocrataBaseURL, AppToken: cfg.SocrataAppToken}),
			Catalog: catalog.NewStore(pool),
			Config:  cfg,
		}, platform.NewClock(cfg.Snapshot))
		if rep.Status == "" {
			return err
		}
		// A failed run is reported too: its throughput and page sizes are
		// measurements (A-5, A-6) and its watermark is kept.
		slog.Info("ingest contract texts", slog.String("run_id", rep.RunID.String()), slog.String("status", rep.Status),
			slog.Any("since", rep.Since), slog.Any("watermark", rep.Watermark),
			slog.Int("rows_seen", rep.RowsSeen), slog.Int("links_written", rep.LinksWritten),
			slog.Int("pages", rep.Pages), slog.Int("full_pages", rep.FullPages), slog.Int("max_page_rows", rep.MaxPageRows),
			slog.Float64("elapsed_s", rep.Elapsed.Seconds()), slog.Float64("rows_per_s", rep.RowsPerSecond()),
			slog.Int("object_empty", rep.ObjectEmpty), slog.Any("object_chars", rep.ObjectChars), slog.Any("object_words", rep.ObjectWords))
		return err
	})
}

func classifySample(cfg platform.Config, n int, w io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := socrata.New(socrata.Options{BaseURL: cfg.SocrataBaseURL, AppToken: cfg.SocrataAppToken})
	st, err := ingest.ClassifySample(ctx, client, cfg.Datasets[string(ingest.DatasetTenders)], n, w)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "\n%d proveedores adjudicados con documento leídos, %d clasificados como persona jurídica\n", st.Seen, st.Legal)
	return err
}

func index(cfg platform.Config) error {
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		n, err := search.NewIndexer(pool).Sync(ctx)
		if err != nil {
			return err
		}
		slog.Info("index finished", slog.Int("links_written", n))
		return nil
	})
}

func migrate(cfg platform.Config) error {
	return withDB(cfg, platform.Migrate)
}
