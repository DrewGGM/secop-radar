// Package embed is the anti-corruption layer towards the embedding providers
// (ADR-0003): Text Embeddings Inference in the lab and Workers AI online, both
// serving Qwen3-Embedding-0.6B, so that documents vectorized locally and
// queries vectorized in the cloud share one space (A-3, not measured yet).
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// InputKind says which side of the retrieval a text is on: the model card
// asks for a task instruction on queries and none on documents.
type InputKind int

const (
	KindDocument InputKind = iota
	KindQuery
)

// Usage is what one call consumed; CostUSD is zero for the local server.
type Usage struct {
	Tokens  int
	CostUSD float64
}

// Embedder turns texts into vectors of the model named by Model, one per text
// and in the same order.
type Embedder interface {
	Embed(ctx context.Context, texts []string, kind InputKind) ([][]float32, Usage, error)
	Model() string
}

// ErrUnavailable wraps every failure of a provider: the caller degrades to
// the lexical branch instead of telling one failure from another.
var ErrUnavailable = errors.New("embedding provider unavailable")

// Model is the identifier stored with every vector. Both adapters report it,
// because a vector of the local server and one of Workers AI are meant to be
// interchangeable (A-3); search is to reject mixing models (ADR-0003, T-011).
const Model = "Qwen/Qwen3-Embedding-0.6B"

const (
	// queryInstruction is the retrieval instruction of the Qwen3-Embedding
	// model card, in its "Instruct: ...\nQuery:..." form.
	queryInstruction = "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"
	// queryTimeout bounds a query call (architecture.md §10); a batch of
	// documents gets documentTimeout, since it is a job, not a request.
	queryTimeout    = 5 * time.Second
	documentTimeout = 2 * time.Minute
	dims            = 1024
)

// prepare applies the instruction of kind, the same way in every adapter.
func prepare(texts []string, kind InputKind) []string {
	if kind != KindQuery {
		return texts
	}
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = queryInstruction + t
	}
	return out
}

func timeout(kind InputKind) time.Duration {
	if kind == KindQuery {
		return queryTimeout
	}
	return documentTimeout
}

// postJSON sends body to endpoint and decodes a 200 answer into out. Errors name
// the status only: neither the request headers, which carry the token, nor
// the bodies, which carry the texts, leave this function.
func postJSON(ctx context.Context, hc *http.Client, endpoint, token string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("%w: encode request: %w", ErrUnavailable, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%w: build request: %w", ErrUnavailable, redactURL(err))
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: decode response: %w", ErrUnavailable, err)
	}
	return nil
}

// redactURL drops the URL from a request or transport error: the Workers AI
// URL holds the account id.
func redactURL(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		return fmt.Errorf("%s: %w", uerr.Op, uerr.Err)
	}
	return err
}

// checkVectors verifies the provider answered one vector of the model's size
// per text.
func checkVectors(vs [][]float32, n int) error {
	if len(vs) != n {
		return fmt.Errorf("%w: %d vectors for %d texts", ErrUnavailable, len(vs), n)
	}
	for i, v := range vs {
		if len(v) != dims {
			return fmt.Errorf("%w: vector %d has %d dimensions, want %d", ErrUnavailable, i, len(v), dims)
		}
	}
	return nil
}
