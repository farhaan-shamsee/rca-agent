package mcpserver

import (
	"os"
	"path/filepath"
	"testing"
)

func createTestRCADir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	rca1 := `# RCA: Invalid container image tag caused broken-app ImagePull failure

**Date:** 2026-04-22
**Cluster:** rca-test
**Severity:** high

## Summary
The broken-app workload failed due to an invalid image tag.

## Root Cause
Invalid image tag nginx:doesnotexist.

## Fix Applied
Changed image to nginx:latest.

## Prevention
Use image validation policies.
`
	rca2 := `# RCA: Database connection timeout in payment service

**Date:** 2026-04-25
**Cluster:** prod-cluster
**Severity:** critical

## Summary
Payment service experienced database timeouts.

## Root Cause
Connection pool exhaustion.

## Fix Applied
Increased pool size from 10 to 50.

## Prevention
Monitor connection pool metrics.
`

	if err := os.WriteFile(filepath.Join(dir, "2026-04-22-broken-app.md"), []byte(rca1), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-04-25-db-timeout.md"), []byte(rca2), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestNewRCAIndex(t *testing.T) {
	dir := createTestRCADir(t)
	idx, err := NewRCAIndex(dir)
	if err != nil {
		t.Fatalf("NewRCAIndex() error = %v", err)
	}
	if len(idx.documents) != 2 {
		t.Errorf("expected 2 documents, got %d", len(idx.documents))
	}
}

func TestRCAIndex_Search(t *testing.T) {
	dir := createTestRCADir(t)
	idx, _ := NewRCAIndex(dir)

	tests := []struct {
		name     string
		query    string
		cluster  string
		severity string
		want     int
	}{
		{"empty query returns all", "", "", "", 2},
		{"search by keyword", "image", "", "", 1},
		{"search by cluster", "", "prod-cluster", "", 1},
		{"search by severity", "", "", "critical", 1},
		{"combined filters", "database", "prod-cluster", "", 1},
		{"no match", "nonexistent", "", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results := idx.Search(tt.query, tt.cluster, tt.severity)
			if len(results) != tt.want {
				t.Errorf("Search() got %d results, want %d", len(results), tt.want)
			}
		})
	}
}

func TestRCAIndex_Get(t *testing.T) {
	dir := createTestRCADir(t)
	idx, _ := NewRCAIndex(dir)

	doc, found := idx.Get("2026-04-22-broken-app.md")
	if !found {
		t.Fatal("expected to find document")
	}
	if doc.Title != "Invalid container image tag caused broken-app ImagePull failure" {
		t.Errorf("unexpected title: %s", doc.Title)
	}
	if doc.Cluster != "rca-test" {
		t.Errorf("unexpected cluster: %s", doc.Cluster)
	}
	if doc.Severity != "high" {
		t.Errorf("unexpected severity: %s", doc.Severity)
	}

	_, found = idx.Get("nonexistent.md")
	if found {
		t.Error("expected not to find nonexistent document")
	}
}

func TestRCAIndex_List(t *testing.T) {
	dir := createTestRCADir(t)
	idx, _ := NewRCAIndex(dir)

	results := idx.List("", "", 0)
	if len(results) != 2 {
		t.Errorf("List() got %d results, want 2", len(results))
	}

	results = idx.List("", "", 1)
	if len(results) != 1 {
		t.Errorf("List() with limit=1 got %d results, want 1", len(results))
	}

	results = idx.List("rca-test", "", 0)
	if len(results) != 1 {
		t.Errorf("List() by cluster got %d results, want 1", len(results))
	}
}

func TestParseRCAFile(t *testing.T) {
	dir := createTestRCADir(t)
	doc, err := parseRCAFile(filepath.Join(dir, "2026-04-22-broken-app.md"))
	if err != nil {
		t.Fatalf("parseRCAFile() error = %v", err)
	}

	if doc.Date != "2026-04-22" {
		t.Errorf("Date = %q, want %q", doc.Date, "2026-04-22")
	}
	if doc.Cluster != "rca-test" {
		t.Errorf("Cluster = %q, want %q", doc.Cluster, "rca-test")
	}
	if doc.Severity != "high" {
		t.Errorf("Severity = %q, want %q", doc.Severity, "high")
	}
}
