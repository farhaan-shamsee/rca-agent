package rca

import (
	"strings"
	"testing"
)

func TestBuildPrompt(t *testing.T) {
	tests := []struct {
		name     string
		input    GenerateInput
		contains []string
	}{
		{
			name: "all fields populated",
			input: GenerateInput{
				Description: "fixed broken deployment image tag",
				Cluster:     "test-cluster",
				Severity:    "high",
				Date:        "2026-04-19",
			},
			contains: []string{
				"fixed broken deployment image tag",
				"test-cluster",
				"high",
				"2026-04-19",
				"## Summary",
				"## Timeline",
				"## Root Cause",
				"## Fix Applied",
				"## Prevention",
				"NEVER fabricate",
				"[UNKNOWN — operator to fill in]",
				"[INFERRED — operator to verify]",
				"[ASSUMED]",
			},
		},
		{
			name: "empty cluster defaults to unknown",
			input: GenerateInput{
				Description: "restarted pod",
				Cluster:     "",
				Severity:    "low",
				Date:        "2026-04-19",
			},
			contains: []string{
				"restarted pod",
				"unknown",
				"low",
			},
		},
		{
			name: "with context sections",
			input: GenerateInput{
				Description: "fixed node scaling",
				Cluster:     "test-cluster",
				Severity:    "medium",
				Date:        "2026-04-19",
				Context: []ContextSection{
					{Source: "Kubernetes Warning Events", Data: "pod/foo CrashLoopBackOff"},
					{Source: "Recent Git Commits", Data: "abc123 fix: node scaling"},
				},
			},
			contains: []string{
				"=== GATHERED CLUSTER CONTEXT ===",
				"--- Kubernetes Warning Events ---",
				"pod/foo CrashLoopBackOff",
				"--- Recent Git Commits ---",
				"abc123 fix: node scaling",
				"=== END GATHERED CONTEXT ===",
				"correlate events",
			},
		},
		{
			name: "nil context omits context block",
			input: GenerateInput{
				Description: "restarted pod",
				Cluster:     "test-cluster",
				Severity:    "low",
				Date:        "2026-04-19",
				Context:     nil,
			},
			contains: []string{
				"restarted pod",
				"test-cluster",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildPrompt(tt.input)
			for _, substr := range tt.contains {
				if !strings.Contains(got, substr) {
					t.Errorf("prompt missing %q", substr)
				}
			}
		})
	}
}

func TestDetectPlatform(t *testing.T) {
	tests := []struct {
		name  string
		input GenerateInput
		want  string
	}{
		{
			name:  "k3d in cluster name",
			input: GenerateInput{Cluster: "k3d-rca-test"},
			want:  "k3d/k3s",
		},
		{
			name:  "k3s in context data",
			input: GenerateInput{Cluster: "rca-test", Context: []ContextSection{{Source: "Kubernetes Warning Events", Data: "Server Version: v1.31.5+k3s1"}}},
			want:  "k3d/k3s",
		},
		{
			name:  "eks in cluster name",
			input: GenerateInput{Cluster: "prod-eks-cluster"},
			want:  "EKS (AWS)",
		},
		{
			name:  "amazonaws in context",
			input: GenerateInput{Cluster: "prod", Context: []ContextSection{{Source: "Kubernetes Warning Events", Data: "failed to pull ecr.amazonaws.com/myapp:latest"}}},
			want:  "EKS (AWS)",
		},
		{
			name:  "gke in cluster name",
			input: GenerateInput{Cluster: "gke-prod-us-central"},
			want:  "GKE (Google Cloud)",
		},
		{
			name:  "aks in cluster name",
			input: GenerateInput{Cluster: "aks-prod-eu"},
			want:  "AKS (Azure)",
		},
		{
			name:  "unknown defaults to Kubernetes",
			input: GenerateInput{Cluster: "rca-test", Description: "restarted pod"},
			want:  "Kubernetes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectPlatform(tt.input)
			if got != tt.want {
				t.Errorf("detectPlatform() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildPrompt_TypoRule(t *testing.T) {
	got := BuildPrompt(GenerateInput{
		Description: "test",
		Cluster:     "c",
		Severity:    "low",
		Date:        "2026-01-01",
	})
	if !strings.Contains(got, "LIKELY TYPO") {
		t.Error("prompt should contain typo-handling rule")
	}
	if !strings.Contains(got, "operator to verify") {
		t.Error("prompt should instruct LLM to ask operator to verify unclear terms")
	}
}

func TestBuildPrompt_NilContextNoContextBlock(t *testing.T) {
	got := BuildPrompt(GenerateInput{
		Description: "test",
		Cluster:     "c",
		Severity:    "low",
		Date:        "2026-01-01",
	})
	if strings.Contains(got, "GATHERED CLUSTER CONTEXT") {
		t.Error("prompt should not contain context block when Context is nil")
	}
}
