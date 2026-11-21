package search

import (
	"errors"
	"fmt"
	"strings"
)

// Variant names one retrieval strategy, so each can be run and measured on its
// own (FR-8).
type Variant string

// VariantFTS is the lexical branch alone: PostgreSQL full-text search over
// indexed_text with the Spanish configuration.
const VariantFTS Variant = "fts"

// defaultVariant answers requests that name no variant.
const defaultVariant = VariantFTS

// variants are the values ParseVariant accepts, in the order they are listed
// back to the caller.
var variants = []Variant{VariantFTS}

// ErrInvalidVariant reports a variant name that does not exist; its message
// lists the valid ones and never repeats the value received, which the
// client controls.
var ErrInvalidVariant = errors.New("variante inválida")

// ParseVariant turns the variant parameter of a request into a Variant. An
// empty value selects the default variant.
func ParseVariant(s string) (Variant, error) {
	if s == "" {
		return defaultVariant, nil
	}
	for _, v := range variants {
		if string(v) == s {
			return v, nil
		}
	}
	names := make([]string, len(variants))
	for i, v := range variants {
		names[i] = string(v)
	}
	return "", fmt.Errorf("%w; variantes válidas: %s", ErrInvalidVariant, strings.Join(names, ", "))
}
