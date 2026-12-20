package embed

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	testToken   = "cf-secret-token-123"
	testAccount = "acct-0042"
)

// provider answers requests in-process, as either API, and records what it
// received: the decoded inputs, the headers and the deadline of the context.
type provider struct {
	status   int
	dims     int
	inputs   []string
	header   http.Header
	path     string
	deadline time.Time
}

func (p *provider) RoundTrip(r *http.Request) (*http.Response, error) {
	p.header, p.path = r.Header.Clone(), r.URL.Path
	p.deadline, _ = r.Context().Deadline()
	var body struct {
		Input []string `json:"input"`
		Text  []string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	p.inputs = append(body.Input, body.Text...)
	rec := httptest.NewRecorder()
	if p.status != 0 {
		rec.WriteHeader(p.status)
		_, _ = rec.WriteString(`{"errors":[{"message":"bad token ` + testToken + `"}]}`)
		return rec.Result(), nil
	}
	vecs := make([][]float32, len(p.inputs))
	for i := range vecs {
		vecs[i] = make([]float32, p.dims)
		vecs[i][0] = float32(i + 1)
	}
	if body.Text != nil {
		_ = json.NewEncoder(rec).Encode(map[string]any{"success": true, "result": map[string]any{"data": vecs}})
		return rec.Result(), nil
	}
	data := make([]map[string]any, len(vecs))
	for i, v := range vecs {
		// Reversed on purpose: TEI may answer out of order and gives an index.
		data[len(vecs)-1-i] = map[string]any{"index": i, "embedding": v}
	}
	_ = json.NewEncoder(rec).Encode(map[string]any{"data": data, "usage": map[string]int{"prompt_tokens": 7}})
	return rec.Result(), nil
}

func adapters(p *provider) map[string]Embedder {
	hc := &http.Client{Transport: p}
	return map[string]Embedder{
		"tei":       NewTEI("http://tei.test:8081/", hc),
		"workersai": NewWorkersAI(testAccount, testToken, "@cf/qwen/qwen3-embedding-0.6b", hc),
	}
}

// sentBy embeds texts with one adapter and returns what reached the provider.
func sentBy(t *testing.T, name string, texts []string, kind InputKind) []string {
	t.Helper()
	p := &provider{dims: dims}
	vs, _, err := adapters(p)[name].Embed(t.Context(), texts, kind)
	if err != nil || len(vs) != len(texts) || vs[0][0] != 1 || vs[len(vs)-1][0] != float32(len(texts)) {
		t.Fatalf("%s: vectors %v, %v; want one per text in order", name, vs, err)
	}
	return p.inputs
}

func TestQueryInstructionIsAppliedAlikeByBothAdapters(t *testing.T) {
	texts := []string{"suministro de papelería", "obra civil"}
	queries := map[string][]string{}
	for name := range adapters(&provider{}) {
		if docs := sentBy(t, name, texts, KindDocument); !equal(docs, texts) {
			t.Errorf("%s sent documents as %q, want them untouched", name, docs)
		}
		queries[name] = sentBy(t, name, texts, KindQuery)
		for i, q := range queries[name] {
			if q != queryInstruction+texts[i] {
				t.Errorf("%s sent query %q, want the instruction of the model card before it", name, q)
			}
		}
	}
	if !equal(queries["tei"], queries["workersai"]) {
		t.Errorf("queries differ: tei %q, workersai %q", queries["tei"], queries["workersai"])
	}
}

func equal(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

func TestBothAdaptersReportTheSameModel(t *testing.T) {
	for name, e := range adapters(&provider{}) {
		if e.Model() != Model {
			t.Errorf("%s reports model %q, want %q", name, e.Model(), Model)
		}
	}
}

func TestQueryCallsHaveAFiveSecondDeadline(t *testing.T) {
	for name := range adapters(&provider{}) {
		for kind, want := range map[InputKind]time.Duration{KindQuery: 5 * time.Second, KindDocument: documentTimeout} {
			p := &provider{dims: dims}
			start := time.Now()
			if _, _, err := adapters(p)[name].Embed(t.Context(), []string{"x"}, kind); err != nil {
				t.Fatal(err)
			}
			end := time.Now()
			if p.deadline.Before(start.Add(want)) || p.deadline.After(end.Add(want)) {
				t.Errorf("%s kind %d: deadline %v after the call started, want %v", name, kind, p.deadline.Sub(start), want)
			}
		}
	}
}

func TestWorkersAICallsTheAccountRouteWithTheToken(t *testing.T) {
	p := &provider{dims: dims}
	_, usage, err := adapters(p)["workersai"].Embed(t.Context(), []string{"abcdef"}, KindDocument)
	if err != nil {
		t.Fatal(err)
	}
	if want := "/client/v4/accounts/" + testAccount + "/ai/run/@cf/qwen/qwen3-embedding-0.6b"; p.path != want {
		t.Errorf("path = %s, want %s", p.path, want)
	}
	if got := p.header.Get("Authorization"); got != "Bearer "+testToken {
		t.Errorf("Authorization = %q", got)
	}
	if usage.Tokens != 2 || usage.CostUSD != 2*workersAIUSDPerMTok/1e6 {
		t.Errorf("usage = %+v, want 2 estimated tokens at the Workers AI price", usage)
	}
}

func TestTEIReportsTokensAndNoCost(t *testing.T) {
	p := &provider{dims: dims}
	_, usage, err := adapters(p)["tei"].Embed(t.Context(), []string{"a"}, KindDocument)
	if err != nil || usage != (Usage{Tokens: 7}) {
		t.Errorf("usage = %+v, %v; want the server's 7 tokens and no cost", usage, err)
	}
	if p.path != "/v1/embeddings" || p.header.Get("Authorization") != "" {
		t.Errorf("path %s, Authorization %q; want /v1/embeddings without credentials", p.path, p.header.Get("Authorization"))
	}
}

func TestMalformedAnswersAreUnavailable(t *testing.T) {
	for _, p := range []*provider{{dims: 512}, {status: http.StatusTooManyRequests}, {status: http.StatusInternalServerError}} {
		for name, e := range adapters(p) {
			if _, _, err := e.Embed(t.Context(), []string{"a"}, KindQuery); !errors.Is(err, ErrUnavailable) {
				t.Errorf("%s with %+v: err = %v, want ErrUnavailable", name, *p, err)
			}
		}
	}
	failing := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":false}`))}, nil
	})}
	if _, _, err := NewWorkersAI(testAccount, testToken, "m", failing).Embed(t.Context(), []string{"a"}, KindQuery); !errors.Is(err, ErrUnavailable) {
		t.Errorf("success false: err = %v, want ErrUnavailable", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestEmbedderNeverLogsToken fails every call, with a provider that echoes the
// token in its error body and with a dead server, and checks that neither the
// errors nor anything logged carries the token, the account or the text.
func TestEmbedderNeverLogsToken(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	refused := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Host = strings.TrimPrefix(dead.URL, "http://")
		return http.DefaultTransport.RoundTrip(r)
	})}
	es := adapters(&provider{status: http.StatusUnauthorized})
	es["workersai dead"] = NewWorkersAI(testAccount, testToken, "@cf/qwen/qwen3-embedding-0.6b", refused)
	es["workersai unparsable url"] = NewWorkersAI(testAccount, testToken, "@cf/x%zz", refused)
	for name, e := range es {
		_, _, err := e.Embed(t.Context(), []string{"texto privado"}, KindQuery)
		if err == nil {
			t.Fatalf("%s: the call succeeded", name)
		}
		for _, secret := range []string{testToken, testAccount, "texto privado"} {
			if strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) {
				t.Errorf("%s: %q leaked in error %q or logs %q", name, secret, err, logs.String())
			}
		}
	}
}
