package summary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultEndpoint is loopback. Sending lecture text anywhere else requires an
// explicit opt-in.
const DefaultEndpoint = "http://127.0.0.1:18432"

// ValidateEndpoint refuses a non-loopback endpoint unless allowRemote is set,
// so the tool cannot be pointed at a cloud API by accident.
func ValidateEndpoint(raw string, allowRemote bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("endpoint %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("endpoint %q: scheme must be http or https", raw)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("endpoint %q: missing host", raw)
	}
	if isLoopback(u.Hostname()) {
		return nil
	}
	if !allowRemote {
		return fmt.Errorf("endpoint %q is not loopback; pass -allow-remote to permit sending lecture text over the network", raw)
	}
	return nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// Client talks to a llama.cpp server's OpenAI-compatible endpoint.
type Client struct {
	Endpoint string
	Model    string
	Temp     float64
	Seed     int
	http     *http.Client
}

// NewClient returns a client with a timeout.
func NewClient(endpoint, model string, temp float64, seed int, timeout time.Duration) *Client {
	return &Client{
		Endpoint: strings.TrimSuffix(endpoint, "/"),
		Model:    model,
		Temp:     temp,
		Seed:     seed,
		http:     &http.Client{Timeout: timeout},
	}
}

// Result is one completion.
type Result struct {
	Text             string
	PromptTokens     int
	CompletionTokens int
	FinishReason     string
}

// Truncated reports whether the model hit the token limit before finishing.
func (r Result) Truncated() bool { return r.FinishReason == "length" }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	Seed        int           `json:"seed"`
	MaxTokens   int           `json:"max_tokens"`
	Stream      bool          `json:"stream"`
}

type chatResponse struct {
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat sends one system+user exchange and returns the reply.
func (c *Client) Chat(ctx context.Context, system, user string, maxTokens int) (Result, error) {
	body, err := json.Marshal(chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: c.Temp,
		Seed:        c.Seed,
		MaxTokens:   maxTokens,
		Stream:      false,
	})
	if err != nil {
		return Result{}, err
	}

	u := c.Endpoint + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("POST %s: %w (is llama-server running?)", u, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%s returned %d: %s", u, resp.StatusCode, truncate(string(raw), 400))
	}

	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return Result{}, fmt.Errorf("decode response: %w", err)
	}
	if cr.Error != nil {
		return Result{}, fmt.Errorf("server error: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return Result{}, fmt.Errorf("server returned no choices")
	}
	return Result{
		Text:             strings.TrimSpace(cr.Choices[0].Message.Content),
		PromptTokens:     cr.Usage.PromptTokens,
		CompletionTokens: cr.Usage.CompletionTokens,
		FinishReason:     cr.Choices[0].FinishReason,
	}, nil
}

// Health checks that the server is up and a model is loaded.
func (c *Client) Health(ctx context.Context) error {
	u := c.Endpoint + "/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w (is llama-server running?)", u, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusServiceUnavailable {
		return fmt.Errorf("llama-server is still loading the model (503)")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s returned %d", u, resp.StatusCode)
	}
	return nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
