package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LocalBackend stores media files on local disk (development & testing).
type LocalBackend struct {
	root string
}

func NewLocalBackend(root string) (*LocalBackend, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &LocalBackend{root: abs}, nil
}

func (b *LocalBackend) Driver() string { return "local" }

func (b *LocalBackend) resolve(objectKey string) (string, error) {
	cleaned := filepath.Clean(strings.TrimLeft(objectKey, "/\\"))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", errors.New("invalid object key")
	}
	full := filepath.Join(b.root, cleaned)
	rel, err := filepath.Rel(b.root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("object key escapes storage root")
	}
	return full, nil
}

func (b *LocalBackend) Put(_ context.Context, objectKey string, body io.Reader, _ int64, _ string) (*PutResult, error) {
	dst, err := b.resolve(objectKey)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*.tmp")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), body)
	if err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return nil, err
	}
	return &PutResult{
		ObjectKey: strings.ReplaceAll(objectKey, "\\", "/"),
		SizeBytes: n,
		SHA256:    hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func (b *LocalBackend) Get(_ context.Context, objectKey string, rangeHeader string) (*GetResult, error) {
	full, err := b.resolve(objectKey)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	size := info.Size()
	ct := mime.TypeByExtension(filepath.Ext(full))
	if ct == "" {
		ct = "application/octet-stream"
	}

	if rangeHeader == "" {
		return &GetResult{
			Body:          f,
			ContentType:   ct,
			ContentLength: size,
			StatusCode:    http.StatusOK,
			AcceptRanges:  "bytes",
		}, nil
	}

	start, end, ok := parseByteRange(rangeHeader, size)
	if !ok {
		f.Close()
		return nil, fmt.Errorf("invalid range %q", rangeHeader)
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	length := end - start + 1
	return &GetResult{
		Body:          &limitedReadCloser{r: io.LimitReader(f, length), c: f},
		ContentType:   ct,
		ContentLength: length,
		ContentRange:  fmt.Sprintf("bytes %d-%d/%d", start, end, size),
		StatusCode:    http.StatusPartialContent,
		AcceptRanges:  "bytes",
	}, nil
}

func (b *LocalBackend) Delete(_ context.Context, objectKey string) error {
	full, err := b.resolve(objectKey)
	if err != nil {
		return err
	}
	err = os.Remove(full)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (b *LocalBackend) PresignGet(_ context.Context, objectKey string, _ time.Duration) (string, error) {
	return "", errors.New("presigned URLs are not supported for local storage; use authenticated proxy")
}

type limitedReadCloser struct {
	r io.Reader
	c io.Closer
}

func (l *limitedReadCloser) Read(p []byte) (int, error) { return l.r.Read(p) }
func (l *limitedReadCloser) Close() error               { return l.c.Close() }

func parseByteRange(header string, size int64) (int64, int64, bool) {
	if !strings.HasPrefix(header, "bytes=") || size <= 0 {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(header, "bytes=")
	if strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, found := strings.Cut(spec, "-")
	if !found || (a == "" && b == "") {
		return 0, 0, false
	}
	var start, end int64
	var err error
	if a == "" {
		suffix, err := strconv.ParseInt(b, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix >= size {
			start = 0
		} else {
			start = size - suffix
		}
		end = size - 1
	} else {
		start, err = strconv.ParseInt(a, 10, 64)
		if err != nil || start < 0 || start >= size {
			return 0, 0, false
		}
		if b == "" {
			end = size - 1
		} else {
			end, err = strconv.ParseInt(b, 10, 64)
			if err != nil || end < start {
				return 0, 0, false
			}
			if end >= size {
				end = size - 1
			}
		}
	}
	return start, end, true
}
