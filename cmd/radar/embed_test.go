package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDumpOutsideRepositoryOnly(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(repo, "data", "full.f16")
	if err := outsideRepository(inside); err == nil || !strings.Contains(err.Error(), "dentro del repositorio") {
		t.Errorf("dump inside a working tree: err = %v, want a refusal", err)
	}
	if err := outsideRepository(filepath.Join(t.TempDir(), "full.f16")); err != nil {
		t.Errorf("dump outside any working tree: err = %v", err)
	}
}

func TestParseEmbed(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	rejected := map[string][]string{
		"no provider":    {"--batch", "256"},
		"other provider": {"--provider", "openai"},
		"zero batch":     {"--provider", "tei", "--batch", "0"},
		"extra argument": {"--provider", "tei", "now"},
		"dump in a repo": {"--provider", "tei", "--dump-full", filepath.Join(repo, "full.f16")},
	}
	for name, args := range rejected {
		if _, err := parseEmbed(args); err == nil {
			t.Errorf("%s: parseEmbed(%q) accepted it", name, args)
		}
	}
	for _, args := range [][]string{{"--provider", "tei"}, {"--provider", "workersai", "--batch", "64"}, {"bench", "--n", "10"}} {
		if act, err := parseEmbed(args); err != nil || act == nil {
			t.Errorf("parseEmbed(%q) = %v", args, err)
		}
	}
}
