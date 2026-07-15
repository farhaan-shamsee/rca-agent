package gather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestArgoCDGatherer(t *testing.T) {
	t.Run("collects sync history", func(t *testing.T) {
		now := time.Now().UTC().Format(time.RFC3339)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"items":[{"metadata":{"name":"my-app"},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},"history":[{"revision":"abc1234567890","deployedAt":"` + now + `","source":{"repoURL":"https://git.example.com/repo"}}]}}]}`))
		}))
		defer srv.Close()

		g := NewArgoCDGatherer(srv.URL, "test-token", "", 1*time.Hour, false)
		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if r.Source != "ArgoCD Sync History" {
			t.Errorf("source = %q, want %q", r.Source, "ArgoCD Sync History")
		}
		if !strings.Contains(r.Data, "my-app") {
			t.Errorf("data missing app name: %s", r.Data)
		}
		if !strings.Contains(r.Data, "abc1234") {
			t.Errorf("data missing short revision: %s", r.Data)
		}
		if !strings.Contains(r.Data, "Synced") {
			t.Errorf("data missing sync status: %s", r.Data)
		}
	})

	t.Run("single app by name", func(t *testing.T) {
		now := time.Now().UTC().Format(time.RFC3339)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/api/v1/applications/my-app") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"metadata":{"name":"my-app"},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"},"history":[{"revision":"def456","deployedAt":"` + now + `","source":{"repoURL":"https://git.example.com"}}]}}`))
		}))
		defer srv.Close()

		g := NewArgoCDGatherer(srv.URL, "tok", "my-app", 1*time.Hour, false)
		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(r.Data, "OutOfSync") {
			t.Errorf("data missing sync status: %s", r.Data)
		}
	})

	t.Run("unauthorized returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("unauthorized"))
		}))
		defer srv.Close()

		g := NewArgoCDGatherer(srv.URL, "bad-token", "", 1*time.Hour, false)
		_, err := g.Gather(context.Background())
		if err == nil {
			t.Fatal("expected error for 401")
		}
		if !strings.Contains(err.Error(), "401") {
			t.Errorf("error %q should mention 401", err.Error())
		}
	})

	t.Run("old history filtered out", func(t *testing.T) {
		oldTime := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"items":[{"metadata":{"name":"old-app"},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},"history":[{"revision":"old123","deployedAt":"` + oldTime + `","source":{"repoURL":"https://git.example.com"}}]}}]}`))
		}))
		defer srv.Close()

		g := NewArgoCDGatherer(srv.URL, "tok", "", 1*time.Hour, false)
		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if r.Data != "" {
			t.Errorf("expected empty data for old history, got %q", r.Data)
		}
	})

	t.Run("connection refused returns error", func(t *testing.T) {
		g := NewArgoCDGatherer("http://localhost:1", "tok", "", 1*time.Hour, false)
		_, err := g.Gather(context.Background())
		if err == nil {
			t.Fatal("expected error for unreachable server")
		}
	})
}

func TestShortRevision(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"abc1234567890", "abc1234"},
		{"short", "short"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := shortRevision(tt.input); got != tt.want {
			t.Errorf("shortRevision(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
