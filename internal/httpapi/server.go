// Package httpapi is the HTTP adapter: routing, request logging, metrics,
// the error envelope and the compiled web interface.
package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

// Deps carries the services the handlers call. Each task adds its own.
type Deps struct {
	DB     *pgxpool.Pool
	Search *search.Service
	// UI is the compiled web interface; nil serves a page saying it was not
	// built.
	UI fs.FS
}

// handlerDeps are the handlers' dependencies as interfaces, so tests can
// replace the search and catalog reads.
type handlerDeps struct {
	db        *pgxpool.Pool
	search    searchService
	catalog   tenderCatalog
	contracts contractCatalog
	// lab exposes the laboratory-only search variants (RADAR_DEPLOYMENT=lab).
	lab bool
	ui  fs.FS
}

// Timeouts bound slow clients so a single connection cannot hold the one
// container instance the public deployment runs on.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
)

// readyTimeout keeps a hung database from holding a readiness probe open.
const readyTimeout = 2 * time.Second

// NewServer builds the HTTP server; it logs through slog.Default.
func NewServer(cfg platform.Config, deps Deps) *http.Server {
	return &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: newHandler(slog.Default(), prometheus.NewRegistry(), handlerDeps{
			db:        deps.DB,
			search:    deps.Search,
			catalog:   pgTenderCatalog{pool: deps.DB},
			contracts: pgContractCatalog{pool: deps.DB},
			lab:       cfg.Deployment == "lab",
			ui:        deps.UI,
		}),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

func newHandler(log *slog.Logger, reg *prometheus.Registry, d handlerDeps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", statusOK)
	mux.HandleFunc("GET /readyz", readiness(d.db))
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /v1/tenders", searchTenders(d.search, d.catalog))
	mux.HandleFunc("GET /v1/contracts", searchContracts(d.search, d.contracts, d.lab))
	registerUI(mux, d.ui)
	registerPoolMetrics(reg, d.db)
	return instrument(mux, log, newMetrics(reg))
}

func statusOK(w http.ResponseWriter, _ *http.Request) {
	writeStatus(w, http.StatusOK, `{"status":"ok"}`)
}

// readiness answers 503 while the database is unreachable, so the platform
// stops routing traffic that could only fail.
func readiness(db *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			writeStatus(w, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
			return
		}
		statusOK(w, r)
	}
}

func writeStatus(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(body))
}

func registerPoolMetrics(reg prometheus.Registerer, db *pgxpool.Pool) {
	reg.MustRegister(
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_pool_acquired_conns",
			Help: "Database connections currently checked out of the pool.",
		}, func() float64 { return float64(db.Stat().AcquiredConns()) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_pool_max_conns",
			Help: "Maximum size of the database connection pool.",
		}, func() float64 { return float64(db.Stat().MaxConns()) }),
	)
}

type metrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newMetrics(reg prometheus.Registerer) metrics {
	m := metrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "HTTP requests by route pattern and status code.",
		}, []string{"route", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency by route pattern.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route"}),
	}
	reg.MustRegister(m.requests, m.duration)
	return m
}

// instrument wraps mux so every request gets an id, one log line and its
// metrics. The route label is the matched pattern, not the raw path, to keep
// label cardinality bounded.
func instrument(mux *http.ServeMux, log *slog.Logger, m metrics) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := uuid.NewString()
		w.Header().Set("X-Request-Id", requestID)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		var route string
		timer := prometheus.NewTimer(prometheus.ObserverFunc(func(seconds float64) {
			m.duration.WithLabelValues(route).Observe(seconds)
		}))

		mux.ServeHTTP(rec, r)

		route = routeOf(r)
		elapsed := timer.ObserveDuration()
		m.requests.WithLabelValues(route, strconv.Itoa(rec.status)).Inc()
		log.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("request_id", requestID),
			slog.String("route", route),
			slog.String("method", r.Method),
			slog.Int("status", rec.status),
			slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
		)
	})
}

// routeOf returns the pattern ServeMux matched, without its method prefix.
func routeOf(r *http.Request) string {
	if r.Pattern == "" {
		return "unmatched"
	}
	if _, path, ok := strings.Cut(r.Pattern, " "); ok {
		return path
	}
	return r.Pattern
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
