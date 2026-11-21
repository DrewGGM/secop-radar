package platform

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

const validDatabaseURL = "postgres://radar@localhost:54329/radar?sslmode=disable"

// setValidEnv sets every variable to a valid value so each test changes only
// the one it is about.
func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv(envHTTPAddr, ":8080")
	t.Setenv(envDatabaseURL, validDatabaseURL)
	t.Setenv(envDeployment, "lab")
	t.Setenv(envSnapshot, "")
	t.Setenv(envLogLevel, "info")
}

func TestLoadValidEnvironment(t *testing.T) {
	setValidEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{HTTPAddr: ":8080", DatabaseURL: validDatabaseURL, Deployment: "lab", LogLevel: slog.LevelInfo}
	if cfg != want {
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
