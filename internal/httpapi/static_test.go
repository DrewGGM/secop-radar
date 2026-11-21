package httpapi

import (
	"bytes"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/prometheus/client_golang/prometheus"
)

func uiServer(t *testing.T, ui fs.FS) func(path string) *httptest.ResponseRecorder {
	t.Helper()
	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	h := newHandler(log, prometheus.NewRegistry(), handlerDeps{db: downDB(t), ui: ui})
	return func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return rec
	}
}

func TestUINotBuiltServesNotice(t *testing.T) {
	for name, ui := range map[string]fs.FS{
		"no interface":    nil,
		"empty build":     fstest.MapFS{},
		"build w/o index": fstest.MapFS{"assets/app.js": {Data: []byte("x")}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := uiServer(t, ui)("/")
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Interfaz no compilada") {
				t.Fatalf("GET / = %d %q, want 200 with the notice", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
		})
	}
}

func TestUIServesIndexAndAssets(t *testing.T) {
	get := uiServer(t, fstest.MapFS{
		"index.html":           {Data: []byte(`<!doctype html><div id="root"></div>`)},
		"assets/index-Ab12.js": {Data: []byte("console.log(1)")},
	})

	index := get("/")
	if index.Code != http.StatusOK || index.Body.String() != `<!doctype html><div id="root"></div>` {
		t.Fatalf("GET / = %d %q, want the built index.html", index.Code, index.Body)
	}
	if index.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("index Cache-Control = %q, want no-cache", index.Header().Get("Cache-Control"))
	}

	asset := get("/assets/index-Ab12.js")
	if asset.Code != http.StatusOK || asset.Body.String() != "console.log(1)" {
		t.Fatalf("GET asset = %d %q", asset.Code, asset.Body)
	}
	if !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset Cache-Control = %q, want immutable", asset.Header().Get("Cache-Control"))
	}
}

func TestUIMissingPathsAre404(t *testing.T) {
	get := uiServer(t, fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>")},
		"assets/index-Ab12.js": {Data: []byte("x")},
	})
	for _, path := range []string{"/assets/", "/assets/missing.js", "/index.html.bak", "/v1/nothing"} {
		rec := get(path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
		if strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("GET %s is cacheable forever", path)
		}
	}
}
