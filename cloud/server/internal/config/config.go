package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	AppEnv               string
	APIAddr              string
	PublicOrigin         string
	DatabaseURL          string
	UserCenterURL        string
	UserCenterLoginURL   string
	AuthRequireAdmin     bool
	DevAuthBypass        bool
	DevAdminUserID       string
	DevAdminDisplayName  string
	MasterKey            []byte
	MCPBearerToken       string
	StorageDriver        string // "oss" or "local"
	StorageLocalDir      string
	OSSRegion            string
	OSSEndpoint          string
	OSSBucket            string
	OSSPrefix            string
	OSSAccessKeyID       string
	OSSAccessKeySecret   string
	FFmpegBin            string
	FFprobeBin           string
	SubtitleFontPath     string
	SubtitleFontBoldPath string
	WorkerMaxConcurrency int
	StaticDistDir        string
}

func Load() (*Config, error) {
	cfg := &Config{
		AppEnv:               envOr("APP_ENV", "production"),
		APIAddr:              envOr("API_ADDR", "127.0.0.1:8080"),
		PublicOrigin:         strings.TrimRight(os.Getenv("PUBLIC_ORIGIN"), "/"),
		DatabaseURL:          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		UserCenterURL:        strings.TrimRight(envOr("USER_CENTER_URL", "https://user.nexorai.com.cn"), "/"),
		UserCenterLoginURL:   strings.TrimSpace(os.Getenv("USER_CENTER_LOGIN_URL")),
		AuthRequireAdmin:     envBool("AUTH_REQUIRE_ADMIN", true),
		DevAuthBypass:        envBool("DEV_AUTH_BYPASS", false),
		DevAdminUserID:       envOr("DEV_ADMIN_USER_ID", "00000000000000000000000000000001"),
		DevAdminDisplayName:  envOr("DEV_ADMIN_DISPLAY_NAME", "Local Admin"),
		MCPBearerToken:       strings.TrimSpace(os.Getenv("MCP_BEARER_TOKEN")),
		StorageDriver:        strings.ToLower(envOr("STORAGE_DRIVER", "oss")),
		StorageLocalDir:      envOr("STORAGE_LOCAL_DIR", "./data/media"),
		OSSRegion:            strings.TrimSpace(os.Getenv("OSS_REGION")),
		OSSEndpoint:          strings.TrimSpace(os.Getenv("OSS_ENDPOINT")),
		OSSBucket:            strings.TrimSpace(os.Getenv("OSS_BUCKET")),
		OSSPrefix:            strings.Trim(envOr("OSS_PREFIX", "nex-drama"), "/"),
		OSSAccessKeyID:       strings.TrimSpace(os.Getenv("OSS_ACCESS_KEY_ID")),
		OSSAccessKeySecret:   strings.TrimSpace(os.Getenv("OSS_ACCESS_KEY_SECRET")),
		FFmpegBin:            envOr("FFMPEG_BIN", "ffmpeg"),
		FFprobeBin:           envOr("FFPROBE_BIN", "ffprobe"),
		SubtitleFontPath:     strings.TrimSpace(os.Getenv("SUBTITLE_FONT_PATH")),
		SubtitleFontBoldPath: strings.TrimSpace(os.Getenv("SUBTITLE_FONT_BOLD_PATH")),
		WorkerMaxConcurrency: envInt("WORKER_MAX_CONCURRENCY", 8),
		StaticDistDir:        strings.TrimSpace(os.Getenv("STATIC_DIST_DIR")),
	}
	if cfg.UserCenterLoginURL == "" {
		cfg.UserCenterLoginURL = cfg.UserCenterURL + "/login"
	}

	keyHex := strings.TrimSpace(os.Getenv("DRAMA_MASTER_KEY_HEX"))
	if keyHex == "" {
		return nil, errors.New("DRAMA_MASTER_KEY_HEX is required (64 hex chars / 32 bytes)")
	}
	key, err := hex.DecodeString(keyHex)
	if err != nil || len(key) != 32 {
		return nil, errors.New("DRAMA_MASTER_KEY_HEX must be exactly 64 hex characters (32 bytes)")
	}
	cfg.MasterKey = key

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	if c.PublicOrigin == "" {
		return errors.New("PUBLIC_ORIGIN is required")
	}
	if _, err := url.ParseRequestURI(c.PublicOrigin); err != nil {
		return fmt.Errorf("invalid PUBLIC_ORIGIN: %w", err)
	}
	if c.DevAuthBypass {
		if c.AppEnv != "development" {
			return errors.New("DEV_AUTH_BYPASS is only allowed when APP_ENV=development")
		}
		host, _, err := net.SplitHostPort(c.APIAddr)
		if err != nil || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
			return errors.New("DEV_AUTH_BYPASS requires API_ADDR to bind loopback only")
		}
	} else {
		if _, err := url.ParseRequestURI(c.UserCenterURL); err != nil {
			return fmt.Errorf("invalid USER_CENTER_URL: %w", err)
		}
	}
	switch c.StorageDriver {
	case "oss":
		if c.OSSBucket == "" || c.OSSAccessKeyID == "" || c.OSSAccessKeySecret == "" {
			return errors.New("OSS_BUCKET, OSS_ACCESS_KEY_ID and OSS_ACCESS_KEY_SECRET are required when STORAGE_DRIVER=oss")
		}
		if c.OSSEndpoint == "" && c.OSSRegion == "" {
			return errors.New("OSS_ENDPOINT or OSS_REGION is required when STORAGE_DRIVER=oss")
		}
	case "local":
		if c.StorageLocalDir == "" {
			return errors.New("STORAGE_LOCAL_DIR is required when STORAGE_DRIVER=local")
		}
	default:
		return fmt.Errorf("unsupported STORAGE_DRIVER %q (expected oss or local)", c.StorageDriver)
	}
	if c.WorkerMaxConcurrency < 1 {
		c.WorkerMaxConcurrency = 1
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
