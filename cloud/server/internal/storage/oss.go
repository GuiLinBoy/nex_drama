package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type OSSConfig struct {
	Region          string
	Endpoint        string
	Bucket          string
	Prefix          string
	AccessKeyID     string
	AccessKeySecret string
	HTTPClient      *http.Client
}

// OSSBackend connects directly to Aliyun OSS using signed REST requests.
// Supports streaming Range downloads and short-lived presigned GET URLs without exposing credentials.
type OSSBackend struct {
	cfg      OSSConfig
	baseURL  *url.URL
	client   *http.Client
	hostMode string // "vhost" (bucket.endpoint) or "path" (custom test server)
}

func NewOSSBackend(cfg OSSConfig) (*OSSBackend, error) {
	ep := strings.TrimSpace(cfg.Endpoint)
	if ep == "" {
		if cfg.Region == "" {
			return nil, fmt.Errorf("OSS endpoint or region is required")
		}
		ep = fmt.Sprintf("https://oss-%s.aliyuncs.com", strings.TrimPrefix(cfg.Region, "oss-"))
	}
	if !strings.Contains(ep, "://") {
		ep = "https://" + ep
	}
	parsed, err := url.Parse(ep)
	if err != nil {
		return nil, fmt.Errorf("invalid OSS endpoint: %w", err)
	}
	hostMode := "vhost"
	if strings.Contains(parsed.Host, "127.0.0.1") || strings.Contains(parsed.Host, "localhost") {
		hostMode = "path"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &OSSBackend{
		cfg:      cfg,
		baseURL:  parsed,
		client:   client,
		hostMode: hostMode,
	}, nil
}

func (o *OSSBackend) Driver() string { return "oss" }

func (o *OSSBackend) fullKey(objectKey string) string {
	k := strings.TrimLeft(strings.ReplaceAll(objectKey, "\\", "/"), "/")
	if o.cfg.Prefix != "" && !strings.HasPrefix(k, o.cfg.Prefix+"/") {
		return strings.Trim(o.cfg.Prefix, "/") + "/" + k
	}
	return k
}

func (o *OSSBackend) objectURL(key string) string {
	escaped := escapeObjectKey(key)
	if o.hostMode == "path" {
		return fmt.Sprintf("%s://%s/%s/%s", o.baseURL.Scheme, o.baseURL.Host, o.cfg.Bucket, escaped)
	}
	return fmt.Sprintf("%s://%s.%s/%s", o.baseURL.Scheme, o.cfg.Bucket, o.baseURL.Host, escaped)
}

func escapeObjectKey(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func (o *OSSBackend) signV1(method, contentMD5, contentType, date, canonicalResource string) string {
	strToSign := strings.Join([]string{method, contentMD5, contentType, date, canonicalResource}, "\n")
	mac := hmac.New(sha1.New, []byte(o.cfg.AccessKeySecret))
	mac.Write([]byte(strToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (o *OSSBackend) Put(ctx context.Context, objectKey string, body io.Reader, _ int64, contentType string) (*PutResult, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// Buffer up to memory / temp file to compute exact SHA256 and Content-Length cleanly.
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("read upload body: %w", err)
	}
	sum := sha256.Sum256(data)
	key := o.fullKey(objectKey)
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	canonicalRes := "/" + o.cfg.Bucket + "/" + key
	sig := o.signV1(http.MethodPut, "", contentType, dateStr, canonicalRes)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, o.objectURL(key), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Date", dateStr)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "OSS "+o.cfg.AccessKeyID+":"+sig)

	resp, err := o.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oss put request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("oss put failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return &PutResult{
		ObjectKey: key,
		SizeBytes: int64(len(data)),
		SHA256:    hex.EncodeToString(sum[:]),
	}, nil
}

func (o *OSSBackend) Get(ctx context.Context, objectKey string, rangeHeader string) (*GetResult, error) {
	key := o.fullKey(objectKey)
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	canonicalRes := "/" + o.cfg.Bucket + "/" + key
	sig := o.signV1(http.MethodGet, "", "", dateStr, canonicalRes)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.objectURL(key), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Date", dateStr)
	req.Header.Set("Authorization", "OSS "+o.cfg.AccessKeyID+":"+sig)
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}

	resp, err := o.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oss get request: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		return nil, fmt.Errorf("oss get failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return &GetResult{
		Body:          resp.Body,
		ContentType:   resp.Header.Get("Content-Type"),
		ContentLength: resp.ContentLength,
		ContentRange:  resp.Header.Get("Content-Range"),
		StatusCode:    resp.StatusCode,
		AcceptRanges:  resp.Header.Get("Accept-Ranges"),
	}, nil
}

func (o *OSSBackend) Delete(ctx context.Context, objectKey string) error {
	key := o.fullKey(objectKey)
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	canonicalRes := "/" + o.cfg.Bucket + "/" + key
	sig := o.signV1(http.MethodDelete, "", "", dateStr, canonicalRes)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, o.objectURL(key), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Date", dateStr)
	req.Header.Set("Authorization", "OSS "+o.cfg.AccessKeyID+":"+sig)

	resp, err := o.client.Do(req)
	if err != nil {
		return fmt.Errorf("oss delete request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return fmt.Errorf("oss delete failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
}

func (o *OSSBackend) PresignGet(_ context.Context, objectKey string, ttl time.Duration) (string, error) {
	if ttl < 30*time.Second {
		ttl = 30 * time.Second
	}
	if ttl > time.Hour {
		ttl = time.Hour
	}
	key := o.fullKey(objectKey)
	expires := strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	canonicalRes := "/" + o.cfg.Bucket + "/" + key
	sig := o.signV1(http.MethodGet, "", "", expires, canonicalRes)

	q := url.Values{}
	q.Set("OSSAccessKeyId", o.cfg.AccessKeyID)
	q.Set("Expires", expires)
	q.Set("Signature", sig)
	return o.objectURL(key) + "?" + q.Encode(), nil
}
