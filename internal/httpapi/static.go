package httpapi

import (
	"io/fs"
	"net/http"
	"strings"
)

// notBuiltPage answers / when the binary was compiled without the interface,
// so a missing build shows up as a clear message instead of a 404.
const notBuiltPage = `<!doctype html>
<html lang="es">
<head><meta charset="utf-8"><title>secop-radar</title></head>
<body>
<main>
<h1>Interfaz no compilada</h1>
<p>Este binario se compiló sin la interfaz web. Compílela con <code>pnpm --dir web build</code>
y vuelva a compilar el binario con <code>go build -tags ui ./cmd/radar</code>.
La API sigue disponible en <code>/v1/tenders</code>.</p>
</main>
</body>
</html>
`

// registerUI serves the compiled interface: index.html at / and the files
// Vite writes under assets/. Only those two patterns are registered, so any
// other path is still a 404 for the router and the metrics.
func registerUI(mux *http.ServeMux, ui fs.FS) {
	index, err := readIndex(ui)
	if err != nil {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
			writeHTML(w, []byte(notBuiltPage))
		})
		return
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		// The page names the hashed assets of the current build, so it must
		// be revalidated after every deployment.
		w.Header().Set("Cache-Control", "no-cache")
		writeHTML(w, index)
	})
	mux.Handle("GET /assets/", assets(ui))
}

func readIndex(ui fs.FS) ([]byte, error) {
	if ui == nil {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(ui, "index.html")
}

// assets serves files only: a directory is a 404 rather than a listing.
// Vite puts a content hash in every asset name, so a name never changes
// content and the browser may keep it; a 404 is not marked that way, because
// the file may exist after the next deployment.
func assets(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, err := fs.Stat(ui, strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

func writeHTML(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
