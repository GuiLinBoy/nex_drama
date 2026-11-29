package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nex_drama/server/internal/crypto"
)

type Profile struct {
	ID           uuid.UUID       `json:"id"`
	Category     string          `json:"category"` // llm | image | video | tts | asr | render
	Driver       string          `json:"driver"`
	Name         string          `json:"name"`
	BaseURL      string          `json:"baseUrl"`
	APIKey       string          `json:"-"`
	APIKeyMask   string          `json:"apiKeyMask"`
	HasAPIKey    bool            `json:"hasApiKey"`
	DefaultModel string          `json:"defaultModel"`
	Config       json.RawMessage `json:"config"`
	IsDefault    bool            `json:"isDefault"`
	Enabled      bool            `json:"enabled"`
}

type Registry struct {
	pool  *pgxpool.Pool
	vault *crypto.Vault
}

func NewRegistry(pool *pgxpool.Pool, vault *crypto.Vault) *Registry {
	return &Registry{pool: pool, vault: vault}
}

// Resolve fetches a specific provider profile by ID, or falls back to the enabled default for the category.
func (r *Registry) Resolve(ctx context.Context, category string, explicitID *uuid.UUID) (*Profile, error) {
	var row Profile
	var keyEnc []byte
	var err error
	if explicitID != nil && *explicitID != uuid.Nil {
		err = r.pool.QueryRow(ctx, `
			SELECT id, category, driver, name, base_url, api_key_enc, api_key_mask, default_model, config_json, is_default, enabled
			FROM provider_profiles
			WHERE id = $1 AND category = $2 AND enabled = TRUE
		`, *explicitID, category).Scan(
			&row.ID, &row.Category, &row.Driver, &row.Name, &row.BaseURL,
			&keyEnc, &row.APIKeyMask, &row.DefaultModel, &row.Config, &row.IsDefault, &row.Enabled,
		)
	} else {
		err = r.pool.QueryRow(ctx, `
			SELECT id, category, driver, name, base_url, api_key_enc, api_key_mask, default_model, config_json, is_default, enabled
			FROM provider_profiles
			WHERE category = $1 AND enabled = TRUE
			ORDER BY is_default DESC, updated_at DESC
			LIMIT 1
		`, category).Scan(
			&row.ID, &row.Category, &row.Driver, &row.Name, &row.BaseURL,
			&keyEnc, &row.APIKeyMask, &row.DefaultModel, &row.Config, &row.IsDefault, &row.Enabled,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("未找到已启用的 %s 渠道配置，请先在「模型与设置」中添加: %w", category, err)
	}
	if len(keyEnc) > 0 {
		plain, err := r.vault.Decrypt(keyEnc, row.ID.String()+":api_key")
		if err != nil {
			return nil, fmt.Errorf("解密渠道 %s 密钥失败: %w", row.Name, err)
		}
		row.APIKey = strings.TrimSpace(plain)
		row.HasAPIKey = row.APIKey != ""
	}
	return &row, nil
}

func (r *Registry) TestConnection(ctx context.Context, p *Profile) (map[string]any, error) {
	switch p.Category {
	case "llm":
		client := NewLLMClient(p)
		return client.Ping(ctx)
	case "image":
		client := NewImageClient(p)
		return client.Ping(ctx)
	case "video":
		client := NewVideoClient(p)
		return client.Balance(ctx)
	case "tts":
		client := NewTTSClient(p)
		return client.Ping(ctx)
	case "asr", "render":
		client := NewASRClient(p)
		return client.Ping(ctx)
	default:
		return nil, errors.New("unsupported provider category")
	}
}
