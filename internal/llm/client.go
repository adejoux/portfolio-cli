package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
)

type Status struct {
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type GenerateRequest struct {
	System string
	User   string
}

type Generator interface {
	Generate(context.Context, GenerateRequest) (string, error)
}

type Client struct {
	endpoint        string
	model           string
	token           string
	maxOutputTokens int
	httpClient      *http.Client
}

func New(cfg *config.LLM) (*Client, Status) {
	if cfg == nil {
		return nil, Status{Reason: "LLM assistance is not configured"}
	}
	provider := strings.TrimSpace(cfg.Provider)
	if provider == "" {
		provider = "openai-compatible"
	}
	status := Status{Enabled: true, Provider: provider, Model: strings.TrimSpace(cfg.Model)}
	if !strings.EqualFold(provider, "openai-compatible") && !strings.EqualFold(provider, "openai") {
		status.Reason = fmt.Sprintf("unsupported LLM provider %q", provider)
		return nil, status
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		status.Reason = "LLM endpoint is empty"
		return nil, status
	}
	if parsed, err := url.Parse(endpoint); err != nil || parsed.Scheme == "" || parsed.Host == "" {
		status.Reason = "LLM endpoint must be an absolute HTTP(S) URL"
		return nil, status
	}
	if status.Model == "" {
		status.Reason = "LLM model is empty"
		return nil, status
	}
	token := ""
	if env := strings.TrimSpace(cfg.TokenEnv); env != "" {
		token = strings.TrimSpace(os.Getenv(env))
		if token == "" {
			status.Reason = fmt.Sprintf("environment variable %s is empty", env)
			return nil, status
		}
	}
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxTokens := cfg.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 1600
	}
	status.Available = true
	return &Client{
		endpoint: endpoint + "/chat/completions", model: status.Model, token: token,
		maxOutputTokens: maxTokens, httpClient: &http.Client{Timeout: timeout},
	}, status
}

type chatRequest struct {
	Model          string    `json:"model"`
	Messages       []Message `json:"messages"`
	MaxTokens      int       `json:"max_tokens,omitempty"`
	ResponseFormat struct {
		Type string `json:"type"`
	} `json:"response_format"`
}

type chatResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) Generate(ctx context.Context, input GenerateRequest) (string, error) {
	payload := chatRequest{Model: c.model, Messages: []Message{{Role: "system", Content: input.System}, {Role: "user", Content: input.User}}, MaxTokens: c.maxOutputTokens}
	payload.ResponseFormat.Type = "json_object"
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		content, retry, err := c.do(ctx, body)
		if err == nil {
			return content, nil
		}
		last = err
		if !retry || attempt == 1 {
			break
		}
	}
	return "", last
}

func (c *Client) do(ctx context.Context, body []byte) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.httpClient.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("LLM request: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return "", false, err
	}
	var decoded chatResponse
	_ = json.Unmarshal(data, &decoded)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		detail := strings.TrimSpace(http.StatusText(res.StatusCode))
		if decoded.Error != nil && strings.TrimSpace(decoded.Error.Message) != "" {
			detail = decoded.Error.Message
		}
		return "", res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500, fmt.Errorf("LLM HTTP %d: %s", res.StatusCode, detail)
	}
	if len(decoded.Choices) == 0 || strings.TrimSpace(decoded.Choices[0].Message.Content) == "" {
		return "", false, errors.New("LLM response contains no content")
	}
	return decoded.Choices[0].Message.Content, false, nil
}
