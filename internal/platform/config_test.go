package platform

import (
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"
)

const validDatabaseURL = "postgres://radar@localhost:54329/radar?sslmode=disable"

var defaultDatasets = map[string]string{
	"tenders":   "p6dx-8zbt",
	"contracts": "jbjy-vk9h",
	"bids":      "hgi6-6wh3",
	"suppliers": "qmzu-gj57",
}

// setValidEnv sets every variable to a valid value so each test changes only
// the one it is about.
func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv(envHTTPAddr, ":8080")
	t.Setenv(envDatabaseURL, validDatabaseURL)
	t.Setenv(envDeployment, "lab")
	t.Setenv(envSnapshot, "")
	t.Setenv(envLogLevel, "info")
	t.Setenv(envSocrataBaseURL, "https://www.datos.gov.co")
	t.Setenv(envSocrataAppToken, "")
	t.Setenv(envRawDir, "")
	t.Setenv(envEmbedProvider, "")
	t.Setenv(envTEIURL, "")
	t.Setenv(envEmbedModel, "")
	t.Setenv(envCFAccountID, "")
	t.Setenv(envCFAPIToken, "")
	t.Setenv(envPseudonymKey, "")
	for _, d := range datasetVars {
		t.Setenv(d.env, d.fallback)
	}
}

func TestLoadValidEnvironment(t *testing.T) {
	setValidEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{
		HTTPAddr:       ":8080",
		DatabaseURL:    validDatabaseURL,
		Deployment:     "lab",
		LogLevel:       slog.LevelInfo,
		SocrataBaseURL: "https://www.datos.gov.co",
		Datasets:       defaultDatasets,
		RawDir:         "./data/raw",
		EmbedProvider:  "none",
		TEIURL:         "http://localhost:8081",
		EmbedModel:     "@cf/qwen/qwen3-embedding-0.6b",
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Load = %+v, want %+v", cfg, want)
	}
}

func TestLoadDefaultsForEmptyOptionalVariables(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envHTTPAddr, "")
	t.Setenv(envLogLevel, "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("defaults = (%q, %v), want (\":8080\", INFO)", cfg.HTTPAddr, cfg.LogLevel)
	}
}

func TestLoadDefaultsSourceForEmptyVariables(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envSocrataBaseURL, "")
	for _, d := range datasetVars {
		t.Setenv(d.env, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SocrataBaseURL != defaultSocrataBaseURL || cfg.SocrataAppToken != "" {
		t.Fatalf("source = (%q, %q), want (%q, \"\")", cfg.SocrataBaseURL, cfg.SocrataAppToken, defaultSocrataBaseURL)
	}
	if !maps.Equal(cfg.Datasets, defaultDatasets) {
		t.Fatalf("Datasets = %v, want %v", cfg.Datasets, defaultDatasets)
	}
}

func TestLoadReadsSourceOverrides(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envSocrataBaseURL, "https://datos.example.org/")
	t.Setenv(envSocrataAppToken, "AbC123token")
	t.Setenv("RADAR_DATASET_BIDS", "abcd-1234")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SocrataBaseURL != "https://datos.example.org/" || cfg.SocrataAppToken != "AbC123token" || cfg.Datasets["bids"] != "abcd-1234" {
		t.Fatalf("source = (%q, %q, %q)", cfg.SocrataBaseURL, cfg.SocrataAppToken, cfg.Datasets["bids"])
	}
}

func TestLoadReadsRawDir(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envRawDir, "/var/lib/radar/raw")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RawDir != "/var/lib/radar/raw" {
		t.Fatalf("RawDir = %q, want /var/lib/radar/raw", cfg.RawDir)
	}
}

func TestLoadAcceptsDemoDeployment(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envDeployment, "demo")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Deployment != "demo" {
		t.Fatalf("Deployment = %q, want demo", cfg.Deployment)
	}
}

func TestLoadParsesSnapshot(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envSnapshot, "2027-01-20T00:00:00Z")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)
	if cfg.Snapshot == nil || !cfg.Snapshot.Equal(want) {
		t.Fatalf("Snapshot = %v, want %v", cfg.Snapshot, want)
	}
}

func TestLoadParsesLogLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	for value, want := range cases {
		t.Run(value, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(envLogLevel, value)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.LogLevel != want {
				t.Fatalf("LogLevel = %v, want %v", cfg.LogLevel, want)
			}
		})
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name     string
		variable string
		value    string
		mentions []string
	}{
		{"deployment prod", envDeployment, "prod", []string{envDeployment, "lab", "demo"}},
		{"deployment missing", envDeployment, "", []string{envDeployment, "lab", "demo"}},
		{"snapshot not RFC 3339", envSnapshot, "2027-01-20", []string{envSnapshot, "RFC 3339"}},
		{"log level unknown", envLogLevel, "verbose", []string{envLogLevel, "debug", "info", "warn", "error"}},
		{"http addr without port", envHTTPAddr, "8080", []string{envHTTPAddr}},
		{"http addr port out of range", envHTTPAddr, ":70000", []string{envHTTPAddr}},
		{"database url missing", envDatabaseURL, "", []string{envDatabaseURL}},
		{"database url malformed", envDatabaseURL, "postgres://radar:radar@localhost:notaport/radar", []string{envDatabaseURL}},
		{"socrata url plain http", envSocrataBaseURL, "http://www.datos.gov.co", []string{envSocrataBaseURL, "https"}},
		{"socrata url with path", envSocrataBaseURL, "https://www.datos.gov.co/resource", []string{envSocrataBaseURL}},
		{"socrata url with query", envSocrataBaseURL, "https://www.datos.gov.co?x=1", []string{envSocrataBaseURL}},
		{"socrata url without host", envSocrataBaseURL, "https://", []string{envSocrataBaseURL}},
		{"socrata url unparsable", envSocrataBaseURL, "https://%zz", []string{envSocrataBaseURL}},
		{"app token with space", envSocrataAppToken, "abc def", []string{envSocrataAppToken}},
		{"app token with newline", envSocrataAppToken, "abc\n", []string{envSocrataAppToken}},
		{"dataset id malformed", "RADAR_DATASET_TENDERS", "p6dx8zbt", []string{"RADAR_DATASET_TENDERS"}},
		{"dataset id path traversal", "RADAR_DATASET_CONTRACTS", "../jbjy-vk9h", []string{"RADAR_DATASET_CONTRACTS"}},
		{"embed provider unknown", envEmbedProvider, "openai", []string{envEmbedProvider, "none", "tei", "workersai"}},
		{"workersai without credentials", envEmbedProvider, "workersai", []string{envCFAccountID, envCFAPIToken}},
		{"tei url without scheme", envTEIURL, "localhost:8081", []string{envTEIURL}},
		{"tei url with credentials", envTEIURL, "http://u:p@localhost:8081", []string{envTEIURL}},
		{"tei url with query", envTEIURL, "http://localhost:8081?x", []string{envTEIURL}},
		{"tei url with empty query", envTEIURL, "http://localhost:8081?", []string{envTEIURL}},
		{"tei url with empty fragment", envTEIURL, "http://localhost:8081#", []string{envTEIURL}},
		{"tei url with path", envTEIURL, "http://localhost:8081/v1", []string{envTEIURL}},
		{"embed model with traversal", envEmbedModel, "@cf/qwen/../../user/tokens", []string{envEmbedModel}},
		{"embed model with query", envEmbedModel, "@cf/qwen/qwen3?x", []string{envEmbedModel}},
		{"embed model with bad escape", envEmbedModel, "@cf/x%zz", []string{envEmbedModel}},
		{"cloudflare token with space", envCFAPIToken, "abc def", []string{envCFAPIToken}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(tc.variable, tc.value)
			_, err := Load()
			if err == nil {
				t.Fatalf("Load accepted %s=%q", tc.variable, tc.value)
			}
			for _, m := range tc.mentions {
				if !strings.Contains(err.Error(), m) {
					t.Errorf("error %q does not mention %q", err, m)
				}
			}
		})
	}
}

func TestLoadReportsEveryInvalidVariable(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envDeployment, "prod")
	t.Setenv(envLogLevel, "verbose")
	_, err := Load()
	if err == nil {
		t.Fatal("Load accepted two invalid variables")
	}
	for _, name := range []string{envDeployment, envLogLevel} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
}

func TestLoadNeverEchoesDatabasePassword(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envDatabaseURL, "postgres://radar:s3cr3t-pw@localhost:notaport/radar")
	_, err := Load()
	if err == nil {
		t.Fatal("Load accepted a malformed database URL")
	}
	if strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Fatalf("error leaks the password: %q", err)
	}
}

func TestLoadReadsEmbedProvider(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envEmbedProvider, "workersai")
	t.Setenv(envCFAccountID, "acct")
	t.Setenv(envCFAPIToken, "tok")
	t.Setenv(envTEIURL, "http://tei:80")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EmbedProvider != "workersai" || cfg.CloudflareAccountID != "acct" || cfg.CloudflareAPIToken != "tok" || cfg.TEIURL != "http://tei:80" {
		t.Errorf("Load = %+v", cfg)
	}
}

func TestLoadNeverEchoesSourceSecrets(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envSocrataBaseURL, "https://user:s3cr3t-pw@www.datos.gov.co")
	t.Setenv(envSocrataAppToken, "s3cr3t-token with-space")
	t.Setenv(envCFAPIToken, "s3cr3t-cf with-space")
	_, err := Load()
	if err == nil {
		t.Fatal("Load accepted credentials in the base URL and a damaged token")
	}
	for _, secret := range []string{"s3cr3t-pw", "s3cr3t-token", "s3cr3t-cf"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaks %q: %q", secret, err)
		}
	}
}

func TestLoadIgnoresPseudonymKey(t *testing.T) {
	setValidEnv(t)
	t.Setenv(envPseudonymKey, "not a key")
	cfg, err := Load()
	if err != nil || cfg.PseudonymKey != nil {
		t.Fatalf("Load = %v, %v; serve must start whatever the key holds, and without reading it", cfg.PseudonymKey, err)
	}
}

func TestLoadPseudonymKey(t *testing.T) {
	t.Setenv(envPseudonymKey, strings.Repeat("0f", 32))
	if key, err := LoadPseudonymKey(); err != nil || len(key) != 32 || key[0] != 0x0f {
		t.Fatalf("LoadPseudonymKey = %v, %v; want the 32 decoded bytes", key, err)
	}
	secret := strings.Repeat("5ec7", 15)
	for _, v := range []string{"", strings.Repeat("ab", 31), strings.Repeat("ab", 33), strings.Repeat("zz", 32), secret} {
		t.Setenv(envPseudonymKey, v)
		key, err := LoadPseudonymKey()
		if err == nil || key != nil {
			t.Fatalf("LoadPseudonymKey with %d characters = %v, %v; want an error", len(v), key, err)
		}
		if msg := err.Error(); !strings.Contains(msg, envPseudonymKey) || (v != "" && strings.Contains(msg, v)) {
			t.Errorf("error %q must name the variable and never echo the key", msg)
		}
	}
}
