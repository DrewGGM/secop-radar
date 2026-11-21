// Command radar is the single secop-radar binary; each job is a subcommand.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"secop-radar/internal/httpapi"
	"secop-radar/internal/platform"
)

const usage = `uso: radar <subcomando>

subcomandos:
  serve     sirve la API HTTP en RADAR_HTTP_ADDR
  migrate   aplica las migraciones pendientes a RADAR_DATABASE_URL`

// shutdownGrace leaves in-flight requests time to finish when the platform
// stops the container.
const shutdownGrace = 10 * time.Second

func main() {
	os.Exit(run(os.Args[1:]))
}

var commands = map[string]func(platform.Config) error{
	"serve":   serve,
	"migrate": migrate,
}

// run returns the process exit code: 1 for a runtime or configuration error,
// 2 for a usage error.
func run(args []string) int {
	if len(args) != 1 || commands[args[0]] == nil {
		_, _ = fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	cfg, err := platform.Load()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	slog.SetDefault(newLogger(os.Stdout, cfg.LogLevel))
	if err := commands[args[0]](cfg); err != nil {
		slog.Error("command failed", slog.String("command", args[0]), slog.String("error", err.Error()))
		return 1
	}
	return 0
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

func serve(cfg platform.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platform.OpenDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	srv := httpapi.NewServer(cfg, httpapi.Deps{DB: pool})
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
}

func migrate(cfg platform.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platform.OpenDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return platform.Migrate(ctx, pool)
}
