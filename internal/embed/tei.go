package embed

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// tei talks to the OpenAI-compatible /v1/embeddings route of Text Embeddings
// Inference, or of any server with that API (Q-10).
type tei struct {
	endpoint string
	hc       *http.Client
}

// NewTEI builds the lab adapter; baseURL is the server origin, such as
// http://localhost:8081. A nil hc means a fresh http.Client.
func NewTEI(baseURL string, hc *http.Client) Embedder {
	if hc == nil {
		hc = &http.Client{}
	}
	return &tei{endpoint: strings.TrimSuffix(baseURL, "/") + "/v1/embeddings", hc: hc}
}

func (t *tei) Model() string { return Model }

type teiRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type teiResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
	} `json:"usage"`
}

// Embed costs nothing: the server runs on the lab machine.
func (t *tei) Embed(ctx context.Context, texts []string, kind InputKind) ([][]float32, Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout(kind))
	defer cancel()
	var resp teiResponse
	if err := postJSON(ctx, t.hc, t.endpoint, "", teiRequest{Model: Model, Input: prepare(texts, kind)}, &resp); err != nil {
		return nil, Usage{}, err
	}
	vs := make([][]float32, len(resp.Data))
	for _, d := range resp.Data {
		if d.Index < 0 || d.Index >= len(vs) {
			return nil, Usage{}, fmt.Errorf("%w: vector index %d out of range", ErrUnavailable, d.Index)
		}
		vs[d.Index] = d.Embedding
	}
	// A repeated index leaves a nil vector, which checkVectors rejects.
	if err := checkVectors(vs, len(texts)); err != nil {
		return nil, Usage{}, err
	}
	return vs, Usage{Tokens: resp.Usage.PromptTokens}, nil
}
