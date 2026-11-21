package socrata

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRejectsOtherHost(t *testing.T) {
	var foreignHits atomic.Int32
	foreign := staticServer(t, "[]", func(*http.Request) { foreignHits.Add(1) })
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL+r.URL.RequestURI(), http.StatusFound) //nolint:gosec // the open redirect is the attack under test
	}))
	defer origin.Close()
	_, err := collect(t, newTestClient(origin, "test-token"), orderedQuery)
	if !errors.Is(err, errForeignHost) {
		t.Fatalf("err = %v, want errForeignHost", err)
	}
	if foreignHits.Load() != 0 {
		t.Fatal("the client reached a host other than RADAR_SOCRATA_BASE_URL")
	}
}

// TestRejectsDowngradeToHTTP covers a redirect that keeps the host but drops
// TLS, which would send X-App-Token in clear text.
func TestRejectsDowngradeToHTTP(t *testing.T) {
	c := New(Options{BaseURL: "https://www.datos.gov.co"})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://www.datos.gov.co/resource/p6dx-8zbt.json", nil)
	if err := c.checkRedirect(req, nil); !errors.Is(err, errForeignHost) {
		t.Fatalf("checkRedirect to http on the same host = %v, want errForeignHost", err)
	}
}

func TestRejectsInvalidDatasetIDs(t *testing.T) {
	var requests atomic.Int32
	c := newTestClient(rowServer(t, 0, &requests), "")
	for _, id := range []string{"", "../p6dx-8zbt", "evil.example/abcd-1234", "P6DX-8ZBT", "p6dx-8zbt.json", "p6dx-8zbt?x=1"} {
		if _, err := collect(t, c, Query{Dataset: id, Order: ":id"}); !errors.Is(err, errInvalidDataset) {
			t.Errorf("Pages(%q) err = %v, want errInvalidDataset", id, err)
		}
		if _, err := c.Columns(t.Context(), id); !errors.Is(err, errInvalidDataset) {
			t.Errorf("Columns(%q) err = %v, want errInvalidDataset", id, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("%d requests sent for invalid dataset ids", requests.Load())
	}
}

func TestRejectsInvalidBaseURL(t *testing.T) {
	for _, base := range []string{"", "ftp://www.datos.gov.co", "www.datos.gov.co", "https://user:pw@www.datos.gov.co", "https://www.datos.gov.co?x=1", "https://%zz"} {
		_, err := New(Options{BaseURL: base}).Columns(t.Context(), testDataset)
		if err == nil || strings.Contains(err.Error(), "pw@") {
			t.Errorf("BaseURL %q: err = %v, want a rejection that does not echo credentials", base, err)
		}
	}
}
