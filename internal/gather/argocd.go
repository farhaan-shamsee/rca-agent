package gather

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Compile-time interface check.
var _ Gatherer = (*ArgoCDGatherer)(nil)

// ArgoCDGatherer collects recent sync history from an ArgoCD server.
type ArgoCDGatherer struct {
	serverURL  string
	token      string
	appName    string
	since      time.Duration
	httpClient *http.Client
}

// NewArgoCDGatherer creates an ArgoCDGatherer for the given server and token.
// Set insecure to true to skip TLS certificate verification.
func NewArgoCDGatherer(serverURL, token, appName string, since time.Duration, insecure bool) *ArgoCDGatherer {
	var transport *http.Transport
	if insecure {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if transport != nil {
		client.Transport = transport
	}
	return &ArgoCDGatherer{
		serverURL:  strings.TrimRight(serverURL, "/"),
		token:      token,
		appName:    appName,
		since:      since,
		httpClient: client,
	}
}

type argoCDAppList struct {
	Items []argoCDApp `json:"items"`
}

type argoCDApp struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Status struct {
		Sync struct {
			Status string `json:"status"`
		} `json:"sync"`
		Health struct {
			Status string `json:"status"`
		} `json:"health"`
		History []argoCDHistoryEntry `json:"history"`
	} `json:"status"`
}

type argoCDHistoryEntry struct {
	Revision   string `json:"revision"`
	DeployedAt string `json:"deployedAt"`
	Source     struct {
		RepoURL string `json:"repoURL"`
	} `json:"source"`
}

// Gather collects ArgoCD application sync history.
func (g *ArgoCDGatherer) Gather(ctx context.Context) (*Result, error) {
	url := g.serverURL + "/api/v1/applications"
	if g.appName != "" {
		url = g.serverURL + "/api/v1/applications/" + g.appName
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("argocd: create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("argocd: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("argocd: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("argocd: unexpected status %d: %s", resp.StatusCode, string(body))
	}

	var apps []argoCDApp
	if g.appName != "" {
		var single argoCDApp
		if err := json.Unmarshal(body, &single); err != nil {
			return nil, fmt.Errorf("argocd: unmarshal response: %w", err)
		}
		apps = []argoCDApp{single}
	} else {
		var list argoCDAppList
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("argocd: unmarshal response: %w", err)
		}
		apps = list.Items
	}

	cutoff := time.Now().Add(-g.since)
	var lines []string

	for _, app := range apps {
		for _, h := range app.Status.History {
			t, err := time.Parse(time.RFC3339, h.DeployedAt)
			if err != nil {
				continue
			}
			if t.Before(cutoff) {
				continue
			}
			lines = append(lines, fmt.Sprintf("[%s] %s sync=%s health=%s revision=%s",
				h.DeployedAt, app.Metadata.Name,
				app.Status.Sync.Status, app.Status.Health.Status,
				shortRevision(h.Revision)))
		}
	}

	data := strings.Join(lines, "\n")
	return &Result{Source: "ArgoCD Sync History", Data: data}, nil
}

func shortRevision(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}
