// Package socrata is the anti-corruption layer towards the datos.gov.co SODA
// API: it pages through a dataset without overloading the source and never
// talks to any origin other than the configured one.
package socrata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// maxConcurrent is the governor of TH-27: the lab ingestion must not
	// become a force multiplier against a public source.
	maxConcurrent = 4
	// defaultPageSize is assumption A-5, measured in T-009.
	defaultPageSize = 50000
	maxRetries      = 5
	// pageTimeout bounds each attempt at a page, body included
	// (architecture.md §10); backoff waits are not counted in it.
	pageTimeout = 60 * time.Second
	backoffBase = time.Second
	backoffCap  = 30 * time.Second
	// maxBodyBytes bounds the bytes read from one response, not memory: the
	// rows decode to maps several times the size of their JSON. Its value
	// follows the page size, which T-009 measures (A-5).
	maxBodyBytes      = 1 << 30
	errorSnippetBytes = 512
	maxRedirects      = 10
)

var (
	datasetIDPattern = regexp.MustCompile(`^[a-z0-9]{4}-[a-z0-9]{4}$`)

	errForeignHost    = errors.New("redirect to another origin rejected")
	errInvalidDataset = errors.New("invalid dataset id")
)

// Options configures a Client. HTTP is copied, never mutated: the client
// installs its own redirect policy on the copy.
type Options struct {
	BaseURL  string
	AppToken string
	HTTP     *http.Client
	// MaxConcurrent caps simultaneous requests; zero or anything above 4 means 4.
	MaxConcurrent int
}

// Query selects the rows of one dataset. Order is required because paging
// with $offset over an unordered result skips and repeats rows.
type Query struct {
	Dataset  string
	Select   []string
	Where    string
	Order    string
	PageSize int
}

// Page is one response of the paging loop; Offset is the $offset that produced it.
type Page struct {
	Offset int
	Rows   []map[string]any
}

// Client is safe for concurrent use; the request cap applies across all of
// its callers, so one Client must be shared by every ingestion.
type Client struct {
	base        *url.URL
	baseErr     error
	token       string
	http        *http.Client
	slots       chan struct{}
	pageTimeout time.Duration
	backoffBase time.Duration
	backoffCap  time.Duration
}

// New builds a Client. An invalid BaseURL is reported by the first call
// rather than here, so construction stays infallible for the wiring code.
func New(o Options) *Client {
	c := &Client{
		token:       o.AppToken,
		pageTimeout: pageTimeout,
		backoffBase: backoffBase,
		backoffCap:  backoffCap,
	}
	c.base, c.baseErr = parseBaseURL(o.BaseURL)
	n := o.MaxConcurrent
	if n <= 0 || n > maxConcurrent {
		n = maxConcurrent
	}
	c.slots = make(chan struct{}, n)
	hc := &http.Client{}
	if o.HTTP != nil {
		copied := *o.HTTP
		hc = &copied
	}
	hc.CheckRedirect = c.checkRedirect
	c.http = hc
	return c
}

func parseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("socrata base url: %w", err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, fmt.Errorf("socrata base url %q must be an http(s) origin without credentials or query", u.Redacted())
	}
	return u, nil
}

// checkRedirect keeps every request on the configured origin. Go forwards
// custom headers such as X-App-Token on redirects, so following one to
// another host would leak the token and accept data from an unknown source.
func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != c.base.Scheme || req.URL.Host != c.base.Host {
		return fmt.Errorf("%w: %s://%s", errForeignHost, req.URL.Scheme, req.URL.Host)
	}
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	return nil
}

// Pages yields the rows of q page by page and stops after the first page
// shorter than PageSize. An error is yielded once and ends the sequence.
func (c *Client) Pages(ctx context.Context, q Query) iter.Seq2[Page, error] {
	return func(yield func(Page, error) bool) {
		size, err := c.pageSize(q)
		if err != nil {
			yield(Page{}, err)
			return
		}
		for offset := 0; ; offset += size {
			var rows []map[string]any
			if err := c.fetch(ctx, c.pageURL(q, size, offset), &rows); err != nil {
				yield(Page{Offset: offset}, fmt.Errorf("socrata: page of %s at offset %d: %w", q.Dataset, offset, err))
				return
			}
			if len(rows) > 0 && !yield(Page{Offset: offset, Rows: rows}, nil) {
				return
			}
			if len(rows) < size {
				return
			}
		}
	}
}

// pageSize validates q before any request is sent and resolves its page size.
func (c *Client) pageSize(q Query) (int, error) {
	if err := c.checkDataset(q.Dataset); err != nil {
		return 0, err
	}
	if q.Order == "" {
		return 0, fmt.Errorf("socrata: query on %s needs Order for stable paging", q.Dataset)
	}
	if q.PageSize <= 0 {
		return defaultPageSize, nil
	}
	return q.PageSize, nil
}

func (c *Client) pageURL(q Query, size, offset int) *url.URL {
	u := c.base.JoinPath("resource", q.Dataset+".json")
	v := url.Values{}
	if len(q.Select) > 0 {
		v.Set("$select", strings.Join(q.Select, ","))
	}
	if q.Where != "" {
		v.Set("$where", q.Where)
	}
	v.Set("$order", q.Order)
	v.Set("$limit", strconv.Itoa(size))
	v.Set("$offset", strconv.Itoa(offset))
	u.RawQuery = v.Encode()
	return u
}

// Columns returns the field names the dataset publishes, in source order.
// System fields (":id", ":@computed_region_...") are left out because rows
// never carry them unless selected explicitly.
func (c *Client) Columns(ctx context.Context, dataset string) ([]string, error) {
	if err := c.checkDataset(dataset); err != nil {
		return nil, err
	}
	var meta struct {
		Columns []struct {
			FieldName string `json:"fieldName"`
		} `json:"columns"`
	}
	if err := c.fetch(ctx, c.base.JoinPath("api", "views", dataset+".json"), &meta); err != nil {
		return nil, fmt.Errorf("socrata: columns of %s: %w", dataset, err)
	}
	names := make([]string, 0, len(meta.Columns))
	for _, col := range meta.Columns {
		if !strings.HasPrefix(col.FieldName, ":") {
			names = append(names, col.FieldName)
		}
	}
	return names, nil
}

// checkDataset also guards the URL path: the id is joined into it, so a value
// such as "../x" or "evil.example/abcd" must never reach the request.
func (c *Client) checkDataset(dataset string) error {
	if c.baseErr != nil {
		return fmt.Errorf("socrata: %w", c.baseErr)
	}
	if !datasetIDPattern.MatchString(dataset) {
		return fmt.Errorf("socrata: %w: %q", errInvalidDataset, dataset)
	}
	return nil
}

// fetch GETs u and decodes the JSON body into out, retrying 429 and 5xx with
// exponential backoff and jitter.
func (c *Client) fetch(ctx context.Context, u *url.URL, out any) error {
	for attempt := 0; ; attempt++ {
		retry, err := c.attempt(ctx, u, out)
		if err == nil {
			return nil
		}
		if !retry {
			return err
		}
		if attempt == maxRetries {
			return fmt.Errorf("gave up after %d retries: %w", maxRetries, err)
		}
		if werr := c.wait(ctx, attempt); werr != nil {
			return errors.Join(err, werr)
		}
	}
}

// attempt holds a governor slot only while the request is in flight, so a
// caller backing off does not block the others.
func (c *Client) attempt(ctx context.Context, u *url.URL, out any) (retry bool, err error) {
	select {
	case c.slots <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-c.slots }()
	ctx, cancel := context.WithTimeout(ctx, c.pageTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("X-App-Token", c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, errorSnippetBytes))
		return retryable(resp.StatusCode), fmt.Errorf("GET %s: status %d: %s", u.Path, resp.StatusCode, snippet)
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes))
	// UseNumber keeps long identifiers and amounts exact instead of float64.
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return false, fmt.Errorf("decode %s: %w", u.Path, err)
	}
	return false, nil
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

func (c *Client) wait(ctx context.Context, attempt int) error {
	t := time.NewTimer(backoff(c.backoffBase, c.backoffCap, attempt))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// backoff doubles from base up to ceiling and keeps a random half, so
// retries grow exponentially while concurrent callers spread out.
func backoff(base, ceiling time.Duration, attempt int) time.Duration {
	d := ceiling
	if attempt < 31 {
		if e := base << attempt; e > 0 && e < ceiling {
			d = e
		}
	}
	half := d / 2
	return half + rand.N(d-half+1) //nolint:gosec // jitter needs no cryptographic randomness
}
