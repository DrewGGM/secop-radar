package embed

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

const (
	workersAIBase = "https://api.cloudflare.com/client/v4/accounts/"
	// workersAIUSDPerMTok is the price of @cf/qwen/qwen3-embedding-0.6b,
	// 0.0118 on the Workers AI model page rounded up, as in architecture.md §9
	// (read 2026-11-19 and again 2026-12-20). The free daily
	// allowance is not subtracted: costs are reported as if paid
	// (evaluation-plan.md §5).
	workersAIUSDPerMTok = 0.012
	// bytesPerToken estimates tokens, which the embedding route does not
	// report. It is an operational estimate that overstates them: on the
	// 20,000 texts of the T-010 bench, 41 % above the count of TEI. The
	// evaluation recounts tokens with the model's tokenizer (Q-34).
	bytesPerToken = 3
)

type workersAI struct {
	endpoint string
	token    string
	hc       *http.Client
}

// NewWorkersAI builds the online adapter for model, such as
// @cf/qwen/qwen3-embedding-0.6b. A nil hc means a fresh http.Client.
func NewWorkersAI(accountID, apiToken, model string, hc *http.Client) Embedder {
	if hc == nil {
		hc = &http.Client{}
	}
	return &workersAI{
		endpoint: workersAIBase + url.PathEscape(accountID) + "/ai/run/" + model,
		token:    apiToken,
		hc:       hc,
	}
}

func (w *workersAI) Model() string { return Model }

type workersAIRequest struct {
	Text []string `json:"text"`
}

type workersAIResponse struct {
	Result struct {
		Data [][]float32 `json:"data"`
	} `json:"result"`
	Success bool `json:"success"`
}

// Embed sends the texts with the instruction already applied, through the
// plain text field, so the instruction is the same one TEI receives.
func (w *workersAI) Embed(ctx context.Context, texts []string, kind InputKind) ([][]float32, Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout(kind))
	defer cancel()
	in := prepare(texts, kind)
	var resp workersAIResponse
	if err := postJSON(ctx, w.hc, w.endpoint, w.token, workersAIRequest{Text: in}, &resp); err != nil {
		return nil, Usage{}, err
	}
	if !resp.Success {
		return nil, Usage{}, fmt.Errorf("%w: the provider answered success false", ErrUnavailable)
	}
	if err := checkVectors(resp.Result.Data, len(texts)); err != nil {
		return nil, Usage{}, err
	}
	tokens := 0
	for _, t := range in {
		tokens += (len(t) + bytesPerToken - 1) / bytesPerToken
	}
	return resp.Result.Data, Usage{Tokens: tokens, CostUSD: float64(tokens) * workersAIUSDPerMTok / 1e6}, nil
}
