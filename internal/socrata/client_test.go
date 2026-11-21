package socrata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testDataset = "p6dx-8zbt"

var orderedQuery = Query{Dataset: testDataset, Order: ":id", PageSize: 2}

// newTestClient points a client at srv with backoff shrunk to milliseconds so
// retry tests stay fast.
func newTestClient(srv *httptest.Server, token string) *Client {
	c := New(Options{BaseURL: srv.URL, AppToken: token, HTTP: srv.Client()})
	c.backoffBase = time.Millisecond
	c.backoffCap = 4 * time.Millisecond
	return c
}

// rowServer stands in for recorded pages: it serves n synthetic rows, made-up
// ids without documents of real people, honouring $limit and $offset.
func rowServer(t *testing.T, n int, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	rows := make([]map[string]any, n)
	for i := range rows {
		rows[i] = map[string]any{"id_del_proceso": fmt.Sprintf("CO1.REQ.%d", i)}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		limit, _ := strconv.Atoi(r.URL.Query().Get("$limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("$offset"))
		end := min(offset+limit, len(rows))
		_ = json.NewEncoder(w).Encode(rows[min(offset, end):end])
	}))
	t.Cleanup(srv.Close)
	return srv
}

// staticServer answers body to every request after handing it to inspect.
func staticServer(t *testing.T, body string, inspect func(*http.Request)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if inspect != nil {
			inspect(r)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func collect(t *testing.T, c *Client, q Query) ([]Page, error) {
	t.Helper()
	var pages []Page
	for p, err := range c.Pages(t.Context(), q) {
		if err != nil {
			return pages, err
		}
		pages = append(pages, p)
	}
	return pages, nil
}

func TestPageURLBuildsSoQLQuery(t *testing.T) {
	q := Query{Dataset: testDataset, Select: []string{"id_del_proceso", "fecha_de_ultima_publicaci"},
		Where: "fecha_de_ultima_publicaci > '2026-01-01T00:00:00'", Order: "id_del_proceso"}
	got := []string{
		New(Options{BaseURL: "https://www.datos.gov.co"}).pageURL(q, 1000, 3000).String(),
		New(Options{BaseURL: "https://www.datos.gov.co/"}).pageURL(Query{Dataset: testDataset, Order: ":id"}, 10, 0).String(),
	}
	want := []string{
		"https://www.datos.gov.co/resource/p6dx-8zbt.json?%24limit=1000&%24offset=3000&%24order=id_del_proceso" +
			"&%24select=id_del_proceso%2Cfecha_de_ultima_publicaci" +
			"&%24where=fecha_de_ultima_publicaci+%3E+%272026-01-01T00%3A00%3A00%27",
		"https://www.datos.gov.co/resource/p6dx-8zbt.json?%24limit=10&%24offset=0&%24order=%3Aid",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("pageURL =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPagesStopsAtFirstShortPage(t *testing.T) {
	cases := []struct {
		rows, requests int
		sizes          []int
	}{
		{rows: 5, requests: 3, sizes: []int{2, 2, 1}},
		// A full last page needs one more request to see the empty one.
		{rows: 4, requests: 3, sizes: []int{2, 2}},
		{rows: 0, requests: 1, sizes: nil},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.rows), func(t *testing.T) {
			var requests atomic.Int32
			pages, err := collect(t, newTestClient(rowServer(t, tc.rows, &requests), ""), orderedQuery)
			if err != nil {
				t.Fatalf("Pages: %v", err)
			}
			if len(pages) != len(tc.sizes) || int(requests.Load()) != tc.requests {
				t.Fatalf("got %d pages after %d requests, want %d after %d", len(pages), requests.Load(), len(tc.sizes), tc.requests)
			}
			for i, p := range pages {
				if p.Offset != 2*i || len(p.Rows) != tc.sizes[i] {
					t.Errorf("page %d = offset %d with %d rows, want offset %d with %d", i, p.Offset, len(p.Rows), 2*i, tc.sizes[i])
				}
			}
		})
	}
}

func TestPagesStopsWhenConsumerBreaks(t *testing.T) {
	var requests atomic.Int32
	for _, err := range newTestClient(rowServer(t, 10, &requests), "").Pages(t.Context(), orderedQuery) {
		if err != nil {
			t.Fatalf("Pages: %v", err)
		}
		break
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestPagesDefaultsPageSize(t *testing.T) {
	var limit string
	srv := staticServer(t, "[]", func(r *http.Request) { limit = r.URL.Query().Get("$limit") })
	if _, err := collect(t, newTestClient(srv, ""), Query{Dataset: testDataset, Order: ":id"}); err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if limit != strconv.Itoa(defaultPageSize) {
		t.Fatalf("$limit = %q, want %d", limit, defaultPageSize)
	}
}

func TestPagesKeepsNumbersExact(t *testing.T) {
	srv := staticServer(t, `[{"valor":12345678901234567890}]`, nil)
	pages, err := collect(t, newTestClient(srv, ""), orderedQuery)
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if got := pages[0].Rows[0]["valor"]; got != json.Number("12345678901234567890") {
		t.Fatalf("valor = %#v, want exact json.Number", got)
	}
}

func TestPagesRejectsMalformedBody(t *testing.T) {
	_, err := collect(t, newTestClient(staticServer(t, `{"not":"an array"`, nil), ""), orderedQuery)
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("err = %v, want a decode error", err)
	}
}

func TestPagesRequiresOrder(t *testing.T) {
	var requests atomic.Int32
	_, err := collect(t, newTestClient(rowServer(t, 1, &requests), ""), Query{Dataset: testDataset})
	if err == nil || !strings.Contains(err.Error(), "Order") {
		t.Fatalf("err = %v, want one naming Order", err)
	}
	if requests.Load() != 0 {
		t.Fatal("a request was sent without $order")
	}
}

// TestAppTokenHeader covers a retried page and the metadata request.
func TestAppTokenHeader(t *testing.T) {
	for _, token := range []string{"test-token", ""} {
		t.Run("token="+token, func(t *testing.T) {
			var requests, wellFormed atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if slices.Equal(r.Header.Values("X-App-Token"), strings.Fields(token)) {
					wellFormed.Add(1)
				}
				if requests.Add(1) == 1 {
					w.WriteHeader(http.StatusTooManyRequests)
				}
				body := `[{"a":"1"}]`
				if strings.HasPrefix(r.URL.Path, "/api/views/") {
					body = `{"columns":[]}`
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			c := newTestClient(srv, token)
			if pages, err := collect(t, c, orderedQuery); err != nil || len(pages) != 1 {
				t.Fatalf("Pages = %d pages, %v; want 1 page", len(pages), err)
			}
			if _, err := c.Columns(t.Context(), testDataset); err != nil {
				t.Fatalf("Columns: %v", err)
			}
			if requests.Load() != 3 || wellFormed.Load() != 3 {
				t.Fatalf("%d of %d requests had the expected X-App-Token, want 3 of 3", wellFormed.Load(), requests.Load())
			}
		})
	}
}

// failingServer answers status for the first failures requests and an empty
// page afterwards.
func failingServer(t *testing.T, status, failures int, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if int(requests.Add(1)) <= failures {
			http.Error(w, `{"message":"busy"}`, status)
			return
		}
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRetriesTransientStatuses(t *testing.T) {
	for _, status := range []int{429, 500, 502, 503, 504} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var requests atomic.Int32
			if _, err := collect(t, newTestClient(failingServer(t, status, 2, &requests), ""), orderedQuery); err != nil {
				t.Fatalf("Pages: %v", err)
			}
			if got := requests.Load(); got != 3 {
				t.Fatalf("requests = %d, want 3", got)
			}
		})
	}
}

func TestStopsRetrying(t *testing.T) {
	cases := []struct {
		name             string
		status, requests int
		mentions         string
	}{
		{"gives up after five retries", http.StatusServiceUnavailable, 1 + maxRetries, "503"},
		{"does not retry client errors", http.StatusBadRequest, 1, "busy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			_, err := collect(t, newTestClient(failingServer(t, tc.status, 1000, &requests), ""), orderedQuery)
			if err == nil || !strings.Contains(err.Error(), tc.mentions) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.mentions)
			}
			if got := int(requests.Load()); got != tc.requests {
				t.Fatalf("requests = %d, want %d", got, tc.requests)
			}
		})
	}
}

func TestBackoffGrowsExponentiallyWithJitter(t *testing.T) {
	base, ceiling := time.Second, 30*time.Second
	for attempt, top := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		top *= time.Second
		seen := map[time.Duration]bool{}
		for range 200 {
			d := backoff(base, ceiling, attempt)
			if d < top/2 || d > top {
				t.Fatalf("attempt %d: backoff %v outside [%v, %v]", attempt, d, top/2, top)
			}
			seen[d] = true
		}
		if len(seen) < 2 {
			t.Fatalf("attempt %d: backoff has no jitter", attempt)
		}
	}
	if d := backoff(base, ceiling, 200); d < ceiling/2 || d > ceiling {
		t.Fatalf("backoff for a huge attempt = %v, want within the ceiling", d)
	}
}

func TestBackoffStopsWhenContextIsCancelled(t *testing.T) {
	c := &Client{backoffBase: time.Hour, backoffCap: time.Hour}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.wait(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait = %v, want context.Canceled", err)
	}
}

func TestPageTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := newTestClient(srv, "")
	c.pageTimeout = 20 * time.Millisecond
	if _, err := collect(t, c, orderedQuery); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestMaxConcurrency(t *testing.T) {
	var inFlight, peak atomic.Int32
	full, release, fullOnce := make(chan struct{}), make(chan struct{}), &sync.Once{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		if n == maxConcurrent {
			fullOnce.Do(func() { close(full) })
		}
		<-release
		_, _ = w.Write([]byte(`{"columns":[]}`))
	}))
	defer srv.Close()
	// Asking for more than the governor allows must still be capped at 4.
	c := New(Options{BaseURL: srv.URL, HTTP: srv.Client(), MaxConcurrent: 10})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := c.Columns(t.Context(), testDataset); err != nil {
				t.Errorf("Columns: %v", err)
			}
		})
	}
	select {
	case <-full:
	case <-time.After(5 * time.Second):
		t.Fatal("never reached 4 concurrent requests")
	}
	// Give a fifth request the chance to slip through if the governor leaks.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := peak.Load(); got != maxConcurrent {
		t.Fatalf("peak concurrent requests = %d, want %d", got, maxConcurrent)
	}
}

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

func TestColumnsListsFieldNames(t *testing.T) {
	var path string
	srv := staticServer(t, `{"id":"hgi6-6wh3","columns":[`+
		`{"fieldName":"id_procedimiento","name":"ID Procedimiento"},`+
		`{"fieldName":":@computed_region_abcd","name":"Region"},`+
		`{"fieldName":"nit_entidad","name":"NIT Entidad"}]}`,
		func(r *http.Request) { path = r.URL.Path })
	got, err := newTestClient(srv, "").Columns(t.Context(), "hgi6-6wh3")
	if err != nil {
		t.Fatalf("Columns: %v", err)
	}
	if strings.Join(got, ",") != "id_procedimiento,nit_entidad" {
		t.Fatalf("Columns = %v, want [id_procedimiento nit_entidad]", got)
	}
	if path != "/api/views/hgi6-6wh3.json" {
		t.Fatalf("path = %q, want /api/views/hgi6-6wh3.json", path)
	}
}
