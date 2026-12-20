package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
)

// benchBatch is the batch the bench sends; compose starts TEI with a client
// batch limit of 256 to match it.
const benchBatch = 256

func parseEmbed(args []string) (action, error) {
	if len(args) == 0 || args[0] != "bench" {
		return nil, errors.New("embed: falta el subcomando; por ahora solo bench")
	}
	fs := flag.NewFlagSet("embed bench", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Int("n", 0, "textos que se vectorizan con TEI para medir el ritmo")
	compare := fs.Int("compare", 0, "textos que se vectorizan con TEI y con Workers AI para compararlos")
	if err := fs.Parse(args[1:]); err != nil {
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
