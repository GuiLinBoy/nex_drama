package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"nex_drama/server/internal/crypto"
	"nex_drama/server/internal/providers"
)

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	verdict := s.Auth.CheckBrowser(r.Context(), r)
	status := verdict.Status
	if status == http.StatusUnauthorized {
		status = http.StatusOK
	}
	resp := map[string]any{
		"authenticated": verdict.Status == http.StatusOK,
		"loginUrl":      s.Auth.LoginURL(),
		"logoutUrl":     s.Auth.LogoutURL(),
		"devBypass":     s.Cfg.DevAuthBypass,
	}
	if verdict.Session != nil {
		resp["user"] = map[string]any{
			"userId":      verdict.Session.UserID,
			"handle":      verdict.Session.Handle,
			"displayName": verdict.Session.DisplayName,
			"role":        verdict.Session.Role,
		}
		resp["csrfToken"] = verdict.Session.CSRFToken
	}
	if verdict.Error != "" {
		resp["error"] = verdict.Error
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleLoginRedirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.Auth.LoginURL(), http.StatusFound)
}

func (s *Server) handleLogoutRedirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.Auth.LogoutURL(), http.StatusFound)
}

func (s *Server) handleGetRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	var h3Max, imgMax, imgDaily, projMax int
	var wfMode string
	var genres json.RawMessage
	var updatedAt time.Time
	err := s.Pool.QueryRow(r.Context(), `
		SELECT h3_max_running, image_max_running, image_daily_cap, active_projects_max, default_workflow_mode, genre_configs, updated_at
		FROM runtime_settings WHERE id = 1
	`).Scan(&h3Max, &imgMax, &imgDaily, &projMax, &wfMode, &genres, &updatedAt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"h3MaxRunning":        h3Max,
		"imageMaxRunning":     imgMax,
		"imageDailyCap":       imgDaily,
		"activeProjectsMax":   projMax,
		"defaultWorkflowMode": wfMode,
		"genreConfigs":        genres,
		"updatedAt":           updatedAt,
	})
}

func (s *Server) handleUpdateRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		H3MaxRunning        *int            `json:"h3MaxRunning"`
		ImageMaxRunning     *int            `json:"imageMaxRunning"`
		ImageDailyCap       *int            `json:"imageDailyCap"`
		ActiveProjectsMax   *int            `json:"activeProjectsMax"`
		DefaultWorkflowMode *string         `json:"defaultWorkflowMode"`
		GenreConfigs        json.RawMessage `json:"genreConfigs"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	uid, _ := currentActor(r)
	_, err := s.Pool.Exec(r.Context(), `
		UPDATE runtime_settings SET
			h3_max_running = COALESCE($1, h3_max_running),
			image_max_running = COALESCE($2, image_max_running),
			image_daily_cap = COALESCE($3, image_daily_cap),
			active_projects_max = COALESCE($4, active_projects_max),
			default_workflow_mode = COALESCE($5, default_workflow_mode),
			genre_configs = COALESCE($6, genre_configs),
			updated_by = $7,
			updated_at = NOW()
		WHERE id = 1
	`, body.H3MaxRunning, body.ImageMaxRunning, body.ImageDailyCap, body.ActiveProjectsMax,
		body.DefaultWorkflowMode, nilIfEmptyJSON(body.GenreConfigs), uid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleGetRuntimeSettings(w, r)
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	cat := strings.TrimSpace(r.URL.Query().Get("category"))
	query := `
		SELECT id, category, driver, name, base_url, (api_key_enc IS NOT NULL), api_key_mask, default_model, config_json, is_default, enabled, updated_at
		FROM provider_profiles
	`
	var args []any
	if cat != "" {
		query += " WHERE category = $1"
		args = append(args, cat)
	}
	query += " ORDER BY category, is_default DESC, created_at DESC"
	rows, err := s.Pool.Query(r.Context(), query, args...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	list := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var category, driver, name, baseURL, mask, model string
		var hasKey, isDefault, enabled bool
		var cfg json.RawMessage
		var updatedAt time.Time
		if err := rows.Scan(&id, &category, &driver, &name, &baseURL, &hasKey, &mask, &model, &cfg, &isDefault, &enabled, &updatedAt); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "category": category, "driver": driver, "name": name,
			"baseUrl": baseURL, "hasApiKey": hasKey, "apiKeyMask": mask,
			"defaultModel": model, "config": cfg, "isDefault": isDefault,
			"enabled": enabled, "updatedAt": updatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Category     string          `json:"category"`
		Driver       string          `json:"driver"`
		Name         string          `json:"name"`
		BaseURL      string          `json:"baseUrl"`
		APIKey       string          `json:"apiKey"`
		DefaultModel string          `json:"defaultModel"`
		Config       json.RawMessage `json:"config"`
		IsDefault    bool            `json:"isDefault"`
		Enabled      *bool           `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.Category) == "" || strings.TrimSpace(body.Driver) == "" {
		writeErr(w, http.StatusBadRequest, "category, driver 和 name 不能为空")
		return
	}
	id := uuid.New()
	var keyEnc []byte
	var mask string
	if trimmed := strings.TrimSpace(body.APIKey); trimmed != "" {
		var err error
		keyEnc, err = s.Vault.Encrypt(trimmed, id.String()+":api_key")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "加密密钥失败")
			return
		}
		mask = crypto.MaskKey(trimmed)
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	cfg := body.Config
	if len(cfg) == 0 {
		cfg = json.RawMessage("{}")
	}
	uid, _ := currentActor(r)
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())
	if body.IsDefault {
		_, _ = tx.Exec(r.Context(), `UPDATE provider_profiles SET is_default = FALSE WHERE category = $1`, body.Category)
	}
	_, err = tx.Exec(r.Context(), `
		INSERT INTO provider_profiles (id, category, driver, name, base_url, api_key_enc, api_key_mask, default_model, config_json, is_default, enabled, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	`, id, body.Category, body.Driver, strings.TrimSpace(body.Name), strings.TrimSpace(body.BaseURL),
		keyEnc, mask, strings.TrimSpace(body.DefaultModel), cfg, body.IsDefault, enabled, uid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "category": body.Category, "driver": body.Driver, "name": body.Name,
		"baseUrl": body.BaseURL, "hasApiKey": len(keyEnc) > 0, "apiKeyMask": mask,
		"defaultModel": body.DefaultModel, "isDefault": body.IsDefault, "enabled": enabled,
	})
}

func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid provider id")
		return
	}
	var body struct {
		Name         *string         `json:"name"`
		Driver       *string         `json:"driver"`
		BaseURL      *string         `json:"baseUrl"`
		APIKey       *string         `json:"apiKey"`
		DefaultModel *string         `json:"defaultModel"`
		Config       json.RawMessage `json:"config"`
		IsDefault    *bool           `json:"isDefault"`
		Enabled      *bool           `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	var category string
	if err := tx.QueryRow(r.Context(), `SELECT category FROM provider_profiles WHERE id = $1`, id).Scan(&category); err != nil {
		writeErr(w, http.StatusNotFound, "渠道不存在")
		return
	}
	if body.IsDefault != nil && *body.IsDefault {
		_, _ = tx.Exec(r.Context(), `UPDATE provider_profiles SET is_default = FALSE WHERE category = $1 AND id <> $2`, category, id)
	}
	var keyEnc []byte
	var mask *string
	if body.APIKey != nil && strings.TrimSpace(*body.APIKey) != "" {
		plain := strings.TrimSpace(*body.APIKey)
		keyEnc, err = s.Vault.Encrypt(plain, id.String()+":api_key")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "加密密钥失败")
			return
		}
		m := crypto.MaskKey(plain)
		mask = &m
	}
	_, err = tx.Exec(r.Context(), `
		UPDATE provider_profiles SET
			name = COALESCE($1, name),
			driver = COALESCE($2, driver),
			base_url = COALESCE($3, base_url),
			api_key_enc = COALESCE($4, api_key_enc),
			api_key_mask = COALESCE($5, api_key_mask),
			default_model = COALESCE($6, default_model),
			config_json = COALESCE($7, config_json),
			is_default = COALESCE($8, is_default),
			enabled = COALESCE($9, enabled),
			updated_at = NOW()
		WHERE id = $10
	`, body.Name, body.Driver, body.BaseURL, keyEnc, mask, body.DefaultModel,
		nilIfEmptyJSON(body.Config), body.IsDefault, body.Enabled, id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "updated": true})
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid provider id")
		return
	}
	_, err = s.Pool.Exec(r.Context(), `DELETE FROM provider_profiles WHERE id = $1`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid provider id")
		return
	}
	var category string
	if err := s.Pool.QueryRow(r.Context(), `SELECT category FROM provider_profiles WHERE id = $1`, id).Scan(&category); err != nil {
		writeErr(w, http.StatusNotFound, "渠道不存在")
		return
	}
	prof, err := s.Providers.Resolve(r.Context(), category, &id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.Providers.TestConnection(r.Context(), prof)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func nilIfEmptyJSON(raw json.RawMessage) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return raw
}

var _ *providers.Profile
