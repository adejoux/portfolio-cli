package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
)

type Status struct {
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type Message struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
	Reasoning        string `json:"reasoning,omitempty"`
}

// Progress reports lifecycle stages and cumulative generated text.
type Progress struct {
	Stage          string
	Text           string
	Bytes          int
	Reasoning      string
	ReasoningBytes int
	Elapsed        time.Duration
}

type progressKey struct{}

// WithProgress attaches a synchronous, non-blocking observer to a generation.
func WithProgress(ctx context.Context, report func(Progress)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}
func emitProgress(ctx context.Context, p Progress) {
	if report, ok := ctx.Value(progressKey{}).(func(Progress)); ok && report != nil {
		report(p)
	}
}

type GenerateRequest struct {
	System string
	User   string
	// MinOutputTokens raises the configured max_output_tokens for a request
	// that needs a longer answer; it never lowers it.
	MinOutputTokens int
}

type Generator interface {
	Generate(context.Context, GenerateRequest) (string, error)
}

// AsGenerator returns client as a Generator, or nil when client is nil, so
// that an unavailable client is never stored as a typed nil.
func AsGenerator(client *Client) Generator {
	if client == nil {
		return nil
	}
	return client
}

type Client struct {
	endpoint        string
	model           string
	token           string
	maxOutputTokens int
	httpClient      *http.Client
	streaming       bool
	idleTimeout     time.Duration
	totalTimeout    time.Duration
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
		timeout = 300 * time.Second
	}
	idle := time.Duration(cfg.IdleTimeoutSeconds) * time.Second
	if idle <= 0 {
		idle = 120 * time.Second
	}
	connect := time.Duration(cfg.ConnectTimeoutSeconds) * time.Second
	if connect <= 0 {
		connect = 10 * time.Second
	}
	total := time.Duration(cfg.TotalTimeoutSeconds) * time.Second
	if total <= 0 {
		total = 900 * time.Second
	}
	streaming := cfg.Streaming == nil || *cfg.Streaming
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: connect, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = timeout
	maxTokens := cfg.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 1600
	}
	status.Available = true
	return &Client{
		endpoint: endpoint + "/chat/completions", model: status.Model, token: token,
		maxOutputTokens: maxTokens, httpClient: &http.Client{Transport: transport}, streaming: streaming, idleTimeout: idle, totalTimeout: total,
	}, status
}

type chatRequest struct {
	Model               string    `json:"model"`
	Messages            []Message `json:"messages"`
	MaxCompletionTokens int       `json:"max_completion_tokens,omitempty"`
	Stream              bool      `json:"stream,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) Generate(ctx context.Context, input GenerateRequest) (string, error) {
	if c.totalTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.totalTimeout)
		defer cancel()
	}
	started := time.Now()
	emitProgress(ctx, Progress{Stage: "connecting"})
	defer func() { _ = started }()
	limit := max(c.maxOutputTokens, input.MinOutputTokens)
	payload := chatRequest{Model: c.model, Messages: []Message{{Role: "system", Content: input.System}, {Role: "user", Content: input.User}}, MaxCompletionTokens: limit, Stream: c.streaming}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		var content string
		var retry bool
		if payload.Stream {
			content, retry, err = c.doStream(ctx, body, limit)
		} else {
			content, retry, err = c.do(ctx, body, limit)
		}
		if err == nil {
			emitProgress(ctx, Progress{Stage: "complete", Text: content, Bytes: len(content), Elapsed: time.Since(started)})
			return content, nil
		}
		last = err
		if !retry || attempt == 1 || ctx.Err() != nil {
			break
		}
		timer := time.NewTimer(time.Duration(attempt+1) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
	return "", last
}

func (c *Client) doStream(ctx context.Context, body []byte, limit int) (string, bool, error) {
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	started := time.Now()
	res, err := c.httpClient.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("LLM streaming request: %w", err)
	}
	defer res.Body.Close()
	emitProgress(ctx, Progress{Stage: "waiting-first-token", Elapsed: time.Since(started)})
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return "", res.StatusCode == 429 || res.StatusCode >= 500, fmt.Errorf("LLM HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	if !strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
		return "", false, fmt.Errorf("LLM endpoint did not return SSE (Content-Type: %s); set streaming: false", res.Header.Get("Content-Type"))
	}
	var mu sync.Mutex
	timedOut := false
	timer := time.AfterFunc(c.idleTimeout, func() { mu.Lock(); timedOut = true; mu.Unlock(); cancel() })
	defer timer.Stop()
	reader := bufio.NewReader(res.Body)
	var output strings.Builder
	var explicitReasoning strings.Builder
	var cleanOutput string
	var reasoningOutput string
	var inlineUnfinished bool
	var eventData []string
	done := false
	process := func() error {
		if len(eventData) == 0 {
			return nil
		}
		raw := strings.Join(eventData, "\n")
		eventData = nil
		if strings.TrimSpace(raw) == "[DONE]" {
			done = true
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
			return fmt.Errorf("decode LLM SSE chunk: %w", err)
		}
		if chunk.Error != nil {
			return fmt.Errorf("LLM streaming error: %s", chunk.Error.Message)
		}
		for _, choice := range chunk.Choices {
			previousAnswerLen := len(cleanOutput)
			previousReasoningLen := len(reasoningOutput)
			output.WriteString(choice.Delta.Content)
			reasoningDelta := choice.Delta.ReasoningContent
			if reasoningDelta == "" {
				reasoningDelta = choice.Delta.Reasoning
			}
			explicitReasoning.WriteString(reasoningDelta)
			var inlineReasoning string
			cleanOutput, inlineReasoning, inlineUnfinished = splitInlineReasoning(output.String())
			reasoningOutput = explicitReasoning.String() + inlineReasoning
			if len(reasoningOutput) > previousReasoningLen {
				emitProgress(ctx, Progress{Stage: "reasoning", Text: cleanOutput, Bytes: len(cleanOutput), Reasoning: reasoningTail(reasoningOutput), ReasoningBytes: len(reasoningOutput), Elapsed: time.Since(started)})
			}
			if len(cleanOutput) > previousAnswerLen {
				emitProgress(ctx, Progress{Stage: "generating", Text: cleanOutput, Bytes: len(cleanOutput), Reasoning: reasoningTail(reasoningOutput), ReasoningBytes: len(reasoningOutput), Elapsed: time.Since(started)})
			}
			if choice.FinishReason != nil {
				if *choice.FinishReason == "length" {
					return fmt.Errorf("LLM output truncated: finish_reason=length (max_completion_tokens=%d)", limit)
				}
				if *choice.FinishReason == "content_filter" {
					return errors.New("LLM output blocked: finish_reason=content_filter")
				}
				done = true
			}
		}
		return nil
	}
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			timer.Reset(c.idleTimeout)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if err := process(); err != nil {
				return "", false, err
			}
			if done {
				break
			}
		} else if strings.HasPrefix(line, "data:") {
			eventData = append(eventData, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		if readErr != nil {
			mu.Lock()
			idleExpired := timedOut
			mu.Unlock()
			if idleExpired {
				return "", false, fmt.Errorf("LLM stream inactive for %s: %w", c.idleTimeout, context.DeadlineExceeded)
			}
			if ctx.Err() != nil {
				return "", false, ctx.Err()
			}
			if readErr != io.EOF {
				return "", false, fmt.Errorf("read LLM stream: %w", readErr)
			}
			if err := process(); err != nil {
				return "", false, err
			}
			if !done {
				return "", false, fmt.Errorf("LLM stream ended before completion")
			}
			break
		}
	}
	if inlineUnfinished {
		return "", false, errors.New("LLM reasoning block <think> was not closed before stream completion")
	}
	if strings.TrimSpace(cleanOutput) == "" {
		return "", false, errors.New("LLM stream contains no answer content (only reasoning was received)")
	}
	return cleanOutput, false, nil
}

func (c *Client) do(ctx context.Context, body []byte, limit int) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	started := time.Now()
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
	if len(decoded.Choices) > 0 && decoded.Choices[0].FinishReason != nil {
		reason := *decoded.Choices[0].FinishReason
		if reason == "length" {
			return "", false, fmt.Errorf("LLM output truncated: finish_reason=length (max_completion_tokens=%d)", limit)
		}
		if reason == "content_filter" {
			return "", false, errors.New("LLM output blocked: finish_reason=content_filter")
		}
	}
	if len(decoded.Choices) == 0 || strings.TrimSpace(decoded.Choices[0].Message.Content) == "" {
		return "", false, errors.New("LLM response contains no content")
	}
	message := decoded.Choices[0].Message
	content, inlineReasoning, unfinished := splitInlineReasoning(message.Content)
	if unfinished {
		return "", false, errors.New("LLM reasoning block <think> was not closed before completion")
	}
	reasoning := message.ReasoningContent
	if reasoning == "" {
		reasoning = message.Reasoning
	}
	reasoning += inlineReasoning
	if reasoning != "" {
		emitProgress(ctx, Progress{Stage: "reasoning", Reasoning: reasoningTail(reasoning), ReasoningBytes: len(reasoning), Elapsed: time.Since(started)})
	}
	if strings.TrimSpace(content) == "" {
		return "", false, errors.New("LLM response contains no answer content (only reasoning was received)")
	}
	return content, false, nil
}
