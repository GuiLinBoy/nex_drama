package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

type ImageGenRequest struct {
	Prompt     string
	Model      string
	Ratio      string
	Size       string // optional explicit WxH override (e.g. 1024x1536, 1536x1024)
	References []ImageRefUpload
}

type ImageRefUpload struct {
	Filename string
	Data     []byte
}

type ImageGenResult struct {
	Data        []byte
	ContentType string
	Model       string
}

type ImageClient struct {
	profile *Profile
	http    *http.Client
}

func NewImageClient(p *Profile) *ImageClient {
	return &ImageClient{
		profile: p,
		http:    &http.Client{Timeout: 290 * time.Second},
	}
}

func (c *ImageClient) baseURL() string {
	u := strings.TrimRight(c.profile.BaseURL, "/")
	if u != "" {
		return u
	}
	if c.profile.Driver == "nexorai" {
		return "https://api.nexorai.com.cn/v1"
	}
	return "https://api.openai.com/v1"
}

func (c *ImageClient) userAgent() string {
	if c.profile.Driver == "nexorai" {
		return "novel-to-video-nexorai/1.0"
	}
	return "nex-drama-image/1.0"
}

// Generate calls /images/generations (text-to-image) or /images/edits (with reference images).
func (c *ImageClient) Generate(ctx context.Context, req ImageGenRequest) (*ImageGenResult, error) {
	model := req.Model
	if model == "" {
		model = c.profile.DefaultModel
	}
	if model == "" {
		model = "grok-imagine-image-2.0"
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("image prompt is empty")
	}

	var httpReq *http.Request
	var err error
	if len(req.References) == 0 {
		payload := map[string]any{
			"model":  model,
			"prompt": req.Prompt,
			"n":      1,
		}
		if req.Size != "" {
			payload["size"] = req.Size
		} else if req.Ratio != "" {
			if strings.HasPrefix(model, "grok-") {
				payload["aspect_ratio"] = req.Ratio
			} else {
				payload["size"] = gptSizeForRatio(req.Ratio)
			}
		}
		raw, _ := json.Marshal(payload)
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/images/generations", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
	} else {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("model", model)
		_ = mw.WriteField("prompt", req.Prompt)
		_ = mw.WriteField("n", "1")
		if req.Size != "" {
			_ = mw.WriteField("size", req.Size)
		} else if req.Ratio != "" {
			if strings.HasPrefix(model, "grok-") {
				_ = mw.WriteField("aspect_ratio", req.Ratio)
			} else {
				_ = mw.WriteField("size", gptSizeForRatio(req.Ratio))
			}
		}
		// Match OpenAI & magpie /v1/images/edits: single base uses "image", multi-ref uses "image[]"
		fieldName := "image"
		if len(req.References) > 1 {
			fieldName = "image[]"
		}
		for i, ref := range req.References {
			name := ref.Filename
			if name == "" {
				name = fmt.Sprintf("img%d.png", i)
			}
			mime := sniffImageMime(ref.Data)
			if mime == "application/octet-stream" {
				mime = "image/png"
			}
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, name))
			hdr.Set("Content-Type", mime)
			part, err := mw.CreatePart(hdr)
			if err != nil {
				return nil, err
			}
			if _, err := part.Write(ref.Data); err != nil {
				return nil, err
			}
		}
		_ = mw.Close()
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/images/edits", &buf)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	}

	httpReq.Header.Set("User-Agent", c.userAgent())
	httpReq.Header.Set("Accept", "application/json")
	if c.profile.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("image generation request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 40*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("image provider http %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 500)])))
	}

	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, fmt.Errorf("invalid image provider response")
	}

	var imgBytes []byte
	if parsed.Data[0].B64JSON != "" {
		imgBytes, err = base64.StdEncoding.DecodeString(parsed.Data[0].B64JSON)
		if err != nil {
			return nil, fmt.Errorf("decode b64_json: %w", err)
		}
	} else if parsed.Data[0].URL != "" {
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.Data[0].URL, nil)
		if err != nil {
			return nil, err
		}
		dlReq.Header.Set("User-Agent", c.userAgent())
		dlResp, err := c.http.Do(dlReq)
		if err != nil {
			return nil, fmt.Errorf("download image url: %w", err)
		}
		defer dlResp.Body.Close()
		if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
			return nil, fmt.Errorf("download image http %d", dlResp.StatusCode)
		}
		imgBytes, err = io.ReadAll(io.LimitReader(dlResp.Body, 40*1024*1024))
		if err != nil {
			return nil, err
		}
	} else {
		return nil, errors.New("provider returned neither b64_json nor url")
	}

	return &ImageGenResult{
		Data:        imgBytes,
		ContentType: sniffImageMime(imgBytes),
		Model:       model,
	}, nil
}

func (c *ImageClient) Ping(ctx context.Context) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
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
	return nil, fmt.Errorf("image provider ping http %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
}

func gptSizeForRatio(ratio string) string {
	switch ratio {
	case "9:16":
		return "864x1536"
	case "3:4":
		return "1024x1536"
	case "1:1":
		return "1024x1024"
	case "16:9":
		return "1536x864"
	default:
		return "1024x1024"
	}
}

func sniffImageMime(data []byte) string {
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png"
	}
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8 {
		return "image/jpeg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	return "application/octet-stream"
}
