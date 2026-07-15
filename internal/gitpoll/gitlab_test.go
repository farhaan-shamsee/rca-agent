package gitpoll

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchCommits(t *testing.T) {
	commits := []Commit{
		{ID: "abc123", Message: "fix(demo): revert broken image tag", AuthoredDate: time.Now().Format(time.RFC3339), AuthorName: "Alice"},
		{ID: "def456", Message: "feat(demo): upgrade nginx version", AuthoredDate: time.Now().Format(time.RFC3339), AuthorName: "Bob"},
		{ID: "ghi789", Message: "fix: another fix commit", AuthoredDate: time.Now().Format(time.RFC3339), AuthorName: "Alice"},
	}

	t.Run("returns only fix commits", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("PRIVATE-TOKEN") == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(commits)
		}))
		defer srv.Close()

		client := NewGitLabClient(srv.URL, "test-token")
		got, err := client.FetchCommits(context.Background(), "123", "main", 1*time.Hour, "fix")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 2 {
			t.Errorf("expected 2 fix commits, got %d: %v", len(got), got)
		}
		if got[0].ID != "abc123" {
			t.Errorf("expected first commit to be abc123, got %s", got[0].ID)
		}
	})

	t.Run("keyword match is case-insensitive", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode([]Commit{
				{ID: "x1", Message: "FIX: uppercase fix keyword"},
			})
		}))
		defer srv.Close()

		client := NewGitLabClient(srv.URL, "tok")
		got, err := client.FetchCommits(context.Background(), "proj%2Frepo", "main", 1*time.Hour, "fix")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 1 {
			t.Errorf("expected 1 commit, got %d", len(got))
		}
	})

	t.Run("no matching commits returns empty slice", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode([]Commit{
				{ID: "y1", Message: "chore: update deps"},
			})
		}))
		defer srv.Close()

		client := NewGitLabClient(srv.URL, "tok")
		got, err := client.FetchCommits(context.Background(), "123", "main", 1*time.Hour, "fix")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("expected 0 commits, got %d", len(got))
		}
	})

	t.Run("non-200 status returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "forbidden", http.StatusForbidden)
		}))
		defer srv.Close()

		client := NewGitLabClient(srv.URL, "bad-token")
		_, err := client.FetchCommits(context.Background(), "123", "main", 1*time.Hour, "fix")
		if err == nil {
			t.Error("expected error for non-200 response")
		}
	})
}
