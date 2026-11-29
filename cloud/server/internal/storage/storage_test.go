package storage

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalBackendPutGetRangeDelete(t *testing.T) {
	b, err := NewLocalBackend(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalBackend: %v", err)
	}
	ctx := context.Background()
	put, err := b.Put(ctx, "proj/clip.mp4", bytes.NewReader([]byte("0123456789abcdef")), 16, "video/mp4")
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if put.SizeBytes != 16 || len(put.SHA256) != 64 {
		t.Fatalf("unexpected put result: %+v", put)
	}

	res, err := b.Get(ctx, "proj/clip.mp4", "bytes=4-9")
	if err != nil {
		t.Fatalf("Get range: %v", err)
	}
	got, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(got) != "456789" || res.ContentRange != "bytes 4-9/16" {
		t.Fatalf("unexpected range result: code=%d range=%q body=%q", res.StatusCode, res.ContentRange, string(got))
	}

	if _, err := b.Put(ctx, "../escape.txt", bytes.NewReader([]byte("x")), 1, "text/plain"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	if err := b.Delete(ctx, "proj/clip.mp4"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestOSSBackendSignedPutGetPresignDelete(t *testing.T) {
	var mu sync.Mutex
	store := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "OSS ak-test:") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			store[r.URL.Path] = data
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := store[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(store, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	b, err := NewOSSBackend(OSSConfig{
		Endpoint:        srv.URL,
		Bucket:          "my-bucket",
		Prefix:          "nex-drama",
		AccessKeyID:     "ak-test",
		AccessKeySecret: "sk-test",
	})
	if err != nil {
		t.Fatalf("NewOSSBackend: %v", err)
	}
	ctx := context.Background()
	put, err := b.Put(ctx, "p1/hero.png", bytes.NewReader([]byte("pngdata")), 7, "image/png")
	if err != nil {
		t.Fatalf("OSS Put: %v", err)
	}
	if put.ObjectKey != "nex-drama/p1/hero.png" {
		t.Fatalf("unexpected key %q", put.ObjectKey)
	}
	res, err := b.Get(ctx, put.ObjectKey, "")
	if err != nil {
		t.Fatalf("OSS Get: %v", err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(got) != "pngdata" {
		t.Fatalf("got %q, want pngdata", string(got))
	}
	signed, err := b.PresignGet(ctx, put.ObjectKey, 5*time.Minute)
	if err != nil || !strings.Contains(signed, "Signature=") || !strings.Contains(signed, "OSSAccessKeyId=ak-test") {
		t.Fatalf("unexpected presign url: %q err=%v", signed, err)
	}
	if err := b.Delete(ctx, put.ObjectKey); err != nil {
		t.Fatalf("OSS Delete: %v", err)
	}
}
