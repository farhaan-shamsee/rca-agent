package llm

import (
	"context"
	"errors"
)

// ErrLLMUnavailable indicates the LLM backend is not reachable.
var ErrLLMUnavailable = errors.New("llm unavailable")

// ErrEmptyResponse indicates the LLM returned an empty response.
var ErrEmptyResponse = errors.New("empty response from llm")

// Client defines the interface for generating text from an LLM.
type Client interface {
	Generate(ctx context.Context, prompt string) (string, error)
}
