package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Compile-time interface check.
var _ Client = (*AzureClient)(nil)

// AzureClient calls the Azure OpenAI chat completions API.
type AzureClient struct {
	endpoint   string
	apiKey     string
	deployment string
	apiVersion string
	httpClient *http.Client
}

// NewAzureClient creates an AzureClient for the given endpoint, key, and deployment.
func NewAzureClient(endpoint, apiKey, deployment, apiVersion string) *AzureClient {
	if apiVersion == "" {
		apiVersion = "2024-12-01-preview"
	}
	return &AzureClient{
		endpoint:   strings.TrimRight(endpoint, "/"),
		apiKey:     apiKey,
		deployment: deployment,
		apiVersion: apiVersion,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
		},
	}
}

type azureChatRequest struct {
	Messages            []azureChatMessage `json:"messages"`
	Temperature         float64            `json:"temperature"`
	MaxCompletionTokens int                `json:"max_completion_tokens"`
}

type azureChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type azureChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Generate sends a prompt to Azure OpenAI and returns the generated text.
func (c *AzureClient) Generate(ctx context.Context, prompt string) (string, error) {
	reqBody, err := json.Marshal(azureChatRequest{
		Messages: []azureChatMessage{
			{Role: "user", Content: prompt},
		},
		Temperature:         0.3,
		MaxCompletionTokens: 4000,
	})
	if err != nil {
		return "", fmt.Errorf("azure: marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/openai/deployments/%s/chat/completions?api-version=%s",
		c.endpoint, c.deployment, c.apiVersion)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", fmt.Errorf("azure: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("azure: %w: %w", ErrLLMUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("azure: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("azure: unexpected status %d: %s", resp.StatusCode, string(body))
	}

	var chatResp azureChatResponse
	if err := json.Unmarshal(body, &chatResp); err != nil {
		return "", fmt.Errorf("azure: unmarshal response: %w", err)
	}

	if chatResp.Error != nil {
		return "", fmt.Errorf("azure: api error: %s", chatResp.Error.Message)
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("azure: %w", ErrEmptyResponse)
	}

	content := strings.TrimSpace(chatResp.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("azure: %w", ErrEmptyResponse)
	}

	return content, nil
}
