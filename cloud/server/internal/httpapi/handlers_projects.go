package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"nex_drama/server/internal/domain/review"
)

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	rows, err := s.Pool.Query(r.Context(), `
		SELECT
			p.id, p.title, p.description, p.genre, p.mode, p.ratio, p.target_duration_sec,
			p.workflow_mode, p.library_status, p.video_resolution, p.updated_at,
			(SELECT COUNT(*) FROM assets a WHERE a.project_id = p.id) AS asset_count,
			(SELECT COUNT(*) FROM assets a WHERE a.project_id = p.id AND a.status = 'approved') AS asset_approved,
			(SELECT COUNT(*) FROM clips c WHERE c.project_id = p.id) AS clip_count,
			(SELECT COUNT(*) FROM clips c WHERE c.project_id = p.id AND c.final_status = 'approved') AS clip_approved,
			(SELECT COUNT(*) FROM generation_tasks t WHERE t.project_id = p.id AND t.status IN ('queued','submitting','running','verifying','unknown')) AS active_tasks,
			(SELECT COUNT(*) FROM review_items rv WHERE rv.project_id = p.id AND rv.status IN ('pending','changes_requested','stale')) AS pending_reviews,
			(SELECT a.image_media_id FROM assets a WHERE a.project_id = p.id AND a.image_media_id IS NOT NULL ORDER BY a.asset_type = 'scene' DESC, a.updated_at DESC LIMIT 1) AS cover_media_id
		FROM projects p
		WHERE ($1 = '' OR p.library_status = $1)
		  AND ($2 = '' OR p.title ILIKE '%' || $2 || '%' OR p.description ILIKE '%' || $2 || '%')
		ORDER BY p.updated_at DESC
		LIMIT 200
	`, status, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var title, desc, genre, mode, ratio, wfMode, libStatus, res string
		var targetDur, assetsN, assetsOK, clipsN, clipsOK, activeT, pendingR int
		var coverID *uuid.UUID
		var updatedAt time.Time
		if err := rows.Scan(&id, &title, &desc, &genre, &mode, &ratio, &targetDur,
			&wfMode, &libStatus, &res, &updatedAt, &assetsN, &assetsOK, &clipsN, &clipsOK,
			&activeT, &pendingR, &coverID); err != nil {
			continue
		}
		item := map[string]any{
			"id": id, "title": title, "description": desc, "genre": genre,
			"mode": mode, "ratio": ratio, "targetDurationSec": targetDur,
			"workflowMode": wfMode, "libraryStatus": libStatus, "videoResolution": res,
			"updatedAt": updatedAt,
			"counts": map[string]int{
				"assets": assetsN, "assetsApproved": assetsOK,
				"clips": clipsN, "clipsApproved": clipsOK,
				"activeTasks": activeT, "pendingReviews": pendingR,
			},
		}
		if coverID != nil {
			item["coverUrl"] = "/api/v1/media/" + coverID.String()
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title             string     `json:"title"`
		Description       string     `json:"description"`
		Genre             string     `json:"genre"`
		Mode              string     `json:"mode"`
		Ratio             string     `json:"ratio"`
		TargetDurationSec int        `json:"targetDurationSec"`
		WorkflowMode      string     `json:"workflowMode"`
		VideoResolution   string     `json:"videoResolution"`
		StylePrompt       string     `json:"stylePrompt"`
		SourceTitle       string     `json:"sourceTitle"`
		SourceText        string     `json:"sourceText"`
		InitialVideoLimit float64    `json:"initialVideoLimit"`
		InitialImageLimit float64    `json:"initialImageLimit"`
		LLMProviderID     *uuid.UUID `json:"llmProviderId"`
		ImageProviderID   *uuid.UUID `json:"imageProviderId"`
		VideoProviderID   *uuid.UUID `json:"videoProviderId"`
		TTSProviderID     *uuid.UUID `json:"ttsProviderId"`
		ASRProviderID     *uuid.UUID `json:"asrProviderId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeErr(w, http.StatusBadRequest, "作品名称不能为空")
		return
	}
	if body.Genre == "" {
		body.Genre = "live-action"
	}
	if body.Mode == "" {
		body.Mode = "short"
	}
	if body.Ratio == "" {
		body.Ratio = "9:16"
	}
	if body.TargetDurationSec <= 0 {
		body.TargetDurationSec = 60
	}
	if body.WorkflowMode == "" {
		body.WorkflowMode = "streamlined"
	}
	if body.VideoResolution == "" {
		body.VideoResolution = "1080P"
	} else if body.VideoResolution == "768P" {
		body.VideoResolution = "720P"
	}
	imgModel := "grok-imagine-image-2.0"
	if body.Genre == "3d-guoman" {
		imgModel = "grok-imagine-image-quality"
	}

	uid, _ := currentActor(r)
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	var projectID uuid.UUID
	err = tx.QueryRow(r.Context(), `
		INSERT INTO projects (
			owner_user_id, title, description, genre, mode, ratio, target_duration_sec,
			workflow_mode, video_resolution, image_model, style_prompt,
			llm_provider_id, image_provider_id, video_provider_id, tts_provider_id, asr_provider_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING id
	`, uid, title, body.Description, body.Genre, body.Mode, body.Ratio, body.TargetDurationSec,
		body.WorkflowMode, body.VideoResolution, imgModel, body.StylePrompt,
		body.LLMProviderID, body.ImageProviderID, body.VideoProviderID, body.TTSProviderID, body.ASRProviderID).
		Scan(&projectID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	// Default first episode EP001
	_, _ = tx.Exec(r.Context(), `
		INSERT INTO episodes (project_id, code, title, target_duration_sec, sort_order)
		VALUES ($1,'EP001','第 1 集',$2,1)
	`, projectID, body.TargetDurationSec)

	// Optional initial source script
	if strings.TrimSpace(body.SourceText) != "" {
		st := strings.TrimSpace(body.SourceTitle)
		if st == "" {
			st = "原稿剧本"
		}
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO source_documents (project_id, doc_type, title, content_text, sha256, sort_order, created_by)
			VALUES ($1,'source',$2,$3,$4,1,$5)
		`, projectID, st, body.SourceText, review.Digest(body.SourceText), uid)
	}

	// Default budget batches (safe spending guardrails from day 1)
	vLimit := body.InitialVideoLimit
	if vLimit <= 0 {
		vLimit = 1000
	}
	iLimit := body.InitialImageLimit
	if iLimit <= 0 {
		iLimit = 20
	}
	_, _ = tx.Exec(r.Context(), `
		INSERT INTO budget_batches (project_id, name, kind, unit, limit_amount, created_by)
		VALUES ($1,'EP001-视频定稿','video','points',$2,$4),
		       ($1,'EP001-参考图','image','images',$3,$4),
		       ($1,'EP001-旁白配音','speech','points',200,$4)
	`, projectID, vLimit, iLimit, uid)

	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "总导演", "ingest", "project.created", title, "新建作品与初始预算批次", nil)
	writeJSON(w, http.StatusCreated, map[string]any{"id": projectID, "title": title})
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}

	var p struct {
		ID                  uuid.UUID       `json:"id"`
		OwnerUserID         string          `json:"ownerUserId"`
		Title               string          `json:"title"`
		Description         string          `json:"description"`
		Genre               string          `json:"genre"`
		Mode                string          `json:"mode"`
		Ratio               string          `json:"ratio"`
		CharacterSheetRatio string          `json:"characterSheetRatio"`
		TargetDurationSec   int             `json:"targetDurationSec"`
		WorkflowMode        string          `json:"workflowMode"`
		LibraryStatus       string          `json:"libraryStatus"`
		SpecStatus          string          `json:"specStatus"`
		LLMProviderID       *uuid.UUID      `json:"llmProviderId"`
		ImageProviderID     *uuid.UUID      `json:"imageProviderId"`
		VideoProviderID     *uuid.UUID      `json:"videoProviderId"`
		TTSProviderID       *uuid.UUID      `json:"ttsProviderId"`
		ASRProviderID       *uuid.UUID      `json:"asrProviderId"`
		ImageModel          string          `json:"imageModel"`
		VideoModel          string          `json:"videoModel"`
		VideoResolution     string          `json:"videoResolution"`
		VideoAudioMode      string          `json:"videoAudioMode"`
		UseContextIR        bool            `json:"useContextIr"`
		NarrationVoiceID    string          `json:"narrationVoiceId"`
		NarrationSpeed      float64         `json:"narrationSpeed"`
		StylePrompt         string          `json:"stylePrompt"`
		ConventionsMD       string          `json:"conventionsMd"`
		ContinuityBible     string          `json:"continuityBible"`
		VisualStyleBible    string          `json:"visualStyleBible"`
		ComplianceRules     string          `json:"complianceRules"`
		PostConfig          json.RawMessage `json:"postConfig"`
		DeliveryIntent      json.RawMessage `json:"deliveryIntent"`
		UpdatedAt           time.Time       `json:"updatedAt"`
	}
	err = s.Pool.QueryRow(r.Context(), `
		SELECT id, owner_user_id, title, description, genre, mode, ratio, character_sheet_ratio,
		       target_duration_sec, workflow_mode, library_status, spec_status,
		       llm_provider_id, image_provider_id, video_provider_id, tts_provider_id, asr_provider_id,
		       image_model, video_model, video_resolution, video_audio_mode, use_context_ir,
		       narration_voice_id, narration_speed, style_prompt, conventions_md,
		       continuity_bible, visual_style_bible, compliance_rules, post_config, delivery_intent, updated_at
		FROM projects WHERE id = $1
	`, projectID).Scan(
		&p.ID, &p.OwnerUserID, &p.Title, &p.Description, &p.Genre, &p.Mode, &p.Ratio, &p.CharacterSheetRatio,
		&p.TargetDurationSec, &p.WorkflowMode, &p.LibraryStatus, &p.SpecStatus,
		&p.LLMProviderID, &p.ImageProviderID, &p.VideoProviderID, &p.TTSProviderID, &p.ASRProviderID,
		&p.ImageModel, &p.VideoModel, &p.VideoResolution, &p.VideoAudioMode, &p.UseContextIR,
		&p.NarrationVoiceID, &p.NarrationSpeed, &p.StylePrompt, &p.ConventionsMD,
		&p.ContinuityBible, &p.VisualStyleBible, &p.ComplianceRules, &p.PostConfig, &p.DeliveryIntent, &p.UpdatedAt,
	)
	if err != nil {
		writeErr(w, http.StatusNotFound, "作品不存在")
		return
	}

	// Fetch scoped workspace collections for this single project cleanly.
	docs := s.queryDocuments(r.Context(), projectID)
	episodes := s.queryEpisodes(r.Context(), projectID)
	assets := s.queryAssets(r.Context(), projectID)
	clips := s.queryClips(r.Context(), projectID)
	voices, voiceAudit := s.queryVoicesWithAudit(r.Context(), projectID)
	reviews := s.queryReviews(r.Context(), projectID)
	budgets := s.queryBudgets(r.Context(), projectID)
	renders := s.queryRenders(r.Context(), projectID)

	writeJSON(w, http.StatusOK, map[string]any{
		"project":    p,
		"documents":  docs,
		"episodes":   episodes,
		"assets":     assets,
		"clips":      clips,
		"voices":     voices,
		"voiceAudit": voiceAudit,
		"reviews":    reviews,
		"budgets":    budgets,
		"renders":    renders,
	})
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		Title             *string         `json:"title"`
		Description       *string         `json:"description"`
		Genre             *string         `json:"genre"`
		Mode              *string         `json:"mode"`
		Ratio             *string         `json:"ratio"`
		TargetDurationSec *int            `json:"targetDurationSec"`
		WorkflowMode      *string         `json:"workflowMode"`
		LibraryStatus     *string         `json:"libraryStatus"`
		ImageModel        *string         `json:"imageModel"`
		VideoModel        *string         `json:"videoModel"`
		VideoResolution   *string         `json:"videoResolution"`
		VideoAudioMode    *string         `json:"videoAudioMode"`
		UseContextIR      *bool           `json:"useContextIr"`
		NarrationVoiceID  *string         `json:"narrationVoiceId"`
		NarrationSpeed    *float64        `json:"narrationSpeed"`
		StylePrompt       *string         `json:"stylePrompt"`
		ConventionsMD     *string         `json:"conventionsMd"`
		ContinuityBible   *string         `json:"continuityBible"`
		VisualStyleBible  *string         `json:"visualStyleBible"`
		ComplianceRules   *string         `json:"complianceRules"`
		PostConfig        json.RawMessage `json:"postConfig"`
		DeliveryIntent    json.RawMessage `json:"deliveryIntent"`
		LLMProviderID     *uuid.UUID      `json:"llmProviderId"`
		ImageProviderID   *uuid.UUID      `json:"imageProviderId"`
		VideoProviderID   *uuid.UUID      `json:"videoProviderId"`
		TTSProviderID     *uuid.UUID      `json:"ttsProviderId"`
		ASRProviderID     *uuid.UUID      `json:"asrProviderId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = s.Pool.Exec(r.Context(), `
		UPDATE projects SET
			title = COALESCE($1, title),
			description = COALESCE($2, description),
			genre = COALESCE($3, genre),
			mode = COALESCE($4, mode),
			ratio = COALESCE($5, ratio),
			target_duration_sec = COALESCE($6, target_duration_sec),
			workflow_mode = COALESCE($7, workflow_mode),
			library_status = COALESCE($8, library_status),
			image_model = COALESCE($9, image_model),
			video_model = COALESCE($10, video_model),
			video_resolution = COALESCE($11, video_resolution),
			video_audio_mode = COALESCE($12, video_audio_mode),
			use_context_ir = COALESCE($13, use_context_ir),
			narration_voice_id = COALESCE($14, narration_voice_id),
			narration_speed = COALESCE($15, narration_speed),
			style_prompt = COALESCE($16, style_prompt),
			conventions_md = COALESCE($17, conventions_md),
			post_config = COALESCE($18, post_config),
			delivery_intent = COALESCE($19, delivery_intent),
			llm_provider_id = COALESCE($20, llm_provider_id),
			image_provider_id = COALESCE($21, image_provider_id),
			video_provider_id = COALESCE($22, video_provider_id),
			tts_provider_id = COALESCE($23, tts_provider_id),
			asr_provider_id = COALESCE($24, asr_provider_id),
			continuity_bible = COALESCE($25, continuity_bible),
			visual_style_bible = COALESCE($26, visual_style_bible),
			compliance_rules = COALESCE($27, compliance_rules),
			updated_at = NOW()
		WHERE id = $28
	`, body.Title, body.Description, body.Genre, body.Mode, body.Ratio, body.TargetDurationSec,
		body.WorkflowMode, body.LibraryStatus, body.ImageModel, body.VideoModel, body.VideoResolution,
		body.VideoAudioMode, body.UseContextIR, body.NarrationVoiceID, body.NarrationSpeed,
		body.StylePrompt, body.ConventionsMD, nilIfEmptyJSON(body.PostConfig), nilIfEmptyJSON(body.DeliveryIntent),
		body.LLMProviderID, body.ImageProviderID, body.VideoProviderID, body.TTSProviderID, body.ASRProviderID,
		body.ContinuityBible, body.VisualStyleBible, body.ComplianceRules, projectID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Events.Publish(r.Context(), projectID, "project.updated", projectID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	_, err = s.Pool.Exec(r.Context(), `DELETE FROM projects WHERE id = $1`, projectID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleUpsertDocument(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		ID          *uuid.UUID `json:"id"`
		DocType     string     `json:"docType"` // source | outline | style_guide
		Title       string     `json:"title"`
		ContentText string     `json:"contentText"`
		SortOrder   int        `json:"sortOrder"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.DocType == "" {
		body.DocType = "source"
	}
	if strings.TrimSpace(body.Title) == "" {
		body.Title = "未命名文档"
	}
	sha := review.Digest(body.ContentText)
	uid, _ := currentActor(r)
	var docID uuid.UUID
	if body.ID != nil && *body.ID != uuid.Nil {
		err = s.Pool.QueryRow(r.Context(), `
			UPDATE source_documents SET title=$1, content_text=$2, sha256=$3, sort_order=$4, updated_at=NOW()
			WHERE id=$5 AND project_id=$6 RETURNING id
		`, body.Title, body.ContentText, sha, body.SortOrder, *body.ID, projectID).Scan(&docID)
	} else {
		err = s.Pool.QueryRow(r.Context(), `
			INSERT INTO source_documents (project_id, doc_type, title, content_text, sha256, sort_order, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id
		`, projectID, body.DocType, body.Title, body.ContentText, sha, body.SortOrder, uid).Scan(&docID)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Events.Publish(r.Context(), projectID, "project.updated", docID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": docID, "sha256": sha})
}

func (s *Server) handleDeleteDocument(w http.ResponseWriter, r *http.Request) {
	docID, err := parseUUID(r.PathValue("docId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid document id")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM source_documents WHERE id = $1`, docID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCreateEpisode(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		Code              string `json:"code"`
		Title             string `json:"title"`
		Synopsis          string `json:"synopsis"`
		TargetDurationSec int    `json:"targetDurationSec"`
		SortOrder         int    `json:"sortOrder"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.TargetDurationSec <= 0 {
		body.TargetDurationSec = 60
	}
	if body.SortOrder <= 0 {
		var maxOrder int
		_ = s.Pool.QueryRow(r.Context(), `SELECT COALESCE(MAX(sort_order),0) FROM episodes WHERE project_id=$1`, projectID).Scan(&maxOrder)
		body.SortOrder = maxOrder + 1
	}
	if body.Code == "" {
		body.Code = "EP" + pad3(body.SortOrder)
	}
	var id uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO episodes (project_id, code, title, synopsis, target_duration_sec, sort_order)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id
	`, projectID, body.Code, body.Title, body.Synopsis, body.TargetDurationSec, body.SortOrder).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "code": body.Code})
}

func (s *Server) handleUpdateEpisode(w http.ResponseWriter, r *http.Request) {
	epID, err := parseUUID(r.PathValue("epId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid episode id")
		return
	}
	var body struct {
		Title             *string `json:"title"`
		Synopsis          *string `json:"synopsis"`
		TargetDurationSec *int    `json:"targetDurationSec"`
		Status            *string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = s.Pool.Exec(r.Context(), `
		UPDATE episodes SET
			title = COALESCE($1, title),
			synopsis = COALESCE($2, synopsis),
			target_duration_sec = COALESCE($3, target_duration_sec),
			status = COALESCE($4, status),
			updated_at = NOW()
		WHERE id = $5
	`, body.Title, body.Synopsis, body.TargetDurationSec, body.Status, epID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleGetCanvasLayout(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "default"
	}
	uid, _ := currentActor(r)
	var layout, hidden json.RawMessage
	err = s.Pool.QueryRow(r.Context(), `
		SELECT layout_json, hidden_nodes FROM canvas_layouts
		WHERE project_id = $1 AND scope_key = $2 AND user_id = $3
	`, projectID, scope, uid).Scan(&layout, &hidden)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"layout": map[string]any{}, "hiddenNodes": []string{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"layout": layout, "hiddenNodes": hidden})
}

func (s *Server) handleSaveCanvasLayout(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		ScopeKey    string          `json:"scopeKey"`
		Layout      json.RawMessage `json:"layout"`
		HiddenNodes json.RawMessage `json:"hiddenNodes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ScopeKey == "" {
		body.ScopeKey = "default"
	}
	if len(body.Layout) == 0 {
		body.Layout = json.RawMessage("{}")
	}
	if len(body.HiddenNodes) == 0 {
		body.HiddenNodes = json.RawMessage("[]")
	}
	uid, _ := currentActor(r)
	_, err = s.Pool.Exec(r.Context(), `
		INSERT INTO canvas_layouts (project_id, scope_key, user_id, layout_json, hidden_nodes, updated_at)
		VALUES ($1,$2,$3,$4,$5,NOW())
		ON CONFLICT (project_id, scope_key, user_id) DO UPDATE SET
			layout_json = EXCLUDED.layout_json, hidden_nodes = EXCLUDED.hidden_nodes, updated_at = NOW()
	`, projectID, body.ScopeKey, uid, body.Layout, body.HiddenNodes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

func pad3(n int) string {
	if n < 10 {
		return "00" + string(rune('0'+n))
	}
	if n < 100 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
