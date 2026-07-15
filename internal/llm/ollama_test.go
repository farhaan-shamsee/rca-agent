package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOllamaClient_Generate(t *testing.T) {
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantResult string
		wantErr    string
	}{
		{
			name: "successful generation",
			handler: func(w http.ResponseWriter, r *http.Request) {
				var req ollamaRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode request: %v", err)
				}
				if req.Model != "llama3.1" {
					t.Errorf("got model %q; want %q", req.Model, "llama3.1")
				}
				if req.Stream {
					t.Error("expected stream=false")
				}

				resp := ollamaResponse{Response: "# RCA: test fix\n\n## Summary\nFixed it."}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(resp)
			},
			wantResult: "# RCA: test fix\n\n## Summary\nFixed it.",
		},
		{
			name: "empty response",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				resp := ollamaResponse{Response: "   "}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(resp)
			},
			wantErr: "empty response from llm",
		},
		{
			name: "http 500 error",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("internal server error"))
			},
			wantErr: "unexpected status 500",
		},
		{
			name: "malformed json response",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte("{invalid json"))
			},
			wantErr: "unmarshal response",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()

			client := NewOllamaClient(srv.URL, "llama3.1")
			got, err := client.Generate(context.Background(), "test prompt")

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !containsSubstring(err.Error(), tt.wantErr) {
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

func TestOllamaClient_Generate_ConnectionRefused(t *testing.T) {
	client := NewOllamaClient("http://127.0.0.1:1", "llama3.1")
	client.httpClient.Timeout = 1 * time.Second

	_, err := client.Generate(context.Background(), "test prompt")
	if err == nil {
		t.Fatal("expected error for connection refused, got nil")
	}
	if !containsSubstring(err.Error(), "llm unavailable") {
		t.Errorf("error %q does not contain %q", err.Error(), "llm unavailable")
	}
}

func TestOllamaClient_Generate_ContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client := NewOllamaClient(srv.URL, "llama3.1")
	_, err := client.Generate(ctx, "test prompt")
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
}

func containsSubstring(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && contains(s, substr))
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
