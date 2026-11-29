package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ComfyUIClient drives any self-hosted or tunneled ComfyUI HTTP API (including Colab G4 / local GPUs).
// Supports r2v (Reference-to-Video), i2v (Strict First Frame), flf (First+Last Frame FL2VA),
// real queue cancellation (/queue delete + /interrupt), VRAM release (/free), and custom JSON workflow templates.
type ComfyUIClient struct {
	profile *Profile
	http    *http.Client
}

type comfyConfig struct {
	ClientID        string            `json:"clientId"`
	TextEncoder     string            `json:"textEncoder"`
	VideoVAE        string            `json:"videoVae"`
	AudioVAE        string            `json:"audioVae"`
	Ref2VAUnet      string            `json:"ref2vaUnet"`
	Ref2VALoRA      string            `json:"ref2vaLora"`
	FL2VAUnet       string            `json:"fl2vaUnet"`
	FL2VALoRA       string            `json:"fl2vaLora"`
	SamplerName     string            `json:"samplerName"`
	Scheduler       string            `json:"scheduler"`
	DefaultSteps    int               `json:"defaultSteps"`
	DefaultUseLoRA  *bool             `json:"defaultUseLora"`
	WorkflowMapping map[string]string `json:"workflowTemplates"` // optional JSON template strings keyed by r2v|i2v|flf
}

func NewComfyUIClient(p *Profile) *ComfyUIClient {
	return &ComfyUIClient{
		profile: p,
		http:    &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *ComfyUIClient) baseURL() string {
	u := strings.TrimRight(c.profile.BaseURL, "/")
	if u != "" {
		return u
	}
	return "http://127.0.0.1:8188"
}

func (c *ComfyUIClient) cfg() comfyConfig {
	out := comfyConfig{
		ClientID:     "nex-drama-comfy",
		TextEncoder:  "qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors",
		VideoVAE:     "minimax_h3_video_vae_int8_convrot.safetensors",
		AudioVAE:     "minimax_h3_audio_vae_fp32.safetensors",
		Ref2VAUnet:   "minimax_h3_ref2va_pruned_int8_convrot.safetensors",
		Ref2VALoRA:   "minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors",
		FL2VAUnet:    "minimax_h3_fl2va_pruned_int8_convrot.safetensors",
		FL2VALoRA:    "minimax_h3_fl2v_turbo_4step_v1.0_768p_comfyui_bf16.safetensors",
		SamplerName:  "res_multistep",
		Scheduler:    "simple",
		DefaultSteps: 4,
	}
	if len(c.profile.Config) > 0 {
		var parsed comfyConfig
		if json.Unmarshal(c.profile.Config, &parsed) == nil {
			if parsed.ClientID != "" {
				out.ClientID = parsed.ClientID
			}
			if parsed.TextEncoder != "" {
				out.TextEncoder = parsed.TextEncoder
			}
			if parsed.VideoVAE != "" {
				out.VideoVAE = parsed.VideoVAE
			}
			if parsed.AudioVAE != "" {
				out.AudioVAE = parsed.AudioVAE
			}
			if parsed.Ref2VAUnet != "" {
				out.Ref2VAUnet = parsed.Ref2VAUnet
			}
			if parsed.Ref2VALoRA != "" {
				out.Ref2VALoRA = parsed.Ref2VALoRA
			}
			if parsed.FL2VAUnet != "" {
				out.FL2VAUnet = parsed.FL2VAUnet
			}
			if parsed.FL2VALoRA != "" {
				out.FL2VALoRA = parsed.FL2VALoRA
			}
			if parsed.SamplerName != "" {
				out.SamplerName = parsed.SamplerName
			}
			if parsed.Scheduler != "" {
				out.Scheduler = parsed.Scheduler
			}
			if parsed.DefaultSteps > 0 {
				out.DefaultSteps = parsed.DefaultSteps
			}
			out.DefaultUseLoRA = parsed.DefaultUseLoRA
			out.WorkflowMapping = parsed.WorkflowMapping
		}
	}
	return out
}

func (c *ComfyUIClient) addAuth(req *http.Request) {
	if c.profile.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
	}
}

// UploadImage uploads a reference / first_frame / last_frame image to ComfyUI's /upload/image endpoint.
func (c *ComfyUIClient) UploadImage(ctx context.Context, filename string, data []byte) (string, error) {
	if filename == "" {
		filename = fmt.Sprintf("ref_%d.png", time.Now().UnixNano())
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("overwrite", "true")
	part, err := mw.CreateFormFile("image", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/upload/image", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	c.addAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("comfyui upload failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("comfyui upload http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Name      string `json:"name"`
		Subfolder string `json:"subfolder"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Name == "" {
		return filename, nil
	}
	if parsed.Subfolder != "" {
		return parsed.Subfolder + "/" + parsed.Name, nil
	}
	return parsed.Name, nil
}

// ComfyFramesFor snaps requested seconds (at 24fps) to the 17k+5 grid with minimum 124 frames (matching vm_driver.py).
func ComfyFramesFor(seconds int) int {
	f := int(math.Round(float64(seconds) * 24.0))
	if f < 5 {
		f = 5
	}
	f += (5 - f%17 + 17) % 17
	if f < 124 {
		f = 124
	}
	return f
}

// DimensionsForRatioRes maps standard ratio + resolution (480P/720P/1080P/2K/4K) to 16-aligned pixels.
func DimensionsForRatioRes(ratio, res string) (int, int) {
	shortSide := 768
	switch strings.ToUpper(strings.TrimSpace(res)) {
	case "480P":
		shortSide = 480
	case "720P", "768P":
		shortSide = 768
	case "1080P":
		shortSide = 1088
	case "2K":
		shortSide = 1440
	case "4K":
		shortSide = 2160
	}
	rw, rh := 16, 9
	parts := strings.Split(ratio, ":")
	if len(parts) == 2 {
		if a, err1 := strconv.Atoi(parts[0]); err1 == nil && a > 0 {
			if b, err2 := strconv.Atoi(parts[1]); err2 == nil && b > 0 {
				rw, rh = a, b
			}
		}
	}
	align16 := func(v int) int {
		if v < 64 {
			return 64
		}
		return ((v + 8) / 16) * 16
	}
	if rw >= rh {
		h := align16(shortSide)
		w := align16(int(math.Round(float64(h) * float64(rw) / float64(rh))))
		return w, h
	}
	w := align16(shortSide)
	h := align16(int(math.Round(float64(w) * float64(rh) / float64(rw))))
	return w, h
}

func (c *ComfyUIClient) Submit(ctx context.Context, req VideoSubmitRequest) (*VideoSubmitResponse, error) {
	cfg := c.cfg()
	mode := strings.ToLower(strings.TrimSpace(req.GenMode))
	if mode == "" {
		mode = "r2v"
	}
	seed := req.Seed
	if seed <= 0 {
		seed = rand.Int63n(2147483647) + 1
	}
	useLoRA := req.UseLoRA
	if cfg.DefaultUseLoRA != nil && req.Steps == 0 {
		useLoRA = *cfg.DefaultUseLoRA
	}
	steps := req.Steps
	if steps <= 0 {
		if useLoRA {
			steps = cfg.DefaultSteps
		} else {
			steps = 20
		}
	}
	w, h := DimensionsForRatioRes(req.Ratio, req.Resolution)
	frames := ComfyFramesFor(req.DurationSec)

	// Upload input images cleanly with ASCII names
	var refNames []string
	var firstName, lastName string
	for i, ref := range req.References {
		if ref.Role == "reference_audio" || ref.Role == "reference_video" {
			continue
		}
		fname := fmt.Sprintf("nex_%s_%d.png", strings.ReplaceAll(req.IdempotencyKey, "-", ""), i)
		uploaded, err := c.UploadImage(ctx, fname, ref.Data)
		if err != nil {
			return nil, err
		}
		switch ref.Role {
		case "first_frame":
			firstName = uploaded
		case "last_frame":
			lastName = uploaded
		default:
			refNames = append(refNames, uploaded)
		}
	}
	if mode == "i2v" && firstName == "" && len(refNames) > 0 {
		firstName = refNames[0]
	}
	if mode == "flf" {
		if firstName == "" && len(refNames) > 0 {
			firstName = refNames[0]
		}
		if lastName == "" && len(refNames) > 1 {
			lastName = refNames[1]
		}
	}

	var graph any
	if tpl, ok := cfg.WorkflowMapping[mode]; ok && strings.TrimSpace(tpl) != "" {
		promptJSON, _ := json.Marshal(req.Prompt)
		rendered := strings.NewReplacer(
			`"{{PROMPT}}"`, string(promptJSON),
			"{{WIDTH}}", strconv.Itoa(w),
			"{{HEIGHT}}", strconv.Itoa(h),
			"{{FRAMES}}", strconv.Itoa(frames),
			"{{SEED}}", strconv.FormatInt(seed, 10),
			"{{STEPS}}", strconv.Itoa(steps),
			"{{FIRST_FRAME}}", firstName,
			"{{LAST_FRAME}}", lastName,
		).Replace(tpl)
		var custom any
		if err := json.Unmarshal([]byte(rendered), &custom); err != nil {
			return nil, fmt.Errorf("invalid custom ComfyUI workflow template for %s: %w", mode, err)
		}
		graph = custom
	} else {
		graph = buildDefaultH3ComfyGraph(cfg, mode, req.Prompt, req.IdempotencyKey, w, h, frames, seed, steps, useLoRA, refNames, firstName, lastName)
	}

	payload, _ := json.Marshal(map[string]any{
		"prompt":    graph,
		"client_id": cfg.ClientID,
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/prompt", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.addAuth(httpReq)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("UNKNOWN_SUBMIT: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("comfyui submit http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 500)])))
	}
	promptID, _ := parsed["prompt_id"].(string)
	if promptID == "" {
		return nil, errors.New("UNKNOWN_SUBMIT: comfyui missing prompt_id")
	}
	return &VideoSubmitResponse{TaskID: promptID, Status: "queued", Raw: parsed}, nil
}

func buildDefaultH3ComfyGraph(cfg comfyConfig, mode, prompt, prefix string, w, h, frames int, seed int64, steps int, useLoRA bool, refs []string, firstFrame, lastFrame string) map[string]any {
	unet, lora := cfg.Ref2VAUnet, cfg.Ref2VALoRA
	if mode == "i2v" || mode == "flf" {
		unet, lora = cfg.FL2VAUnet, cfg.FL2VALoRA
	}
	if prefix == "" {
		prefix = fmt.Sprintf("take_%d", seed)
	}
	p := map[string]any{
		"1":  map[string]any{"class_type": "UNETLoader", "inputs": map[string]any{"unet_name": unet, "weight_dtype": "default"}},
		"3":  map[string]any{"class_type": "CLIPLoader", "inputs": map[string]any{"clip_name": cfg.TextEncoder, "type": "minimax", "device": "default"}},
		"4":  map[string]any{"class_type": "VAELoader", "inputs": map[string]any{"vae_name": cfg.VideoVAE}},
		"5":  map[string]any{"class_type": "VAELoader", "inputs": map[string]any{"vae_name": cfg.AudioVAE}},
		"12": map[string]any{"class_type": "BasicScheduler", "inputs": map[string]any{"model": []any{"1", 0}, "scheduler": cfg.Scheduler, "steps": steps, "denoise": 1.0}},
		"13": map[string]any{"class_type": "KSamplerSelect", "inputs": map[string]any{"sampler_name": cfg.SamplerName}},
		"14": map[string]any{"class_type": "RandomNoise", "inputs": map[string]any{"noise_seed": seed}},
		"15": map[string]any{"class_type": "SamplerCustomAdvanced", "inputs": map[string]any{
			"noise": []any{"14", 0}, "guider": []any{"11", 0}, "sampler": []any{"13", 0},
			"sigmas": []any{"12", 0}, "latent_image": []any{"10", 1},
		}},
		"16": map[string]any{"class_type": "VAEDecode", "inputs": map[string]any{"samples": []any{"15", 0}, "vae": []any{"4", 0}}},
		"17": map[string]any{"class_type": "VAEDecodeAudio", "inputs": map[string]any{"samples": []any{"15", 0}, "vae": []any{"5", 0}}},
		"18": map[string]any{"class_type": "CreateVideo", "inputs": map[string]any{"images": []any{"16", 0}, "audio": []any{"17", 0}, "fps": 24.0}},
		"19": map[string]any{"class_type": "SaveVideo", "inputs": map[string]any{"video": []any{"18", 0}, "filename_prefix": "nex_drama/" + prefix, "format": "auto", "codec": "auto"}},
	}
	modelRef := []any{"1", 0}
	if useLoRA && lora != "" {
		p["2"] = map[string]any{"class_type": "LoraLoaderModelOnly", "inputs": map[string]any{"model": []any{"1", 0}, "lora_name": lora, "strength_model": 1.0}}
		modelRef = []any{"2", 0}
	}
	p["11"] = map[string]any{"class_type": "BasicGuider", "inputs": map[string]any{"model": modelRef, "conditioning": []any{"10", 0}}}

	common := map[string]any{
		"clip": []any{"3", 0}, "prompt": prompt, "width": w, "height": h, "length": frames,
	}
	if mode == "i2v" || mode == "flf" {
		inputs := map[string]any{"vae": []any{"4", 0}}
		for k, v := range common {
			inputs[k] = v
		}
		if firstFrame != "" {
			p["30"] = map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": firstFrame}}
			inputs["first_frame"] = []any{"30", 0}
		}
		if mode == "flf" && lastFrame != "" {
			p["31"] = map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": lastFrame}}
			inputs["last_frame"] = []any{"31", 0}
		}
		p["10"] = map[string]any{"class_type": "MiniMaxH3ImageToVideo", "inputs": inputs}
	} else {
		inputs := map[string]any{"vae": []any{"4", 0}, "audio_vae": []any{"5", 0}, "ref_image_size": "match"}
		for k, v := range common {
			inputs[k] = v
		}
		for i, name := range refs {
			nid := strconv.Itoa(30 + i)
			p[nid] = map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": name}}
			inputs[fmt.Sprintf("ref_images.ref_image_%d", i)] = []any{nid, 0}
		}
		p["10"] = map[string]any{"class_type": "MiniMaxH3ReferenceToVideo", "inputs": inputs}
	}
	return p
}

func (c *ComfyUIClient) getJSON(ctx context.Context, path string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
	if err != nil {
		return nil, err
	}
	c.addAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("comfyui %s http %d: %s", path, resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 400)])))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *ComfyUIClient) postJSON(ctx context.Context, path string, body any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.addAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("comfyui %s http %d: %s", path, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func queueHasPrompt(q map[string]any, key, promptID string) bool {
	items, _ := q[key].([]any)
	for _, it := range items {
		arr, _ := it.([]any)
		if len(arr) >= 2 {
			if pid, _ := arr[1].(string); pid == promptID {
				return true
			}
		}
	}
	return false
}

func (c *ComfyUIClient) Query(ctx context.Context, promptID string) (*VideoQueryResponse, error) {
	q, err := c.getJSON(ctx, "/queue")
	if err != nil {
		return nil, err
	}
	if queueHasPrompt(q, "queue_running", promptID) {
		return &VideoQueryResponse{TaskID: promptID, Status: "running", Raw: q}, nil
	}
	if queueHasPrompt(q, "queue_pending", promptID) {
		return &VideoQueryResponse{TaskID: promptID, Status: "pending", Raw: q}, nil
	}
	hist, err := c.getJSON(ctx, "/history/"+url.PathEscape(promptID))
	if err != nil {
		return nil, err
	}
	entry, _ := hist[promptID].(map[string]any)
	if entry == nil {
		return &VideoQueryResponse{TaskID: promptID, Status: "unknown", Raw: hist}, nil
	}
	st, _ := entry["status"].(map[string]any)
	statusStr, _ := st["status_str"].(string)
	completed, _ := st["completed"].(bool)
	if statusStr == "error" || !completed {
		msgRaw, _ := json.Marshal(st["messages"])
		return &VideoQueryResponse{
			TaskID:      promptID,
			Status:      "failed",
			PointStatus: "released",
			ErrorMsg:    string(msgRaw[:min(len(msgRaw), 1000)]),
			Raw:         entry,
		}, nil
	}

	// Scan ComfyUI node outputs for generated video files (.mp4 / .mov / .webm)
	outputs, _ := entry["outputs"].(map[string]any)
	var foundFile, foundSub, foundType string
	for _, nodeVal := range outputs {
		nodeOut, _ := nodeVal.(map[string]any)
		for _, field := range []string{"videos", "video", "gifs", "images"} {
			arr, _ := nodeOut[field].([]any)
			for _, item := range arr {
				m, _ := item.(map[string]any)
				fname, _ := m["filename"].(string)
				lower := strings.ToLower(fname)
				if strings.HasSuffix(lower, ".mp4") || strings.HasSuffix(lower, ".mov") || strings.HasSuffix(lower, ".webm") {
					foundFile = fname
					foundSub, _ = m["subfolder"].(string)
					foundType, _ = m["type"].(string)
					if foundType == "" {
						foundType = "output"
					}
				}
			}
		}
	}
	if foundFile == "" {
		return &VideoQueryResponse{
			TaskID:      promptID,
			Status:      "failed",
			PointStatus: "released",
			ErrorMsg:    "ComfyUI 任务已完成但输出中未找到视频文件",
			Raw:         entry,
		}, nil
	}

	qParams := url.Values{}
	qParams.Set("filename", foundFile)
	if foundSub != "" {
		qParams.Set("subfolder", foundSub)
	}
	qParams.Set("type", foundType)
	zero := 0.0
	return &VideoQueryResponse{
		TaskID:      promptID,
		Status:      "succeeded",
		DownloadURL: c.baseURL() + "/view?" + qParams.Encode(),
		PointCost:   &zero,
		PointStatus: "consumed",
		Raw:         entry,
	}, nil
}

// Cancel deletes a pending prompt from ComfyUI's queue or interrupts it if currently executing (matching vm_driver.py CMD=cancel).
func (c *ComfyUIClient) Cancel(ctx context.Context, promptID string) (string, error) {
	q, err := c.getJSON(ctx, "/queue")
	if err != nil {
		return "", err
	}
	if queueHasPrompt(q, "queue_pending", promptID) {
		if err := c.postJSON(ctx, "/queue", map[string]any{"delete": []string{promptID}}); err != nil {
			return "", err
		}
		return "removed_from_queue", nil
	}
	if queueHasPrompt(q, "queue_running", promptID) {
		if err := c.postJSON(ctx, "/interrupt", map[string]any{}); err != nil {
			return "", err
		}
		return "interrupted_running", nil
	}
	return "not_in_queue", nil
}

// FreeMemory unloads cached models from GPU VRAM.
func (c *ComfyUIClient) FreeMemory(ctx context.Context) error {
	return c.postJSON(ctx, "/free", map[string]any{"unload_models": true, "free_memory": true})
}

func (c *ComfyUIClient) Download(ctx context.Context, downloadURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	c.addAuth(req)
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("comfyui download http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 500*1024*1024))
}

func (c *ComfyUIClient) Ping(ctx context.Context) (map[string]any, error) {
	stats, err := c.getJSON(ctx, "/system_stats")
	if err != nil {
		return nil, err
	}
	stats["ok"] = true
	stats["driver"] = "comfyui"
	stats["endpoint"] = c.baseURL()
	return stats, nil
}
