package storage

import (
	"context"
	"io"
	"time"
)

type PutResult struct {
	ObjectKey string
	SizeBytes int64
	SHA256    string
}

type GetResult struct {
	Body          io.ReadCloser
	ContentType   string
	ContentLength int64
	ContentRange  string
	StatusCode    int
	AcceptRanges  string
}

// Backend abstracts binary media storage (Aliyun OSS direct or local disk for dev/tests).
type Backend interface {
	Driver() string
	Put(ctx context.Context, objectKey string, body io.Reader, size int64, contentType string) (*PutResult, error)
	Get(ctx context.Context, objectKey string, rangeHeader string) (*GetResult, error)
	Delete(ctx context.Context, objectKey string) error
	PresignGet(ctx context.Context, objectKey string, ttl time.Duration) (string, error)
}
