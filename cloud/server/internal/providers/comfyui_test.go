package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestComfyUIClientLifecycleAndCancel(t *testing.T) {
	var uploaded []string
	var lastPrompt map[string]any
	var deletedIDs []string
	interrupted := false
	queueState := "pending"

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/system_stats":
			_ = json.NewEncoder(w).Encode(map[string]any{"system": map[string]any{"comfyui_version": "0.46"}})
		case r.Method == http.MethodPost && r.URL.Path == "/upload/image":
			_ = r.ParseMultipartForm(4 << 20)
			_, hdr, err := r.FormFile("image")
			if err != nil {
				http.Error(w, "no image", 400)
				return
			}
			uploaded = append(uploaded, hdr.Filename)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": hdr.Filename, "subfolder": ""})
		case r.Method == http.MethodPost && r.URL.Path == "/prompt":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastPrompt, _ = body["prompt"].(map[string]any)
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": "pid-flf-001"})
		case r.Method == http.MethodGet && r.URL.Path == "/queue":
			if queueState == "pending" {
				_ = json.NewEncoder(w).Encode(map[string]any{"queue_running": []any{}, "queue_pending": []any{[]any{0, "pid-flf-001"}}})
			} else if queueState == "running" {
				_ = json.NewEncoder(w).Encode(map[string]any{"queue_running": []any{[]any{0, "pid-flf-001"}}, "queue_pending": []any{}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"queue_running": []any{}, "queue_pending": []any{}})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/queue":
			var body struct {
				Delete []string `json:"delete"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			deletedIDs = append(deletedIDs, body.Delete...)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodPost && r.URL.Path == "/interrupt":
			interrupted = true
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/history/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pid-flf-001": map[string]any{
					"status": map[string]any{"status_str": "success", "completed": true},
					"outputs": map[string]any{
						"19": map[string]any{
							"videos": []any{map[string]any{"filename": "take.mp4", "subfolder": "nex_drama", "type": "output"}},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/view":
			_, _ = w.Write([]byte("FAKE_MP4_BYTES"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	vc := NewVideoClient(&Profile{Driver: "comfyui", BaseURL: ts.URL})
	stats, err := vc.Balance(context.Background())
	if err != nil || stats["ok"] != true {
		t.Fatalf("ping failed: %+v err=%v", stats, err)
	}

	sub, err := vc.Submit(context.Background(), VideoSubmitRequest{
		IdempotencyKey: "clip4w-a1",
		Prompt:         "Wide wheat field",
		DurationSec:    5,
		Resolution:     "720P",
		Ratio:          "16:9",
		GenMode:        "flf",
		Seed:           42,
		Steps:          6,
		UseLoRA:        true,
		References: []VideoRefData{
			{Role: "first_frame", Data: []byte("PNG1")},
			{Role: "last_frame", Data: []byte("PNG2")},
		},
	})
	if err != nil || sub.TaskID != "pid-flf-001" {
		t.Fatalf("submit failed: %+v err=%v", sub, err)
	}
	if len(uploaded) != 2 {
		t.Fatalf("expected 2 uploaded images, got %d", len(uploaded))
	}
	node10, _ := lastPrompt["10"].(map[string]any)
	if node10["class_type"] != "MiniMaxH3ImageToVideo" {
		t.Fatalf("expected FL2VA node MiniMaxH3ImageToVideo, got %v", node10["class_type"])
	}
	in10, _ := node10["inputs"].(map[string]any)
	if in10["first_frame"] == nil || in10["last_frame"] == nil {
		t.Fatalf("expected both first_frame and last_frame inputs on flf mode: %+v", in10)
	}

	// Cancel pending -> deletes from queue
	action, err := vc.Cancel(context.Background(), "pid-flf-001")
	if err != nil || action != "removed_from_queue" || len(deletedIDs) != 1 {
		t.Fatalf("pending cancel failed: action=%s deleted=%v err=%v", action, deletedIDs, err)
	}

	// Cancel running -> triggers /interrupt
	queueState = "running"
	action, err = vc.Cancel(context.Background(), "pid-flf-001")
	if err != nil || action != "interrupted_running" || !interrupted {
		t.Fatalf("running cancel failed: action=%s interrupted=%v err=%v", action, interrupted, err)
	}

	// Completed -> queries /history and downloads from /view
	queueState = "done"
	q, err := vc.Query(context.Background(), "pid-flf-001")
	if err != nil || q.Status != "succeeded" || !strings.Contains(q.DownloadURL, "filename=take.mp4") {
		t.Fatalf("query succeeded failed: %+v err=%v", q, err)
	}
	data, err := vc.Download(context.Background(), q.DownloadURL)
	if err != nil || string(data) != "FAKE_MP4_BYTES" {
		t.Fatalf("download failed: %q err=%v", string(data), err)
	}
}

func TestImageClientMultiRefEditFieldNames(t *testing.T) {
	var capturedFields []string
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		capturedFields = nil
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			capturedFields = append(capturedFields, part.FormName())
			_, _ = io.ReadAll(part)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(pngMagic)}},
		})
	}))
	defer ts.Close()

	ic := NewImageClient(&Profile{Driver: "openai_compat", BaseURL: ts.URL, DefaultModel: "gpt-image-2.6"})
	// Single base edit -> "image"
	if _, err := ic.Generate(context.Background(), ImageGenRequest{
		Prompt:     "remove beret",
		Size:       "1024x1536",
		References: []ImageRefUpload{{Filename: "base.png", Data: pngMagic}},
	}); err != nil {
		t.Fatalf("single edit failed: %v", err)
	}
	if !strings.Contains(strings.Join(capturedFields, ","), ",image") {
		t.Fatalf("expected 'image' field for single edit, got %v", capturedFields)
	}

	// Multi-ref edit -> "image[]"
	if _, err := ic.Generate(context.Background(), ImageGenRequest{
		Prompt: "combine father and son in wide shot",
		Size:   "1536x1024",
		References: []ImageRefUpload{
			{Filename: "base.png", Data: pngMagic},
			{Filename: "ref2.png", Data: pngMagic},
		},
	}); err != nil {
		t.Fatalf("multi edit failed: %v", err)
	}
	cnt := 0
	for _, f := range capturedFields {
		if f == "image[]" {
			cnt++
		}
	}
	if cnt != 2 {
		t.Fatalf("expected 2 'image[]' parts for multi-ref edit, got %v", capturedFields)
	}
}
