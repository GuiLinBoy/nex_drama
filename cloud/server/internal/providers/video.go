package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type VideoRefData struct {
	Role     string // reference | first_frame | last_frame | reference_audio | reference_video
	MimeType string
	Data     []byte
}

type VideoSubmitRequest struct {
	IdempotencyKey string
	Model          string
	Prompt         string
	DurationSec    int
	Resolution     string
	Ratio          string
	GenMode        string // r2v | i2v | flf
	Seed           int64
	Steps          int
	UseLoRA        bool
	MuteAudio      bool
	UseContextIR   bool
	References     []VideoRefData
}

type VideoSubmitResponse struct {
	TaskID string
	Status string
	Raw    map[string]any
}

type VideoQueryResponse struct {
	TaskID      string
	Status      string // pending | running | succeeded | failed | blocked | cancelled | unknown
	DownloadURL string
	PointCost   *float64
	PointStatus string // reserved | consumed | released
	ErrorMsg    string
	Raw         map[string]any
}

type VideoClient struct {
	profile *Profile
	http    *http.Client
}

func NewVideoClient(p *Profile) *VideoClient {
	return &VideoClient{
		profile: p,
		http:    &http.Client{Timeout: 90 * time.Second},
	}
}

func (c *VideoClient) baseURL() string {
	u := strings.TrimRight(c.profile.BaseURL, "/")
	if u != "" {
		return u
	}
	return "https://cp.compshare.cn"
}

func (c *VideoClient) Submit(ctx context.Context, req VideoSubmitRequest) (*VideoSubmitResponse, error) {
	if c.profile.Driver == "comfyui" {
		return NewComfyUIClient(c.profile).Submit(ctx, req)
	}
	model := req.Model
	if model == "" {
		model = c.profile.DefaultModel
	}
	if model == "" {
		model = "MiniMax-H3"
	}

	content := []map[string]any{
		{"type": "text", "text": req.Prompt},
	}
	for _, ref := range req.References {
		b64 := base64.StdEncoding.EncodeToString(ref.Data)
		mime := ref.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		dataURL := "data:" + mime + ";base64," + b64
		switch ref.Role {
		case "first_frame":
			content = append(content, map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]string{"url": dataURL}})
		case "last_frame":
			content = append(content, map[string]any{"type": "image_url", "role": "last_frame", "image_url": map[string]string{"url": dataURL}})
		case "reference_audio":
			content = append(content, map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]string{"url": dataURL}})
		case "reference_video":
			content = append(content, map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]string{"url": dataURL}})
		default:
			content = append(content, map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]string{"url": dataURL}})
		}
	}

	res := req.Resolution
	if res == "" {
		res = "1080P"
	}
	// Map standard 720P to MiniMax H3's native 768P tier only inside the H3 adapter.
	if (c.profile.Driver == "" || c.profile.Driver == "minimax_h3") && strings.EqualFold(res, "720P") {
		res = "768P"
	}

	body := map[string]any{
		"model":          model,
		"content":        content,
		"duration":       req.DurationSec,
		"resolution":     res,
		"ratio":          req.Ratio,
		"mute_audio":     req.MuteAudio,
		"use_context_ir": req.UseContextIR,
	}
	raw, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/minimax/v2/video_generation", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "nex-drama-h3/1.0")
	if req.IdempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", req.IdempotencyKey)
	}
	if c.profile.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Timeout or transport error -> caller MUST mark status=unknown, never auto-repost!
		return nil, fmt.Errorf("UNKNOWN_SUBMIT: %w", err)
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	var parsed map[string]any
	_ = json.Unmarshal(respRaw, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("video submit http %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw[:min(len(respRaw), 500)])))
	}
	taskID, _ := parsed["id"].(string)
	if taskID == "" {
		taskID, _ = parsed["task_id"].(string)
	}
	if taskID == "" {
		return nil, errors.New("UNKNOWN_SUBMIT: missing task_id in response")
	}
	status, _ := parsed["status"].(string)
	if status == "" {
		status = "running"
	}
	return &VideoSubmitResponse{TaskID: taskID, Status: normalizeH3Status(status), Raw: parsed}, nil
}

func (c *VideoClient) Query(ctx context.Context, taskID string) (*VideoQueryResponse, error) {
	if c.profile.Driver == "comfyui" {
		return NewComfyUIClient(c.profile).Query(ctx, taskID)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/minimax/v2/query/video_generation/"+taskID, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "nex-drama-h3/1.0")
	if c.profile.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("video query http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 500)])))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	rawStatus, _ := parsed["status"].(string)
	out := &VideoQueryResponse{
		TaskID: taskID,
		Status: normalizeH3Status(rawStatus),
		Raw:    parsed,
	}
	if content, ok := parsed["content"].(map[string]any); ok {
		if u, ok := content["video_url"].(string); ok && u != "" {
			out.DownloadURL = u
		} else if u, ok := content["url"].(string); ok && u != "" {
			out.DownloadURL = u
		}
	}
	if v, ok := parsed["point_cost"].(float64); ok {
		out.PointCost = &v
	}
	if ps, ok := parsed["point_status"].(string); ok {
		out.PointStatus = ps
	}
	if errObj, ok := parsed["error"].(map[string]any); ok {
		if m, ok := errObj["message"].(string); ok {
			out.ErrorMsg = m
		}
	} else if errStr, ok := parsed["error"].(string); ok {
		out.ErrorMsg = errStr
	}
	return out, nil
}

func (c *VideoClient) Download(ctx context.Context, downloadURL string) ([]byte, error) {
	if c.profile.Driver == "comfyui" {
		return NewComfyUIClient(c.profile).Download(ctx, downloadURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download video http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 500*1024*1024))
}

func (c *VideoClient) Balance(ctx context.Context) (map[string]any, error) {
	if c.profile.Driver == "comfyui" {
		return NewComfyUIClient(c.profile).Ping(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/minimax/v2/query/point_usage_summary", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "nex-drama-h3/1.0")
	if c.profile.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("balance query http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = map[string]any{}
	}
	out["ok"] = true
	return out, nil
}

// Cancel interrupts or deletes an active remote generation job when supported by the driver (e.g. ComfyUI).
func (c *VideoClient) Cancel(ctx context.Context, taskID string) (string, error) {
	if c.profile.Driver == "comfyui" {
		return NewComfyUIClient(c.profile).Cancel(ctx, taskID)
	}
	return "unsupported_by_driver", nil
}

func normalizeH3Status(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "scheduled", "moderating", "queued", "pending", "running", "generating", "processing":
		return "running"
	case "succeeded", "completed", "success":
		return "succeeded"
	case "failed", "error":
		return "failed"
	case "blocked", "rejected":
		return "blocked"
	case "cancelled", "canceled":
		return "cancelled"
	default:
		return "unknown"
	}
}
