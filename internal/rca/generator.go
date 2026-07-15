package rca

import (
	"context"
	"fmt"

	"github.com/farhaan-shamsee/rca-agent/internal/llm"
)

// Generator orchestrates RCA document generation via an LLM.
type Generator struct {
	llmClient llm.Client
}

// NewGenerator creates a Generator with the given LLM client.
func NewGenerator(client llm.Client) *Generator {
	return &Generator{llmClient: client}
}

// Generate builds a prompt from the input and calls the LLM to produce an RCA document.
func (g *Generator) Generate(ctx context.Context, input GenerateInput) (string, error) {
	prompt := BuildPrompt(input)

	result, err := g.llmClient.Generate(ctx, prompt)
	if err != nil {
		return "", fmt.Errorf("generate rca: %w", err)
	}

	return result, nil
}
