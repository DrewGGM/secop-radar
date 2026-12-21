// Package platform owns process configuration and the other few pieces every
// module shares: it is the only package that reads environment variables.
package platform

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Config is the validated configuration of one process.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	// Deployment is "lab" (full corpus, author's machine) or "demo" (public slice).
	Deployment string
	// Snapshot is the instant at which NewClock freezes "now" for reproducible
	// evaluation (ADR-0007); nil means the wall clock.
	Snapshot *time.Time
	LogLevel slog.Level
	// SocrataBaseURL is the only origin the SODA client talks to (TH-04).
	SocrataBaseURL string
	// SocrataAppToken is optional; without it requests share the per-IP quota.
	SocrataAppToken string
	// Datasets maps tenders, contracts, bids and suppliers to datos.gov.co ids.
	Datasets map[string]string
	// RawDir is where ingestion keeps its transformed pages (lab only).
	RawDir string
	// EmbedProvider is "none", "tei" (lab server at TEIURL) or "workersai"
	// (EmbedModel on Workers AI, with the Cloudflare credentials). The search
	// service of T-011 chooses its embedder by it.
	EmbedProvider string
	TEIURL        string
	EmbedModel    string
	// CloudflareAccountID and CloudflareAPIToken reach Workers AI; never logged.
	CloudflareAccountID string
	CloudflareAPIToken  string
	// PseudonymKey is the 32-byte HMAC key of ADR-0004 §4. Load leaves it
	// nil, because serve must not read it; the ingestion commands that call
	// the API fill it with LoadPseudonymKey. Never logged.
	PseudonymKey []byte
}

const (
	envHTTPAddr    = "RADAR_HTTP_ADDR"
	envDatabaseURL = "RADAR_DATABASE_URL"
	envDeployment  = "RADAR_DEPLOYMENT"
	envSnapshot    = "RADAR_SNAPSHOT"
	envLogLevel    = "RADAR_LOG_LEVEL"
	envRawDir      = "RADAR_RAW_DIR"

	envSocrataBaseURL  = "RADAR_SOCRATA_BASE_URL"
	envSocrataAppToken = "RADAR_SOCRATA_APP_TOKEN" //nolint:gosec // a variable name, not a credential

	envEmbedProvider = "RADAR_EMBED_PROVIDER"
	envTEIURL        = "RADAR_TEI_URL"
	envEmbedModel    = "RADAR_EMBED_MODEL"
	envCFAccountID   = "RADAR_CF_ACCOUNT_ID"
	envCFAPIToken    = "RADAR_CF_API_TOKEN" //nolint:gosec // a variable name, not a credential

	envPseudonymKey = "RADAR_PSEUDONYM_KEY"
)

// PseudonymKeyBytes is the length of RADAR_PSEUDONYM_KEY once decoded.
const PseudonymKeyBytes = 32

const (
	defaultSocrataBaseURL = "https://www.datos.gov.co"
	defaultRawDir         = "./data/raw"
	defaultTEIURL         = "http://localhost:8081"
	defaultEmbedModel     = "@cf/qwen/qwen3-embedding-0.6b"
)

// datasetVars defaults to the SECOP II datasets of docs/data-sources.md §1, so
// an .env without them still points at the right source.
var datasetVars = []struct{ key, env, fallback string }{
	{"tenders", "RADAR_DATASET_TENDERS", "p6dx-8zbt"},
	{"contracts", "RADAR_DATASET_CONTRACTS", "jbjy-vk9h"},
	{"bids", "RADAR_DATASET_BIDS", "hgi6-6wh3"},
	{"suppliers", "RADAR_DATASET_SUPPLIERS", "qmzu-gj57"},
}

var datasetIDPattern = regexp.MustCompile(`^[a-z0-9]{4}-[a-z0-9]{4}$`)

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
	cfg.RawDir = lookup(envRawDir, defaultRawDir)
	errs = append(errs, loadSource(&cfg)...)
	errs = append(errs, loadEmbed(&cfg)...)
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

func loadSource(cfg *Config) []error {
	var errs []error
	cfg.SocrataBaseURL = lookup(envSocrataBaseURL, defaultSocrataBaseURL)
	if err := validateSocrataBaseURL(cfg.SocrataBaseURL); err != nil {
		errs = append(errs, err)
	}
	cfg.SocrataAppToken = os.Getenv(envSocrataAppToken)
	if err := validateToken(envSocrataAppToken, cfg.SocrataAppToken); err != nil {
		errs = append(errs, err)
	}
	cfg.Datasets = make(map[string]string, len(datasetVars))
	for _, d := range datasetVars {
		id := lookup(d.env, d.fallback)
		if !datasetIDPattern.MatchString(id) {
			errs = append(errs, fmt.Errorf("%s=%q no es un identificador de conjunto de datos.gov.co (por ejemplo %s)", d.env, id, d.fallback))
		}
		cfg.Datasets[d.key] = id
	}
	return errs
}

func loadEmbed(cfg *Config) []error {
	cfg.EmbedProvider = lookup(envEmbedProvider, "none")
	cfg.TEIURL = lookup(envTEIURL, defaultTEIURL)
	cfg.EmbedModel = lookup(envEmbedModel, defaultEmbedModel)
	cfg.CloudflareAccountID = os.Getenv(envCFAccountID)
	cfg.CloudflareAPIToken = os.Getenv(envCFAPIToken)
	var errs []error
	for _, err := range []error{validateToken(envCFAPIToken, cfg.CloudflareAPIToken), validateTEIURL(cfg.TEIURL), validateEmbedModel(cfg.EmbedModel), validateEmbedProvider(cfg)} {
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func validateTEIURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "?#") {
		return fmt.Errorf("%s debe ser un origen http(s) sin credenciales (por ejemplo %s)", envTEIURL, defaultTEIURL)
	}
	return nil
}

// workersAIModel is the shape of a Workers AI model name. The name becomes a
// segment of the request path, so ".." or "?" must not reach it.
var workersAIModel = regexp.MustCompile(`^@cf/[a-z0-9._-]+/[a-z0-9._-]+$`)

// validateEmbedModel never echoes the value, which a typo could fill with
// the token.
func validateEmbedModel(model string) error {
	if !workersAIModel.MatchString(model) || strings.Contains(model, "..") {
		return fmt.Errorf("%s debe ser un modelo de Workers AI como %s", envEmbedModel, defaultEmbedModel)
	}
	return nil
}

func validateEmbedProvider(cfg *Config) error {
	switch cfg.EmbedProvider {
	case "none", "tei":
		return nil
	case "workersai":
		if cfg.CloudflareAccountID == "" || cfg.CloudflareAPIToken == "" {
			return fmt.Errorf("%s=workersai exige %s y %s", envEmbedProvider, envCFAccountID, envCFAPIToken)
		}
		return nil
	default:
		return fmt.Errorf("%s=%q no es válido; valores válidos: none, tei, workersai", envEmbedProvider, cfg.EmbedProvider)
	}
}

// validateSocrataBaseURL demands an https origin: the client sends the app
// token to it and trusts what it answers. The value is not echoed because a
// mistaken URL could carry credentials.
func validateSocrataBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s debe ser un origen https sin ruta, credenciales ni consulta (por ejemplo %s)", envSocrataBaseURL, defaultSocrataBaseURL)
	}
	return nil
}

// validateToken catches copy-paste damage without ever echoing the token.
func validateToken(name, token string) error {
	for _, r := range token {
		if r <= ' ' || r > '~' {
			return fmt.Errorf("%s contiene espacios o caracteres no imprimibles", name)
		}
	}
	return nil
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

// LoadPseudonymKey reads RADAR_PSEUDONYM_KEY, 32 bytes in hexadecimal
// (openssl rand -hex 32), and fails if it is missing or malformed. It is
// separate from Load so that only the commands that pseudonymize read it.
// The error never echoes the value.
func LoadPseudonymKey() ([]byte, error) {
	v := os.Getenv(envPseudonymKey)
	if v == "" {
		return nil, fmt.Errorf("falta %s (%d bytes en hexadecimal; openssl rand -hex %d)", envPseudonymKey, PseudonymKeyBytes, PseudonymKeyBytes)
	}
	key, err := hex.DecodeString(v)
	if err != nil || len(key) != PseudonymKeyBytes {
		return nil, fmt.Errorf("%s debe tener %d bytes en hexadecimal (%d caracteres; openssl rand -hex %d)", envPseudonymKey, PseudonymKeyBytes, 2*PseudonymKeyBytes, PseudonymKeyBytes)
	}
	return key, nil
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
