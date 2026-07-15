package gather

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type mockGatherer struct {
	GatherFunc func(ctx context.Context) (*Result, error)
}

func (m *mockGatherer) Gather(ctx context.Context) (*Result, error) {
	return m.GatherFunc(ctx)
}

func TestGatherAll(t *testing.T) {
	tests := []struct {
		name        string
		gatherers   []Gatherer
		wantResults int
		wantWarning string
	}{
		{
			name: "all succeed",
			gatherers: []Gatherer{
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return &Result{Source: "A", Data: "data-a"}, nil
				}},
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return &Result{Source: "B", Data: "data-b"}, nil
				}},
			},
			wantResults: 2,
		},
		{
			name: "one fails with warning",
			gatherers: []Gatherer{
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return nil, errors.New("k8s events: connection refused")
				}},
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return &Result{Source: "Git", Data: "commits"}, nil
				}},
			},
			wantResults: 1,
			wantWarning: "k8s events: connection refused",
		},
		{
			name: "all fail",
			gatherers: []Gatherer{
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return nil, errors.New("fail-1")
				}},
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return nil, errors.New("fail-2")
				}},
			},
			wantResults: 0,
			wantWarning: "fail-1",
		},
		{
			name: "empty data skipped",
			gatherers: []Gatherer{
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return &Result{Source: "Empty", Data: ""}, nil
				}},
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return &Result{Source: "Full", Data: "content"}, nil
				}},
			},
			wantResults: 1,
		},
		{
			name: "nil result skipped",
			gatherers: []Gatherer{
				&mockGatherer{GatherFunc: func(_ context.Context) (*Result, error) {
					return nil, nil
				}},
			},
			wantResults: 0,
		},
		{
			name:        "no gatherers",
			gatherers:   nil,
			wantResults: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			results := GatherAll(context.Background(), &buf, tt.gatherers...)

			if len(results) != tt.wantResults {
				t.Errorf("got %d results, want %d", len(results), tt.wantResults)
			}

			if tt.wantWarning != "" && !strings.Contains(buf.String(), tt.wantWarning) {
				t.Errorf("warnings %q missing %q", buf.String(), tt.wantWarning)
			}
		})
	}
}

func TestGatherAll_ContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var called bool
	g := &mockGatherer{GatherFunc: func(ctx context.Context) (*Result, error) {
		called = true
		return nil, ctx.Err()
	}}

	var buf bytes.Buffer
	results := GatherAll(ctx, &buf, g)

	if !called {
		t.Error("gatherer was not called")
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}
