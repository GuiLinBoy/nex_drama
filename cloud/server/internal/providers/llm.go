package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type LLMClient struct {
	profile *Profile
	http    *http.Client
}

func NewLLMClient(p *Profile) *LLMClient {
	return &LLMClient{
		profile: p,
		http:    &http.Client{Timeout: 180 * time.Second},
	}
}

func (c *LLMClient) baseURL() string {
	u := strings.TrimRight(c.profile.BaseURL, "/")
	if u == "" {
		return "https://api.openai.com/v1"
	}
	return u
}

func (c *LLMClient) Complete(ctx context.Context, model string, messages []ChatMessage, jsonMode bool) (string, error) {
	if model == "" {
		model = c.profile.DefaultModel
	}
	if model == "" {
		return "", errors.New("LLM model is not configured")
	}
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0.4,
	}
	if jsonMode {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := c.baseURL() + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.profile.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("llm http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("parse llm response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("llm returned empty choices")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

func (c *LLMClient) Ping(ctx context.Context) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/models", nil)
	if err != nil {
		return nil, err
	}
	if c.profile.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return map[string]any{"ok": true, "status": resp.StatusCode, "endpoint": c.baseURL()}, nil
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return nil, fmt.Errorf("llm ping http %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
}

// StripCodeFence strips markdown ```json ... ``` wrappers from LLM JSON outputs.
func StripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}
