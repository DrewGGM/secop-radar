package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

// benchBatch is the batch the bench sends, and the default of `radar embed`;
// compose starts TEI with a client batch limit of 256 to match it.
const benchBatch = 256

func parseEmbed(args []string) (action, error) {
	if len(args) > 0 && args[0] == "bench" {
		return parseBench(args[1:])
	}
	fs := flag.NewFlagSet("embed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	provider := fs.String("provider", "", "proveedor de embeddings: tei o workersai")
	batch := fs.Int("batch", benchBatch, "textos por llamada al proveedor")
	dumpFull := fs.String("dump-full", "", "archivo, fuera del repositorio, al que se añaden los vectores completos")
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	switch {
	case fs.NArg() > 0:
		return nil, fmt.Errorf("embed: argumentos inesperados: %v", fs.Args())
	case *provider != "tei" && *provider != "workersai":
		return nil, errors.New("embed: --provider debe ser tei o workersai")
	case *batch <= 0:
		return nil, errors.New("embed: --batch debe ser mayor que cero")
	}
	if *dumpFull != "" {
		if err := outsideRepository(*dumpFull); err != nil {
			return nil, err
		}
	}
	return func(cfg platform.Config) error { return embedMissing(cfg, *provider, *batch, *dumpFull) }, nil
}

// newEmbedder builds the adapter of provider; "none" gives nil, which leaves
// the dense variants unavailable.
func newEmbedder(cfg platform.Config, provider string) (embed.Embedder, error) {
	switch provider {
	case "tei":
		return embed.NewTEI(cfg.TEIURL, nil), nil
	case "workersai":
		if cfg.CloudflareAccountID == "" || cfg.CloudflareAPIToken == "" {
			return nil, errors.New("workersai: faltan RADAR_CF_ACCOUNT_ID y RADAR_CF_API_TOKEN")
		}
		return embed.NewWorkersAI(cfg.CloudflareAccountID, cfg.CloudflareAPIToken, cfg.EmbedModel, nil), nil
	default:
		return nil, nil
	}
}

func embedMissing(cfg platform.Config, provider string, batch int, dumpFull string) error {
	emb, err := newEmbedder(cfg, provider)
	if err != nil {
		return err
	}
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		n, err := search.NewIndexer(pool).EmbedMissing(ctx, emb, batch, dumpFull)
		slog.Info("embed finished", slog.String("provider", provider), slog.Int("texts", n))
		return err
	})
}

// outsideRepository refuses a dump path inside a git working tree: the full
// vectors are a lab artifact that is never versioned (ADR-0003).
func outsideRepository(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("embed: --dump-full: %w", err)
	}
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return fmt.Errorf("embed: --dump-full apunta dentro del repositorio %s; elija una ruta fuera de él", dir)
		}
		if parent := filepath.Dir(dir); parent == dir {
			return nil
		}
	}
}

func parseBench(args []string) (action, error) {
	fs := flag.NewFlagSet("embed bench", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Int("n", 0, "textos que se vectorizan con TEI para medir el ritmo")
	compare := fs.Int("compare", 0, "textos que se vectorizan con TEI y con Workers AI para compararlos")
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("embed bench: %w", err)
	}
	switch {
	case fs.NArg() > 0:
		return nil, fmt.Errorf("embed bench: argumentos inesperados: %v", fs.Args())
	case (*n > 0) == (*compare > 0):
		return nil, errors.New("embed bench: indique exactamente uno de --n o --compare, mayor que cero")
	case *n > 0:
		return func(cfg platform.Config) error { return benchThroughput(cfg, *n) }, nil
	default:
		return func(cfg platform.Config) error { return benchCompare(cfg, *compare) }, nil
	}
}

// benchTexts reads n indexed texts; ordering by their hash is a stable sample
// that does not favor old or new contracts.
func benchTexts(ctx context.Context, pool *pgxpool.Pool, n int) ([]string, error) {
	rows, err := pool.Query(ctx, `SELECT body FROM indexed_text ORDER BY text_id LIMIT $1`, n)
	if err != nil {
		return nil, fmt.Errorf("read texts: %w", err)
	}
	texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read texts: %w", err)
	}
	if len(texts) < n {
		return nil, fmt.Errorf("indexed_text tiene %d textos, menos de los %d pedidos", len(texts), n)
	}
	return texts, nil
}

// benchThroughput measures assumption A-2: texts per second of the lab
// server, writes excluded because nothing is stored.
func benchThroughput(cfg platform.Config, n int) error {
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		texts, err := benchTexts(ctx, pool, n)
		if err != nil {
			return err
		}
		tei := embed.NewTEI(cfg.TEIURL, nil)
		clock := platform.NewClock(nil)
		start, tokens := clock.Now(), 0
		for i := 0; i < len(texts); i += benchBatch {
			_, u, err := tei.Embed(ctx, texts[i:min(i+benchBatch, len(texts))], embed.KindDocument)
			if err != nil {
				return fmt.Errorf("embed texts %d onward: %w", i, err)
			}
			tokens += u.Tokens
		}
		elapsed := clock.Now().Sub(start).Seconds()
		slog.Info("embed bench", slog.Int("texts", n), slog.Int("batch", benchBatch), slog.Int("tokens", tokens),
			slog.Float64("elapsed_s", elapsed), slog.Float64("texts_per_s", float64(n)/elapsed))
		return nil
	})
}

// benchCompare measures assumption A-3: the cosine similarity between the
// vector of the lab server and that of Workers AI for the same text.
func benchCompare(cfg platform.Config, n int) error {
	if cfg.CloudflareAccountID == "" || cfg.CloudflareAPIToken == "" {
		return errors.New("embed bench --compare: faltan RADAR_CF_ACCOUNT_ID y RADAR_CF_API_TOKEN")
	}
	return withDB(cfg, func(ctx context.Context, pool *pgxpool.Pool) error {
		texts, err := benchTexts(ctx, pool, n)
		if err != nil {
			return err
		}
		local := embed.NewTEI(cfg.TEIURL, nil)
		hosted := embed.NewWorkersAI(cfg.CloudflareAccountID, cfg.CloudflareAPIToken, cfg.EmbedModel, nil)
		var sum float64
		lowest := math.Inf(1)
		for i := 0; i < len(texts); i += benchBatch {
			batch := texts[i:min(i+benchBatch, len(texts))]
			lv, _, err := local.Embed(ctx, batch, embed.KindDocument)
			if err != nil {
				return fmt.Errorf("tei: %w", err)
			}
			hv, _, err := hosted.Embed(ctx, batch, embed.KindDocument)
			if err != nil {
				return fmt.Errorf("workersai: %w", err)
			}
			for j := range batch {
				c := cosine(lv[j], hv[j])
				sum, lowest = sum+c, math.Min(lowest, c)
			}
		}
		slog.Info("embed compare", slog.Int("texts", n), slog.String("hosted_model", cfg.EmbedModel),
			slog.Float64("mean_cosine", sum/float64(n)), slog.Float64("min_cosine", lowest))
		return nil
	})
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	return dot / math.Sqrt(na*nb)
}
