package rca

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type mockClient struct {
	GenerateFunc func(ctx context.Context, prompt string) (string, error)
}

func (m *mockClient) Generate(ctx context.Context, prompt string) (string, error) {
	return m.GenerateFunc(ctx, prompt)
}

func TestGenerator_Generate(t *testing.T) {
	tests := []struct {
		name       string
		input      GenerateInput
		llmResult  string
		llmErr     error
		wantResult string
		wantErr    string
	}{
		{
			name: "successful generation",
			input: GenerateInput{
				Description: "fixed IAM role binding",
				Cluster:     "test-cluster",
				Severity:    "high",
				Date:        "2026-04-19",
			},
			llmResult:  "# RCA: IAM role binding fix\n\n## Summary\nFixed IAM role.",
			wantResult: "# RCA: IAM role binding fix\n\n## Summary\nFixed IAM role.",
		},
		{
			name: "llm error propagated",
			input: GenerateInput{
				Description: "something broke",
				Cluster:     "test-cluster",
				Severity:    "low",
				Date:        "2026-04-19",
			},
			llmErr:  errors.New("connection refused"),
			wantErr: "generate rca: connection refused",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockClient{
				GenerateFunc: func(_ context.Context, _ string) (string, error) {
					return tt.llmResult, tt.llmErr
				},
			}

			gen := NewGenerator(mock)
			got, err := gen.Generate(context.Background(), tt.input)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.wantResult {
				t.Errorf("got %q; want %q", got, tt.wantResult)
			}
		})
	}
}

func TestGenerator_Generate_PromptContainsInput(t *testing.T) {
	var capturedPrompt string

	mock := &mockClient{
		GenerateFunc: func(_ context.Context, prompt string) (string, error) {
			capturedPrompt = prompt
			return "# RCA output", nil
		},
	}

	input := GenerateInput{
		Description: "fixed node group scaling",
		Cluster:     "test-cluster",
		Severity:    "critical",
		Date:        "2026-04-19",
	}

	gen := NewGenerator(mock)
	_, err := gen.Generate(context.Background(), input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, want := range []string{"fixed node group scaling", "test-cluster", "critical", "2026-04-19"} {
		if !strings.Contains(capturedPrompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}
