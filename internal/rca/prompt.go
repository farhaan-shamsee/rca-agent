package rca

import (
	"fmt"
	"strings"
)

// ContextSection represents gathered data from one external source.
type ContextSection struct {
	Source string
	Data   string
}

// GenerateInput holds the operator-provided details for RCA generation.
type GenerateInput struct {
	Description string
	Cluster     string
	Severity    string
	Date        string
	Context     []ContextSection
}

// BuildPrompt assembles the LLM prompt from the operator's input.
func BuildPrompt(input GenerateInput) string {
	cluster := input.Cluster
	if cluster == "" {
		cluster = "unknown"
	}

	platform := detectPlatform(input)

	var contextBlock string
	if len(input.Context) > 0 {
		var sb strings.Builder
		sb.WriteString("\n=== GATHERED CLUSTER CONTEXT ===\n")
		sb.WriteString("The following data was automatically gathered from the cluster and related systems.\n")
		sb.WriteString("Use this data to inform your analysis. Correlation is not causation — note when gathered data does not clearly relate to the fix.\n\n")
		for _, c := range input.Context {
			fmt.Fprintf(&sb, "--- %s ---\n%s\n\n", c.Source, c.Data)
		}
		sb.WriteString("=== END GATHERED CONTEXT ===\n")
		contextBlock = sb.String()
	}

	contextRule := ""
	if len(input.Context) > 0 {
		contextRule = "\n- When gathered context is provided, use it to correlate events, identify patterns, and strengthen your root cause analysis.\n- If the gathered context contradicts or does not relate to the fix description, note that explicitly rather than forcing a connection."
	}

	return fmt.Sprintf(`You are a senior Kubernetes platform engineer with expertise in cloud-native infrastructure, container operations, and GitOps. You are writing a Root Cause Analysis (RCA) document based on a description of a fix that was applied.

Cluster platform: %s

STRICT RULES:
- NEVER fabricate timestamps, resource names, or details not present in the description or gathered context.
- For any information you do not have, use the placeholder: [UNKNOWN — operator to fill in]
- Tailor your analysis to the actual cluster platform (%s). Do not reference platform-specific concepts (e.g., EKS IAM roles, GKE Workload Identity, AKS managed identities) unless the platform or context explicitly indicates them.
- When a concept is mentioned, expand on what it means in the context of %s and Kubernetes.
- Prevention suggestions must be concrete and actionable (e.g., admission policies, CI image validation, alerting rules), not generic platitudes like "improve monitoring".
- If the fix description contains a term that does not map to any known Kubernetes resource, API, or component (e.g., a short abbreviation that looks like a typo), mark it with [LIKELY TYPO — operator to verify] and do NOT build technical reasoning around it. State that the term is unclear and ask the operator to clarify rather than inventing a resource or concept to match it.%s

Fix description: %s
Cluster: %s
Platform: %s
Severity: %s
Date: %s
%s
Generate the RCA using EXACTLY this Markdown structure. Do not add extra sections.

# RCA: <short title derived from the description>

**Date:** %s
**Cluster:** %s
**Severity:** %s

## Summary
One-paragraph summary of what happened and what was fixed. Be specific to the %s platform and Kubernetes domain.

## Timeline
Use ONLY timestamps from the description or gathered context. If none were given, write:
- [UNKNOWN — operator to fill in] — Issue detected / reported
- [UNKNOWN — operator to fill in] — Root cause identified
- %s — Fix applied (use today's date as the fix date)

## Root Cause
Explain the most likely root cause based on the description and gathered context. Use your knowledge of %s and Kubernetes to provide a specific technical explanation. Mark assumptions with [ASSUMED].

## Fix Applied
Describe what was changed based on the description. Expand on the technical details using your domain knowledge of %s (e.g., which Kubernetes resources, API groups, namespaces are likely involved). Mark any inferred details with [INFERRED — operator to verify].

## Prevention
List 3-5 prevention measures. Each must be a single actionable sentence naming a specific tool or check (e.g., Kyverno policy, CI conftest step, Prometheus alert rule, ArgoCD PreSync hook). No explanations, rationale, or sub-bullets — the operator knows their %s stack.
`, platform, platform, platform, contextRule,
		input.Description, cluster, platform, input.Severity, input.Date,
		contextBlock, input.Date, cluster, input.Severity,
		platform, input.Date, platform, platform, platform)
}

// detectPlatform infers the cluster platform from the cluster name, fix description,
// and any gathered context. Returns a human-readable platform name.
func detectPlatform(input GenerateInput) string {
	var combined strings.Builder
	combined.WriteString(strings.ToLower(input.Cluster))
	combined.WriteString(" ")
	combined.WriteString(strings.ToLower(input.Description))
	for _, c := range input.Context {
		combined.WriteString(" ")
		combined.WriteString(strings.ToLower(c.Data))
	}
	s := combined.String()

	switch {
	case strings.Contains(s, "k3d") || strings.Contains(s, "k3s"):
		return "k3d/k3s"
	case strings.Contains(s, "eks") || strings.Contains(s, "amazonaws.com"):
		return "EKS (AWS)"
	case strings.Contains(s, "gke") || strings.Contains(s, "googleapis.com"):
		return "GKE (Google Cloud)"
	case strings.Contains(s, "aks") || strings.Contains(s, ".azure.com"):
		return "AKS (Azure)"
	default:
		return "Kubernetes"
	}
}
