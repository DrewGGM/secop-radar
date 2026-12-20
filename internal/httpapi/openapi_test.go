package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
)

const openAPIPath = "../../api/openapi.yaml"

var (
	specOnce   sync.Once
	specRouter routers.Router
	specErr    error
)

// openAPIRouter loads and validates api/openapi.yaml once per test binary.
func openAPIRouter(t *testing.T) routers.Router {
	t.Helper()
	specOnce.Do(func() {
		doc, err := openapi3.NewLoader().LoadFromFile(openAPIPath)
		if err != nil {
			specErr = err
			return
		}
		// NewRouter validates the document before building the routes.
		specRouter, specErr = legacy.NewRouter(doc)
	})
	if specErr != nil {
		t.Fatalf("%s: %v", openAPIPath, specErr)
	}
	return specRouter
}

// validateResponse checks one recorded response against the operation the
// request matches in api/openapi.yaml.
func validateResponse(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) error {
	t.Helper()
	route, params, err := openAPIRouter(t).FindRoute(req)
	if err != nil {
		return err
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	return openapi3filter.ValidateResponse(t.Context(), in)
}

func assertConforms(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	if err := validateResponse(t, req, rec); err != nil {
		t.Errorf("%s %s → %d does not conform to %s: %v\nbody: %s", req.Method, req.URL, rec.Code, openAPIPath, err, rec.Body)
	}
}

// TestOpenAPIConformance sends one request per documented response of every
// operation and validates what comes back, except the 200 of /readyz, which
// needs a database and is checked by TestReadyzWithTheDatabaseUp. The
// responses of /v1/contracts are sent by contracts_test.go, and the handlers'
// own tests validate every other response they record through the same check.
func TestOpenAPIConformance(t *testing.T) {
	updated := watermark
	cases := []struct {
		name    string
		path    string
		catalog *fakeCatalog
		search  searchService
		want    int
	}{
		{"healthz", "/healthz", nil, nil, http.StatusOK},
		{"readyz with the database down", "/readyz", nil, nil, http.StatusServiceUnavailable},
		{"tenders with results", "/v1/tenders?q=papeleria", &fakeCatalog{rows: catalogRows, updatedAt: &updated}, &fakeSearcher{resp: twoHits}, http.StatusOK},
		{"tenders without ingestion", "/v1/tenders?q=papeleria", &fakeCatalog{}, &fakeSearcher{}, http.StatusOK},
		{"tenders with empty q", "/v1/tenders?q=", &fakeCatalog{}, &fakeSearcher{}, http.StatusBadRequest},
		{"tenders with unknown variant", "/v1/tenders?q=a&variant=xyz", &fakeCatalog{}, &fakeSearcher{}, http.StatusBadRequest},
		{"tenders failing inside", "/v1/tenders?q=a", &fakeCatalog{}, &fakeSearcher{err: errDatabase}, http.StatusInternalServerError},
		{"tenders out of time", "/v1/tenders?q=a", &fakeCatalog{}, &fakeSearcher{err: errTimeout}, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quiet(t)
			s := newAPIServer(t, tc.search, tc.catalog)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			s.handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tc.want, rec.Body)
			}
			if err := validateResponse(t, req, rec); err != nil {
				t.Fatalf("response does not conform to %s: %v\nbody: %s", openAPIPath, err, rec.Body)
			}
		})
	}
}

// TestOpenAPIConformanceRejectsDrift proves the check is not vacuous: a body
// that drops a required field, or an undocumented status, fails it.
func TestOpenAPIConformanceRejectsDrift(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"missing source", http.StatusOK, `{"results":[],"variant":"fts","degraded":false,"next_cursor":null}`},
		{"error without code", http.StatusBadRequest, `{"error":{"message":"x"}}`},
		{"undocumented status", http.StatusTeapot, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/tenders?q=a", nil)
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			rec.WriteHeader(tc.status)
			_, _ = rec.WriteString(tc.body)
			err := validateResponse(t, req, rec)
			if err == nil || strings.TrimSpace(err.Error()) == "" {
				t.Fatalf("validateResponse accepted %d %s", tc.status, tc.body)
			}
		})
	}
}
