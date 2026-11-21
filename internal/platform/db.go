package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"secop-radar/migrations"
)

// OpenDB builds the connection pool without connecting: a database that is
// down at start must leave the service up and reporting not ready, so callers
// learn about it from Ping or their first query. The URL is never echoed in
// errors because it carries the password; pgx redacts it from its own.
func OpenDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return pool, nil
}

// Migrate applies every pending migration in migrations.FS. Already applied
// versions are skipped, so running it again changes nothing.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (err error) {
	// Closing this *sql.DB, through the provider, leaves the pool open.
	provider, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), migrations.FS)
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	defer func() {
		if cerr := provider.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close migration provider: %w", cerr))
		}
	}()
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	slog.InfoContext(ctx, "migrations applied", slog.Int("applied", len(results)))
	return nil
}
