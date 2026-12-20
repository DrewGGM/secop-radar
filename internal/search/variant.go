package search

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Variant names one retrieval strategy, so each can be run and measured on its
// own (FR-8).
type Variant string

const (
	// VariantFTS is the lexical branch alone: PostgreSQL full-text search over
	// indexed_text with the Spanish configuration.
	VariantFTS Variant = "fts"
	// VariantDense is the semantic branch of ADR-0003: 400 candidates by
	// Hamming distance over emb_bin, reranked by cosine over emb_half.
	VariantDense Variant = "dense"
	// VariantDenseBinOnly drops the rerank: the first 100 by Hamming distance.
	// Laboratory only.
	VariantDenseBinOnly Variant = "dense_bin_only"
	// VariantDenseHalfHNSW takes the 400 candidates by cosine over emb_half
	// instead of Hamming distance (alternative B of ADR-0003). Laboratory only.
	VariantDenseHalfHNSW Variant = "dense_half_hnsw"
)

// defaultVariant answers requests that name no variant.
const defaultVariant = VariantFTS

// Variants lists the variants corpus c serves, in the order they are listed
// back to the caller; lab adds the laboratory-only ones. Tenders are served by
// the lexical branch only.
func Variants(c Corpus, lab bool) []Variant {
	switch {
	case c != CorpusContracts:
		return []Variant{VariantFTS}
	case lab:
		return []Variant{VariantFTS, VariantDense, VariantDenseBinOnly, VariantDenseHalfHNSW}
	default:
		return []Variant{VariantFTS, VariantDense}
	}
}

// ErrInvalidVariant reports a variant name that does not exist; its message
// lists the valid ones and never repeats the value received, which the
// client controls.
var ErrInvalidVariant = errors.New("variante inválida")

// ParseVariant turns the variant parameter of a request into one of allowed.
// An empty value selects the default variant.
func ParseVariant(s string, allowed []Variant) (Variant, error) {
	if s == "" {
		return defaultVariant, nil
	}
	if i := slices.Index(allowed, Variant(s)); i >= 0 {
		return allowed[i], nil
	}
	names := make([]string, len(allowed))
	for i, v := range allowed {
		names[i] = string(v)
	}
	return "", fmt.Errorf("%w; variantes válidas: %s", ErrInvalidVariant, strings.Join(names, ", "))
}
