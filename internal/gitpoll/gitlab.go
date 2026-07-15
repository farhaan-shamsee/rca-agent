package gitpoll

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Commit represents a single GitLab commit.
type Commit struct {
	ID           string `json:"id"`
	Message      string `json:"message"`
	AuthoredDate string `json:"authored_date"`
	AuthorName   string `json:"author_name"`
}

// GitLabClient fetches commits from a GitLab repository via the REST API.
type GitLabClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewGitLabClient creates a GitLabClient for the given GitLab instance.
func NewGitLabClient(baseURL, token string) *GitLabClient {
	return &GitLabClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			// Don't follow redirects — a redirect means auth failed (e.g., SAML SSO).
			// Return the 302 response so callers get a clear error rather than
			// silently following to an SSO login page and failing on HTML parsing.
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// FetchCommits returns commits on branch pushed within the last `since` duration
// that contain keyword (case-insensitive) in their message.
// projectID can be a numeric ID or a URL-encoded path (e.g., "mygroup%2Fmyrepo").
func (c *GitLabClient) FetchCommits(ctx context.Context, projectID, branch string, since time.Duration, keyword string) ([]Commit, error) {
	sinceTime := time.Now().Add(-since).UTC().Format(time.RFC3339)

	apiURL := fmt.Sprintf("%s/api/v4/projects/%s/repository/commits?ref_name=%s&since=%s&per_page=20",
		c.baseURL,
		url.PathEscape(projectID),
		url.QueryEscape(branch),
		url.QueryEscape(sinceTime),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("gitlab commits: build request: %w", err)
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gitlab commits: request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("gitlab commits: read body: %w", err)
	}
	if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusMovedPermanently {
		location := resp.Header.Get("Location")
		return nil, fmt.Errorf("gitlab commits: auth redirect to %s — PAT may lack 'api' scope or needs SAML/SSO authorization on your GitLab instance", location)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gitlab commits: unexpected status %d: %s", resp.StatusCode, body)
	}

	var commits []Commit
	if err := json.Unmarshal(body, &commits); err != nil {
		return nil, fmt.Errorf("gitlab commits: parse response: %w", err)
	}

	keyword = strings.ToLower(keyword)
	var matched []Commit
	for _, cm := range commits {
		if strings.Contains(strings.ToLower(cm.Message), keyword) {
			matched = append(matched, cm)
		}
	}
	return matched, nil
}
