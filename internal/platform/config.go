// Package platform owns process configuration and the other few pieces every
// module shares: it is the only package that reads environment variables.
package platform

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Config is the validated configuration of one process.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	// Deployment is "lab" (full corpus, author's machine) or "demo" (public slice).
	Deployment string
	// Snapshot freezes "now" for reproducible evaluation; nil means the wall clock.
	Snapshot *time.Time
	LogLevel slog.Level
}

const (
	envHTTPAddr    = "RADAR_HTTP_ADDR"
	envDatabaseURL = "RADAR_DATABASE_URL"
	envDeployment  = "RADAR_DEPLOYMENT"
	envSnapshot    = "RADAR_SNAPSHOT"
	envLogLevel    = "RADAR_LOG_LEVEL"
)

// Load reads and validates every RADAR_* variable. It reports all invalid
// variables at once so a misconfigured deploy is fixed in one round.
func Load() (Config, error) {
	var cfg Config
	var errs []error
	collect := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	cfg.HTTPAddr = lookup(envHTTPAddr, ":8080")
	collect(validateHTTPAddr(cfg.HTTPAddr))
	cfg.DatabaseURL = os.Getenv(envDatabaseURL)
	collect(validateDatabaseURL(cfg.DatabaseURL))
	cfg.Deployment = os.Getenv(envDeployment)
	collect(validateDeployment(cfg.Deployment))
	var err error
	cfg.Snapshot, err = parseSnapshot(os.Getenv(envSnapshot))
	collect(err)
	cfg.LogLevel, err = parseLogLevel(lookup(envLogLevel, "info"))
	collect(err)
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("configuración inválida: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// lookup treats an empty variable as unset, because .env files leave optional
// variables empty rather than absent.
func lookup(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func validateHTTPAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s=%q no es una dirección host:puerto (por ejemplo :8080): %w", envHTTPAddr, addr, err)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("%s=%q tiene un puerto inválido; debe ser un número entre 0 y 65535", envHTTPAddr, addr)
	}
	return nil
}

// validateDatabaseURL never echoes the value: it carries the password. pgx
// redacts the password from its own parse errors.
func validateDatabaseURL(url string) error {
	if url == "" {
		return fmt.Errorf("%s es obligatoria", envDatabaseURL)
	}
	if _, err := pgx.ParseConfig(url); err != nil {
		return fmt.Errorf("%s no es una cadena de conexión de PostgreSQL válida: %w", envDatabaseURL, err)
	}
	return nil
}

func validateDeployment(d string) error {
	if d == "lab" || d == "demo" {
		return nil
	}
	return fmt.Errorf("%s=%q no es válido; valores válidos: lab, demo", envDeployment, d)
}

func parseSnapshot(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, fmt.Errorf("%s=%q no es una fecha RFC 3339 (por ejemplo 2027-01-20T00:00:00Z): %w", envSnapshot, v, err)
	}
	return &t, nil
}

var logLevels = map[string]slog.Level{
	"debug": slog.LevelDebug,
	"info":  slog.LevelInfo,
	"warn":  slog.LevelWarn,
	"error": slog.LevelError,
}

func parseLogLevel(v string) (slog.Level, error) {
	if level, ok := logLevels[v]; ok {
		return level, nil
	}
	return slog.LevelInfo, fmt.Errorf("%s=%q no es válido; valores válidos: debug, info, warn, error", envLogLevel, v)
}
