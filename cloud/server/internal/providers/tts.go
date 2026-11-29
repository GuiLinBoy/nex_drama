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

type TTSRequest struct {
	IdempotencyKey string
	Text           string
	VoiceID        string
	Speed          float64
}

type TTSResult struct {
	AudioBytes  []byte
	ContentType string
	PointCost   *float64
}

type TTSClient struct {
	profile *Profile
	http    *http.Client
}

func NewTTSClient(p *Profile) *TTSClient {
	return &TTSClient{
		profile: p,
		http:    &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *TTSClient) baseURL() string {
	u := strings.TrimRight(c.profile.BaseURL, "/")
	if u != "" {
		return u
	}
	return "https://cp.compshare.cn"
}

func (c *TTSClient) Synthesize(ctx context.Context, req TTSRequest) (*TTSResult, error) {
	if strings.TrimSpace(req.Text) == "" {
		return nil, errors.New("tts text is empty")
	}
	speed := req.Speed
	if speed <= 0 {
		speed = 1.0
	}

	if c.profile.Driver == "openai-tts" {
		payload := map[string]any{
			"model": c.profile.DefaultModel,
			"input": req.Text,
			"voice": req.VoiceID,
			"speed": speed,
		}
		raw, _ := json.Marshal(payload)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/audio/speech", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if c.profile.APIKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
		}
		resp, err := c.http.Do(httpReq)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 50*1024*1024))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("tts http %d: %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 400)])))
		}
		return &TTSResult{AudioBytes: data, ContentType: resp.Header.Get("Content-Type")}, nil
	}

	// Default: CompShare IndexTTS 2.5 async create -> poll -> download
	payload := map[string]any{
		"model":    "IndexTTS-2.5",
		"text":     req.Text,
		"voice_id": req.VoiceID,
		"speed":    speed,
	}
	raw, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/minimax/v2/text_to_speech", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", "nex-drama-tts/1.0")
	if req.IdempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", req.IdempotencyKey)
	}
	if c.profile.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("indextts submit http %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respRaw, &created); err != nil || created.ID == "" {
		return nil, errors.New("indextts response missing task id")
	}

	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
		qReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/minimax/v2/query/text_to_speech/"+created.ID, nil)
		qReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
		qResp, err := c.http.Do(qReq)
		if err != nil {
			continue
		}
		qRaw, _ := io.ReadAll(io.LimitReader(qResp.Body, 1024*1024))
		qResp.Body.Close()
		var statusObj struct {
			Status    string   `json:"status"`
			PointCost *float64 `json:"point_cost"`
			Content   struct {
				AudioURL string `json:"audio_url"`
				URL      string `json:"url"`
			} `json:"content"`
		}
		_ = json.Unmarshal(qRaw, &statusObj)
		if strings.EqualFold(statusObj.Status, "succeeded") {
			audioURL := statusObj.Content.AudioURL
			if audioURL == "" {
				audioURL = statusObj.Content.URL
			}
			dlReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, audioURL, nil)
			dlResp, err := c.http.Do(dlReq)
			if err != nil {
				return nil, err
			}
			audioBytes, err := io.ReadAll(io.LimitReader(dlResp.Body, 50*1024*1024))
			dlResp.Body.Close()
			if err != nil {
				return nil, err
			}
			return &TTSResult{AudioBytes: audioBytes, ContentType: "audio/wav", PointCost: statusObj.PointCost}, nil
		}
		if strings.EqualFold(statusObj.Status, "failed") || strings.EqualFold(statusObj.Status, "blocked") {
			return nil, fmt.Errorf("indextts task %s: %s", created.ID, statusObj.Status)
		}
	}
	return nil, errors.New("indextts polling timed out")
}

func (c *TTSClient) Ping(ctx context.Context) (map[string]any, error) {
	return map[string]any{"ok": true, "driver": c.profile.Driver, "endpoint": c.baseURL()}, nil
}

// ASRClient connects to a user-configured HTTP speech recognition & alignment service.
type ASRClient struct {
	profile *Profile
	http    *http.Client
}

func NewASRClient(p *Profile) *ASRClient {
	return &ASRClient{
		profile: p,
		http:    &http.Client{Timeout: 600 * time.Second},
	}
}

type ASRResult struct {
	Transcript     string      `json:"transcript"`
	TimestampsMS   [][]int     `json:"timestamps_ms"`
	SpeechSegments [][]float64 `json:"speech_segments_seconds"`
	ProcessingSec  float64     `json:"processing_seconds"`
}

func (c *ASRClient) AnalyzeMP4(ctx context.Context, mp4Data []byte) (*ASRResult, error) {
	base := strings.TrimRight(c.profile.BaseURL, "/")
	if base == "" {
		return nil, errors.New("ASR service base_url is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/video/analyze", bytes.NewReader(mp4Data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "video/mp4")
	if c.profile.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("asr request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("asr http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 400)])))
	}
	var out ASRResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *ASRClient) Ping(ctx context.Context) (map[string]any, error) {
	base := strings.TrimRight(c.profile.BaseURL, "/")
	if base == "" {
		return nil, errors.New("ASR/Render base_url is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/healthz", nil)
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
	return map[string]any{"ok": resp.StatusCode < 500, "status": resp.StatusCode, "endpoint": base}, nil
}
