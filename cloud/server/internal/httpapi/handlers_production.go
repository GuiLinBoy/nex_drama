package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"nex_drama/server/internal/domain/billing"
	"nex_drama/server/internal/domain/review"
	"nex_drama/server/internal/jobs"
	"nex_drama/server/internal/providers"
)

// ----- Asset Multi-Ref Edit & Multi-Version Selection (No-Clobber) -----

func (s *Server) handleEditAssetImage(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var body struct {
		Prompt        string      `json:"prompt"`
		Label         string      `json:"label"`
		Size          string      `json:"size"`
		BaseMediaID   *uuid.UUID  `json:"baseMediaId"`
		RefMediaIDs   []uuid.UUID `json:"refMediaIds"`
		BudgetBatchID *uuid.UUID  `json:"budgetBatchId"`
		Model         string      `json:"model"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Prompt) == "" {
		writeErr(w, http.StatusBadRequest, "改图提示词不能为空")
		return
	}

	var projectID uuid.UUID
	var code string
	var currentImgID *uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, image_media_id FROM assets WHERE id=$1`, assetID).
		Scan(&projectID, &code, &currentImgID); err != nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	if body.BaseMediaID == nil && currentImgID != nil {
		body.BaseMediaID = currentImgID
	}

	var imgProviderID *uuid.UUID
	var defaultImgModel string
	_ = s.Pool.QueryRow(r.Context(), `SELECT image_provider_id, image_model FROM projects WHERE id=$1`, projectID).Scan(&imgProviderID, &defaultImgModel)
	prof, err := s.Providers.Resolve(r.Context(), "image", imgProviderID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	model := body.Model
	if model == "" {
		model = defaultImgModel
	}
	if model == "" {
		model = prof.DefaultModel
	}

	var batchID uuid.UUID
	if body.BudgetBatchID != nil && *body.BudgetBatchID != uuid.Nil {
		batchID = *body.BudgetBatchID
	} else if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM budget_batches WHERE project_id=$1 AND kind='image' ORDER BY created_at LIMIT 1`, projectID).Scan(&batchID); err != nil {
		writeErr(w, http.StatusConflict, "请先为作品创建生图预算批次")
		return
	}

	uid, _ := currentActor(r)
	taskID := uuid.New()
	idemp := "edit-" + taskID.String()
	reqJSON, _ := json.Marshal(body)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	_, err = tx.Exec(r.Context(), `
		INSERT INTO generation_tasks (
			id, project_id, budget_batch_id, provider_profile_id, task_type,
			target_type, target_id, target_code, idempotency_key, provider_driver,
			model, request_json, status, estimate_images, billing_status, created_by
		) VALUES ($1,$2,$3,$4,'image_gen','asset',$5,$6,$7,$8,$9,$10,'queued',1,'reserved',$11)
	`, taskID, projectID, batchID, prof.ID, assetID, code, idemp, prof.Driver, model, reqJSON, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := billing.ReserveInTx(r.Context(), tx, billing.ReserveRequest{
		ProjectID: projectID, BudgetBatchID: batchID, TaskID: taskID,
		OperationID: "charge:" + taskID.String(), ProviderDriver: prof.Driver,
		Kind: "image", EstimateImages: 1,
	}); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	inserted, err := s.River.InsertTx(r.Context(), tx, jobs.ImageGenArgs{
		TaskID:         taskID,
		ProjectID:      projectID,
		AssetID:        assetID,
		Operation:      "edit",
		Label:          body.Label,
		PromptOverride: body.Prompt,
		SizeOverride:   body.Size,
		BaseMediaID:    body.BaseMediaID,
		RefMediaIDs:    body.RefMediaIDs,
	}, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = tx.Exec(r.Context(), `UPDATE generation_tasks SET river_job_id=$1 WHERE id=$2`, inserted.Job.ID, taskID)
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "美术", "assets", "asset.edit_queued", code, "提交多图编辑/锁脸变体任务", map[string]any{"taskId": taskID})
	s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": "queued"})
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleSelectAssetVersion(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	verID, err := parseUUID(r.PathValue("versionId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid version id")
		return
	}
	var projectID, mediaID uuid.UUID
	var verNo int
	var op string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, media_id, version_no, operation FROM asset_versions
		WHERE id=$1 AND asset_id=$2
	`, verID, assetID).Scan(&projectID, &mediaID, &verNo, &op); err != nil {
		writeErr(w, http.StatusNotFound, "资产版本不存在")
		return
	}
	var sha string
	_ = s.Pool.QueryRow(r.Context(), `SELECT sha256 FROM media_objects WHERE id=$1`, mediaID).Scan(&sha)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	_, _ = tx.Exec(r.Context(), `UPDATE asset_versions SET status='candidate' WHERE asset_id=$1 AND status='selected'`, assetID)
	_, _ = tx.Exec(r.Context(), `UPDATE asset_versions SET status='selected' WHERE id=$1`, verID)
	if op == "sheet" {
		_, _ = tx.Exec(r.Context(), `UPDATE assets SET sheet_media_id=$1, updated_at=NOW() WHERE id=$2`, mediaID, assetID)
	} else {
		_, _ = tx.Exec(r.Context(), `
			UPDATE assets SET image_media_id=$1, fingerprint_sha256=$2,
			       status=CASE WHEN status='planned' THEN 'generated' ELSE status END, updated_at=NOW()
			WHERE id=$3
		`, mediaID, sha, assetID)
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Events.Publish(r.Context(), projectID, "asset.updated", assetID.String(), map[string]any{"versionNo": verNo})
	writeJSON(w, http.StatusOK, map[string]any{"selected": true, "versionNo": verNo, "mediaId": mediaID})
}

// ----- Sub-Shot Split & First/Last Frame Generation -----

func (s *Server) handleCreateSubshot(w http.ResponseWriter, r *http.Request) {
	parentID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		Suffix      string `json:"suffix"`      // e.g. "W" -> EP001/Clip00004W
		GenMode     string `json:"genMode"`     // flf | i2v | r2v
		DurationSec int    `json:"durationSec"` // default 5
		SourceStory string `json:"sourceStory"`
		PromptText  string `json:"promptText"`
	}
	_ = decodeJSON(r, &body)

	var projectID, epID uuid.UUID
	var parentCode, parentStory, parentPrompt string
	var parentOrd, parentDur int
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, episode_id, code, sort_order, duration_sec, source_story, prompt_text
		FROM clips WHERE id=$1
	`, parentID).Scan(&projectID, &epID, &parentCode, &parentOrd, &parentDur, &parentStory, &parentPrompt); err != nil {
		writeErr(w, http.StatusNotFound, "母片段不存在")
		return
	}
	suffix := strings.TrimSpace(body.Suffix)
	if suffix == "" {
		suffix = "W"
	}
	code := parentCode + suffix
	mode := body.GenMode
	if mode != "r2v" && mode != "i2v" && mode != "flf" {
		mode = "flf"
	}
	dur := body.DurationSec
	if dur < 4 || dur > 15 {
		dur = 5
	}
	story := body.SourceStory
	if strings.TrimSpace(story) == "" {
		story = parentStory + "（子镜头）"
	}
	prompt := body.PromptText
	if strings.TrimSpace(prompt) == "" {
		prompt = parentPrompt
	}

	var newID uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO clips (
			project_id, episode_id, code, sort_order, duration_sec, source_story,
			prompt_text, gen_mode, parent_clip_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id
	`, projectID, epID, code, parentOrd, dur, story, prompt, mode, parentID).Scan(&newID)
	if err != nil {
		writeErr(w, http.StatusConflict, "创建子镜头失败（可能编号重复）: "+err.Error())
		return
	}
	// Copy parent's bound assets for convenience
	_, _ = s.Pool.Exec(r.Context(), `
		INSERT INTO clip_assets (clip_id, asset_id, role, sort_order)
		SELECT $1, asset_id, role, sort_order FROM clip_assets WHERE clip_id = $2
		ON CONFLICT DO NOTHING
	`, newID, parentID)

	s.logAudit(r.Context(), projectID, r, "导演", "storyboard", "clip.subshot", code, "从 "+parentCode+" 拆出子镜头", nil)
	s.Events.Publish(r.Context(), projectID, "clip.updated", newID.String(), nil)
	writeJSON(w, http.StatusCreated, map[string]any{"id": newID, "code": code, "genMode": mode})
}

func (s *Server) handleGenerateClipFrame(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		Slot        string      `json:"slot"` // first_frame | last_frame
		Prompt      string      `json:"prompt"`
		Size        string      `json:"size"`
		BaseMediaID *uuid.UUID  `json:"baseMediaId"`
		RefMediaIDs []uuid.UUID `json:"refMediaIds"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Slot != "first_frame" && body.Slot != "last_frame" {
		body.Slot = "first_frame"
	}
	if strings.TrimSpace(body.Prompt) == "" {
		writeErr(w, http.StatusBadRequest, "首/尾帧生图提示词不能为空")
		return
	}

	var projectID uuid.UUID
	var code string
	var firstFrameID *uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, first_frame_media_id FROM clips WHERE id=$1`, clipID).
		Scan(&projectID, &code, &firstFrameID); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	// When generating last_frame for FL2VA, default base image to first_frame if none provided!
	if body.Slot == "last_frame" && body.BaseMediaID == nil && firstFrameID != nil {
		body.BaseMediaID = firstFrameID
	}

	var imgProviderID *uuid.UUID
	var defaultImgModel string
	_ = s.Pool.QueryRow(r.Context(), `SELECT image_provider_id, image_model FROM projects WHERE id=$1`, projectID).Scan(&imgProviderID, &defaultImgModel)
	prof, err := s.Providers.Resolve(r.Context(), "image", imgProviderID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var batchID uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM budget_batches WHERE project_id=$1 AND kind='image' ORDER BY created_at LIMIT 1`, projectID).Scan(&batchID); err != nil {
		writeErr(w, http.StatusConflict, "请先为作品创建生图预算批次")
		return
	}

	uid, _ := currentActor(r)
	taskID := uuid.New()
	idemp := "frame-" + taskID.String()
	reqJSON, _ := json.Marshal(body)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	_, err = tx.Exec(r.Context(), `
		INSERT INTO generation_tasks (
			id, project_id, budget_batch_id, provider_profile_id, task_type,
			target_type, target_id, target_code, idempotency_key, provider_driver,
			model, request_json, status, estimate_images, billing_status, created_by
		) VALUES ($1,$2,$3,$4,'image_gen','clip',$5,$6,$7,$8,$9,$10,'queued',1,'reserved',$11)
	`, taskID, projectID, batchID, prof.ID, clipID, code+" "+body.Slot, idemp, prof.Driver, defaultImgModel, reqJSON, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := billing.ReserveInTx(r.Context(), tx, billing.ReserveRequest{
		ProjectID: projectID, BudgetBatchID: batchID, TaskID: taskID,
		OperationID: "charge:" + taskID.String(), ProviderDriver: prof.Driver,
		Kind: "image", EstimateImages: 1,
	}); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	inserted, err := s.River.InsertTx(r.Context(), tx, jobs.ImageGenArgs{
		TaskID:          taskID,
		ProjectID:       projectID,
		TargetClipID:    &clipID,
		TargetFrameSlot: body.Slot,
		Operation:       "edit",
		PromptOverride:  body.Prompt,
		SizeOverride:    body.Size,
		BaseMediaID:     body.BaseMediaID,
		RefMediaIDs:     body.RefMediaIDs,
	}, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = tx.Exec(r.Context(), `UPDATE generation_tasks SET river_job_id=$1 WHERE id=$2`, inserted.Job.ID, taskID)
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": "queued"})
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued", "slot": body.Slot})
}

// ----- Multi-Take Import, Selection, Rejection, Upstream GPU Cancellation & Recheck -----

func (s *Server) handleImportClipTake(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		MediaID        uuid.UUID       `json:"mediaId"`
		SheetMediaID   *uuid.UUID      `json:"sheetMediaId"`
		EndingFrameID  *uuid.UUID      `json:"endingFrameId"`
		RunTag         string          `json:"runTag"`
		GenMode        string          `json:"genMode"`
		Resolution     string          `json:"resolution"`
		DurationSec    int             `json:"durationSec"`
		Seed           int64           `json:"seed"`
		Steps          int             `json:"steps"`
		UseLora        *bool           `json:"useLora"`
		GenSeconds     *float64        `json:"genSeconds"`
		ProviderDriver string          `json:"providerDriver"`
		ProviderTaskID string          `json:"providerTaskId"`
		PromptSnapshot string          `json:"promptSnapshot"`
		RefSnapshot    json.RawMessage `json:"refSnapshot"`
		CheckJSON      json.RawMessage `json:"checkJson"`
		AutoPass       *bool           `json:"autoPass"`
		Note           string          `json:"note"`
		Select         *bool           `json:"select"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.MediaID == uuid.Nil {
		writeErr(w, http.StatusBadRequest, "mediaId 不能为空")
		return
	}

	var projectID uuid.UUID
	var code, clipGenMode, clipPrompt string
	var clipDur int
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, code, duration_sec, gen_mode, prompt_text
		FROM clips WHERE id=$1
	`, clipID).Scan(&projectID, &code, &clipDur, &clipGenMode, &clipPrompt); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}

	var sha string
	if err := s.Pool.QueryRow(r.Context(), `SELECT sha256 FROM media_objects WHERE id=$1`, body.MediaID).Scan(&sha); err != nil {
		writeErr(w, http.StatusBadRequest, "mediaId 对应的视频媒体不存在")
		return
	}

	genMode := strings.ToLower(strings.TrimSpace(body.GenMode))
	if genMode != "r2v" && genMode != "i2v" && genMode != "flf" {
		genMode = clipGenMode
	}
	if genMode != "r2v" && genMode != "i2v" && genMode != "flf" {
		genMode = "r2v"
	}
	res := strings.TrimSpace(body.Resolution)
	if res == "" {
		res = "720P"
	}
	dur := body.DurationSec
	if dur <= 0 {
		dur = clipDur
	}
	steps := body.Steps
	if steps <= 0 {
		steps = 4
	}
	useLora := true
	if body.UseLora != nil {
		useLora = *body.UseLora
	}
	driver := strings.TrimSpace(body.ProviderDriver)
	if driver == "" {
		driver = "comfyui"
	}
	runTag := strings.TrimSpace(body.RunTag)
	if runTag == "" {
		runTag = time.Now().Format("20060102")
	}
	promptSnap := body.PromptSnapshot
	if strings.TrimSpace(promptSnap) == "" {
		promptSnap = clipPrompt
	}
	refSnap := body.RefSnapshot
	if len(refSnap) == 0 || string(refSnap) == "null" {
		refSnap = json.RawMessage("[]")
	}
	checkRaw := body.CheckJSON
	if len(checkRaw) == 0 || string(checkRaw) == "null" {
		checkRaw = json.RawMessage("{}")
	}
	shouldSelect := true
	if body.Select != nil {
		shouldSelect = *body.Select
	}
	uid, _ := currentActor(r)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	var maxAttempt int
	_ = tx.QueryRow(r.Context(), `SELECT COALESCE(MAX(attempt_no), 0) FROM clip_takes WHERE clip_id=$1`, clipID).Scan(&maxAttempt)
	attemptNo := maxAttempt + 1

	takeStatus := "done"
	if shouldSelect {
		takeStatus = "selected"
		_, _ = tx.Exec(r.Context(), `UPDATE clip_takes SET status='done', updated_at=NOW() WHERE clip_id=$1 AND status='selected'`, clipID)
	}

	var takeID uuid.UUID
	err = tx.QueryRow(r.Context(), `
		INSERT INTO clip_takes (
			project_id, clip_id, attempt_no, run_tag, gen_mode, seed, steps, use_lora,
			resolution, duration_sec, prompt_snapshot, ref_snapshot, media_id, ending_frame_id,
			sheet_media_id, check_json, auto_pass, status, gen_seconds, provider_driver,
			provider_task_id, note, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
		RETURNING id
	`, projectID, clipID, attemptNo, runTag, genMode, body.Seed, steps, useLora,
		res, dur, promptSnap, refSnap, body.MediaID, body.EndingFrameID,
		body.SheetMediaID, checkRaw, body.AutoPass, takeStatus, body.GenSeconds, driver,
		body.ProviderTaskID, body.Note, uid).Scan(&takeID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "写入 Take 失败: "+err.Error())
		return
	}

	if shouldSelect {
		_, err = tx.Exec(r.Context(), `
			UPDATE clips SET
				selected_take_id = $1,
				final_media_id = $2,
				final_ending_frame_id = COALESCE($3, final_ending_frame_id),
				fingerprint_sha256 = $4,
				final_status = CASE WHEN final_status IN ('planned', 'failed') THEN 'generated' ELSE final_status END,
				updated_at = NOW()
			WHERE id = $5
		`, takeID, body.MediaID, body.EndingFrameID, sha, clipID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "更新片段定稿引用失败: "+err.Error())
			return
		}

		shortCode := code
		if idx := strings.LastIndex(code, "/"); idx >= 0 {
			shortCode = code[idx+1:]
		}
		payload := map[string]any{
			"mediaId":   body.MediaID,
			"takeId":    takeID,
			"attemptNo": attemptNo,
			"runTag":    runTag,
			"genMode":   genMode,
			"autoPass":  body.AutoPass,
			"check":     checkRaw,
			"sha256":    sha,
		}
		if body.EndingFrameID != nil {
			payload["tailFrameId"] = *body.EndingFrameID
		}
		if body.SheetMediaID != nil {
			payload["sheetMediaId"] = *body.SheetMediaID
		}
		payloadRaw, _ := json.Marshal(payload)
		fp := review.Digest(map[string]any{"clip": code, "take": takeID, "sha": sha})
		summary := fmt.Sprintf("模式 %s · 导入外部 Take a%d（批次 %s）", strings.ToUpper(genMode), attemptNo, runTag)
		if strings.TrimSpace(body.Note) != "" {
			summary = body.Note
		}
		_, err = tx.Exec(r.Context(), `
			INSERT INTO review_items (
				project_id, review_key, stage, kind, subject_type, subject_id, subject_code,
				title, summary, payload_json, depends_on, fingerprint_sha256, status, submitted_by
			) VALUES ($1,$2,$3,'video','clip',$4,$5,$6,$7,$8,'[]'::jsonb,$9,'pending',$10)
			ON CONFLICT (project_id, review_key) DO UPDATE SET
				title = EXCLUDED.title,
				summary = EXCLUDED.summary,
				payload_json = EXCLUDED.payload_json,
				fingerprint_sha256 = EXCLUDED.fingerprint_sha256,
				status = CASE WHEN review_items.fingerprint_sha256 <> EXCLUDED.fingerprint_sha256 THEN 'pending' ELSE review_items.status END,
				updated_at = NOW()
		`, projectID, "video:"+code, review.StageForKind("video"), clipID, code,
			fmt.Sprintf("视频片段审片 · %s (a%d)", shortCode, attemptNo),
			summary, payloadRaw, fp, uid)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "写入导演审核项失败: "+err.Error())
			return
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.logAudit(r.Context(), projectID, r, "摄影", "clips", "take.imported", fmt.Sprintf("%s-a%d", code, attemptNo),
		fmt.Sprintf("导入外部视频 Take (%s/%s, run=%s)", genMode, res, runTag), map[string]any{"takeId": takeID, "mediaId": body.MediaID})
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), map[string]any{"selectedTakeId": takeID, "mediaId": body.MediaID})
	if shouldSelect {
		s.Events.Publish(r.Context(), projectID, "review.updated", "video:"+code, map[string]any{"kind": "video", "subjectCode": code})
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"takeId":        takeID,
		"attemptNo":     attemptNo,
		"selected":      shouldSelect,
		"mediaId":       body.MediaID,
		"sheetMediaId":  body.SheetMediaID,
		"endingFrameId": body.EndingFrameID,
	})
}

func (s *Server) handleSelectClipTake(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	takeID, err := parseUUID(r.PathValue("takeId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid take id")
		return
	}
	var projectID uuid.UUID
	var mediaID, endFrameID *uuid.UUID
	var attemptNo int
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, media_id, ending_frame_id, attempt_no
		FROM clip_takes WHERE id=$1 AND clip_id=$2
	`, takeID, clipID).Scan(&projectID, &mediaID, &endFrameID, &attemptNo); err != nil {
		writeErr(w, http.StatusNotFound, "抽卡 Take 不存在")
		return
	}
	if mediaID == nil {
		writeErr(w, http.StatusConflict, "该 Take 尚未产出视频文件，不能选定")
		return
	}
	var sha string
	_ = s.Pool.QueryRow(r.Context(), `SELECT sha256 FROM media_objects WHERE id=$1`, *mediaID).Scan(&sha)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	_, _ = tx.Exec(r.Context(), `UPDATE clip_takes SET status='done', updated_at=NOW() WHERE clip_id=$1 AND status='selected'`, clipID)
	_, _ = tx.Exec(r.Context(), `UPDATE clip_takes SET status='selected', updated_at=NOW() WHERE id=$1`, takeID)
	_, _ = tx.Exec(r.Context(), `
		UPDATE clips SET selected_take_id=$1, final_media_id=$2, final_ending_frame_id=$3,
		       fingerprint_sha256=$4, final_status=CASE WHEN final_status='planned' THEN 'generated' ELSE final_status END,
		       updated_at=NOW()
		WHERE id=$5
	`, takeID, mediaID, endFrameID, sha, clipID)
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "总导演", "clips", "take.selected", fmt.Sprintf("a%d", attemptNo), "选定为当前采用版", map[string]any{"takeId": takeID})
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), map[string]any{"selectedTakeId": takeID})
	writeJSON(w, http.StatusOK, map[string]any{"selected": true, "takeId": takeID, "attemptNo": attemptNo})
}

func (s *Server) handleRejectClipTake(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	takeID, err := parseUUID(r.PathValue("takeId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid take id")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = decodeJSON(r, &body)
	var projectID uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `
		UPDATE clip_takes SET status='rejected', note=COALESCE(NULLIF($1,''), note), updated_at=NOW()
		WHERE id=$2 AND clip_id=$3 RETURNING project_id
	`, body.Note, takeID, clipID).Scan(&projectID); err != nil {
		writeErr(w, http.StatusNotFound, "Take 不存在")
		return
	}
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), map[string]any{"takeId": takeID})
	writeJSON(w, http.StatusOK, map[string]any{"rejected": true})
}

// handleCancelClipTake cancels a queued or running take — actively calling ComfyUI /queue delete or /interrupt!
func (s *Server) handleCancelClipTake(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	takeID, err := parseUUID(r.PathValue("takeId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid take id")
		return
	}
	var projectID uuid.UUID
	var taskID *uuid.UUID
	var status, driver, providerTaskID string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, task_id, status, provider_driver, provider_task_id
		FROM clip_takes WHERE id=$1 AND clip_id=$2
	`, takeID, clipID).Scan(&projectID, &taskID, &status, &driver, &providerTaskID); err != nil {
		writeErr(w, http.StatusNotFound, "Take 不存在")
		return
	}
	if status != "queued" && status != "running" {
		writeErr(w, http.StatusConflict, "仅排队中或运行中的 Take 可撤单")
		return
	}

	remoteAction := "local_only"
	if providerTaskID != "" && driver == "comfyui" {
		var vidProviderID *uuid.UUID
		_ = s.Pool.QueryRow(r.Context(), `SELECT video_provider_id FROM projects WHERE id=$1`, projectID).Scan(&vidProviderID)
		if prof, err := s.Providers.Resolve(r.Context(), "video", vidProviderID); err == nil {
			if act, err := providers.NewVideoClient(prof).Cancel(r.Context(), providerTaskID); err == nil {
				remoteAction = act
			} else {
				remoteAction = "remote_cancel_error: " + err.Error()
			}
		}
	}

	_, _ = s.Pool.Exec(r.Context(), `UPDATE clip_takes SET status='cancelled', error_message='已手动撤单 (' || $1 || ')', updated_at=NOW() WHERE id=$2`, remoteAction, takeID)
	if taskID != nil {
		_, _ = s.Pool.Exec(r.Context(), `UPDATE generation_tasks SET status='cancelled', completed_at=NOW(), updated_at=NOW() WHERE id=$1`, *taskID)
		if status == "queued" || driver == "comfyui" {
			_ = billing.Refund(r.Context(), s.Pool, *taskID, "take cancelled: "+remoteAction)
		}
	}
	s.logAudit(r.Context(), projectID, r, "导演", "clips", "take.cancelled", takeID.String(), "撤单结果："+remoteAction, nil)
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), map[string]any{"takeId": takeID, "cancelled": true})
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true, "remoteAction": remoteAction})
}

func (s *Server) handleRecheckClipTake(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	takeID, err := parseUUID(r.PathValue("takeId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid take id")
		return
	}
	var projectID uuid.UUID
	var mediaID *uuid.UUID
	var dur int
	var genMode string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, media_id, duration_sec, gen_mode
		FROM clip_takes WHERE id=$1 AND clip_id=$2
	`, takeID, clipID).Scan(&projectID, &mediaID, &dur, &genMode); err != nil || mediaID == nil {
		writeErr(w, http.StatusNotFound, "Take 或视频文件不存在")
		return
	}
	var objKey string
	if err := s.Pool.QueryRow(r.Context(), `SELECT object_key FROM media_objects WHERE id=$1`, *mediaID).Scan(&objKey); err != nil {
		writeErr(w, http.StatusNotFound, "视频对象不存在")
		return
	}
	res, err := s.Storage.Get(r.Context(), objKey, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	vidBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()

	tmpDir, _ := os.MkdirTemp("", "nex-recheck-*")
	defer os.RemoveAll(tmpDir)
	mp4Path := filepath.Join(tmpDir, "take.mp4")
	sheetPath := filepath.Join(tmpDir, "sheet.jpg")
	_ = os.WriteFile(mp4Path, vidBytes, 0o644)

	var firstFramePath string
	if genMode == "i2v" || genMode == "flf" {
		var ffID *uuid.UUID
		if s.Pool.QueryRow(r.Context(), `SELECT first_frame_media_id FROM clips WHERE id=$1`, clipID).Scan(&ffID) == nil && ffID != nil {
			var ffKey string
			if s.Pool.QueryRow(r.Context(), `SELECT object_key FROM media_objects WHERE id=$1`, *ffID).Scan(&ffKey) == nil {
				if fr, err := s.Storage.Get(r.Context(), ffKey, ""); err == nil {
					fb, _ := io.ReadAll(fr.Body)
					fr.Body.Close()
					firstFramePath = filepath.Join(tmpDir, "ff.png")
					_ = os.WriteFile(firstFramePath, fb, 0o644)
				}
			}
		}
	}

	rep, err := s.Media.SelfCheckVideo(r.Context(), mp4Path, float64(dur), 0, 0, firstFramePath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "自检失败: "+err.Error())
		return
	}
	var sheetMediaID *uuid.UUID
	if times, sp, err := s.Media.GenerateReviewSheet(r.Context(), mp4Path, sheetPath, 480); err == nil {
		rep.SheetTimes = times
		if sb, err := os.ReadFile(sheetPath); err == nil {
			key := fmt.Sprintf("projects/%s/sheets/%s_recheck.jpg", projectID, takeID)
			if put, err := s.Storage.Put(r.Context(), key, bytes.NewReader(sb), int64(len(sb)), "image/jpeg"); err == nil {
				var sid uuid.UUID
				var wPtr, hPtr *int
				if sp != nil && sp.Width > 0 {
					ww, hh := sp.Width, sp.Height
					wPtr, hPtr = &ww, &hh
				}
				if s.Pool.QueryRow(r.Context(), `
					INSERT INTO media_objects (project_id, storage_driver, object_key, filename, mime_type, size_bytes, sha256, width, height, created_by)
					VALUES ($1,$2,$3,$4,'image/jpeg',$5,$6,$7,$8,'system') RETURNING id
				`, projectID, s.Storage.Driver(), put.ObjectKey, takeID.String()+"_sheet.jpg", put.SizeBytes, put.SHA256, wPtr, hPtr).Scan(&sid) == nil {
					sheetMediaID = &sid
				}
			}
		}
	}
	checkRaw, _ := json.Marshal(rep)
	_, _ = s.Pool.Exec(r.Context(), `
		UPDATE clip_takes SET check_json=$1, auto_pass=$2, sheet_media_id=COALESCE($3, sheet_media_id), updated_at=NOW()
		WHERE id=$4
	`, checkRaw, rep.AutoPass, sheetMediaID, takeID)
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), map[string]any{"takeId": takeID})
	writeJSON(w, http.StatusOK, map[string]any{"check": rep, "sheetMediaId": sheetMediaID})
}

// ----- Hand-Editing Export Bundle (ZIP for Jianying / Premiere / DaVinci) -----

func (s *Server) handleExportEpisodeBundle(w http.ResponseWriter, r *http.Request) {
	epID, err := parseUUID(r.PathValue("epId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid episode id")
		return
	}
	var projectID uuid.UUID
	var epCode, epTitle, projTitle, ratio, res string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT e.project_id, e.code, e.title, p.title, p.ratio, p.video_resolution
		FROM episodes e JOIN projects p ON p.id = e.project_id
		WHERE e.id = $1
	`, epID).Scan(&projectID, &epCode, &epTitle, &projTitle, &ratio, &res); err != nil {
		writeErr(w, http.StatusNotFound, "剧集不存在")
		return
	}

	rows, err := s.Pool.Query(r.Context(), `
		SELECT c.id, c.code, c.duration_sec, c.gen_mode, c.source_story, c.prompt_text,
		       COALESCE(t.media_id, c.final_media_id, c.draft_media_id) AS media_id,
		       COALESCE(t.attempt_no, 0), COALESCE(t.seed, 0), COALESCE(t.run_tag, ''),
		       COALESCE(m.object_key, ''), COALESCE(m.duration_sec, 0)
		FROM clips c
		LEFT JOIN clip_takes t ON t.id = c.selected_take_id
		LEFT JOIN media_objects m ON m.id = COALESCE(t.media_id, c.final_media_id, c.draft_media_id)
		WHERE c.episode_id = $1
		ORDER BY c.sort_order, c.code
	`, epID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	type clipExport struct {
		Order       int     `json:"order"`
		Code        string  `json:"code"`
		File        string  `json:"file"`
		PlanSec     int     `json:"planDurationSec"`
		ActualSec   float64 `json:"actualDurationSec"`
		GenMode     string  `json:"genMode"`
		AttemptNo   int     `json:"attemptNo"`
		Seed        int64   `json:"seed"`
		RunTag      string  `json:"runTag"`
		SourceStory string  `json:"sourceStory"`
		Prompt      string  `json:"prompt"`
		objectKey   string
	}
	var entries []clipExport
	order := 0
	for rows.Next() {
		var cid uuid.UUID
		var mid *uuid.UUID
		var e clipExport
		if rows.Scan(&cid, &e.Code, &e.PlanSec, &e.GenMode, &e.SourceStory, &e.Prompt,
			&mid, &e.AttemptNo, &e.Seed, &e.RunTag, &e.objectKey, &e.ActualSec) == nil {
			order++
			e.Order = order
			safe := strings.ReplaceAll(e.Code, "/", "_")
			if e.AttemptNo > 0 {
				e.File = fmt.Sprintf("clips/%02d_%s_a%d.mp4", order, safe, e.AttemptNo)
			} else {
				e.File = fmt.Sprintf("clips/%02d_%s.mp4", order, safe)
			}
			entries = append(entries, e)
		}
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	var md strings.Builder
	fmt.Fprintf(&md, "# %s · %s (%s) 选片剪辑素材包\n\n", projTitle, epCode, epTitle)
	fmt.Fprintf(&md, "- 画幅 / 分辨率：%s · %s\n- 导出时间：%s\n\n", ratio, res, time.Now().Format("2006-01-02 15:04:05"))
	md.WriteString("| 序号 | 片段 | 文件名 | 计划时长 | 实测时长 | 模式 | 选定 Take | 桥段说明 |\n")
	md.WriteString("|---|---|---|---|---|---|---|---|\n")

	exportedCount := 0
	for _, e := range entries {
		takeLbl := "-"
		if e.AttemptNo > 0 {
			takeLbl = fmt.Sprintf("a%d (seed=%d)", e.AttemptNo, e.Seed)
		}
		fileStatus := e.File
		if e.objectKey != "" {
			if obj, err := s.Storage.Get(r.Context(), e.objectKey, ""); err == nil {
				if fw, err := zw.Create(e.File); err == nil {
					_, _ = io.Copy(fw, obj.Body)
					exportedCount++
				}
				obj.Body.Close()
			} else {
				fileStatus = "(读取失败)"
			}
		} else {
			fileStatus = "(尚未生成视频)"
		}
		fmt.Fprintf(&md, "| %02d | %s | `%s` | %ds | %.2fs | %s | %s | %s |\n",
			e.Order, e.Code, fileStatus, e.PlanSec, e.ActualSec, e.GenMode, takeLbl, strings.ReplaceAll(e.SourceStory, "\n", " "))
	}

	if mw, err := zw.Create("manifest.json"); err == nil {
		raw, _ := json.MarshalIndent(map[string]any{
			"project": projTitle, "episode": epCode, "title": epTitle,
			"ratio": ratio, "resolution": res, "exportedAt": time.Now(),
			"exportedVideos": exportedCount, "clips": entries,
		}, "", "  ")
		_, _ = mw.Write(raw)
	}
	if nw, err := zw.Create("timeline_notes.md"); err == nil {
		_, _ = nw.Write([]byte(md.String()))
	}
	_ = zw.Close()

	filename := fmt.Sprintf("%s_%s_clips.zip", strings.ReplaceAll(epCode, "/", "_"), time.Now().Format("20060102_1504"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// ----- Living Lessons / Pitfalls Knowledge Base CRUD -----

func (s *Server) handleListLessons(w http.ResponseWriter, r *http.Request) {
	cat := strings.TrimSpace(r.URL.Query().Get("category"))
	st := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, code, category, symptom, cause, remedy, evidence, status, hit_count, source_project_id, enabled, created_by, updated_at
		FROM lessons
		WHERE ($1 = '' OR category = $1) AND ($2 = '' OR status = $2)
		ORDER BY CASE status WHEN 'rule' THEN 0 WHEN 'confirmed' THEN 1 WHEN 'observed' THEN 2 WHEN 'pending_verify' THEN 3 ELSE 4 END,
		         hit_count DESC, code ASC
	`, cat, st)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var code, category, symptom, cause, remedy, evidence, status, createdBy string
		var hitCount int
		var srcPID *uuid.UUID
		var enabled bool
		var updatedAt time.Time
		if rows.Scan(&id, &code, &category, &symptom, &cause, &remedy, &evidence, &status, &hitCount, &srcPID, &enabled, &createdBy, &updatedAt) == nil {
			items = append(items, map[string]any{
				"id": id, "code": code, "category": category, "symptom": symptom,
				"cause": cause, "remedy": remedy, "evidence": evidence,
				"status": status, "hitCount": hitCount, "sourceProjectId": srcPID,
				"enabled": enabled, "createdBy": createdBy, "updatedAt": updatedAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateLesson(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code            string     `json:"code"`
		Category        string     `json:"category"`
		Symptom         string     `json:"symptom"`
		Cause           string     `json:"cause"`
		Remedy          string     `json:"remedy"`
		Evidence        string     `json:"evidence"`
		Status          string     `json:"status"`
		HitCount        int        `json:"hitCount"`
		SourceProjectID *uuid.UUID `json:"sourceProjectId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Symptom) == "" || strings.TrimSpace(body.Remedy) == "" {
		writeErr(w, http.StatusBadRequest, "问题现象与规避方案不能为空")
		return
	}
	if body.Category == "" {
		body.Category = "video"
	}
	if body.Status == "" {
		body.Status = "observed"
	}
	if body.HitCount <= 0 {
		body.HitCount = 1
	}
	code := strings.TrimSpace(body.Code)
	if code == "" {
		var cnt int
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM lessons`).Scan(&cnt)
		code = fmt.Sprintf("L%03d", cnt+1)
	}
	uid, _ := currentActor(r)
	var id uuid.UUID
	err := s.Pool.QueryRow(r.Context(), `
		INSERT INTO lessons (code, category, symptom, cause, remedy, evidence, status, hit_count, source_project_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id
	`, code, body.Category, strings.TrimSpace(body.Symptom), strings.TrimSpace(body.Cause),
		strings.TrimSpace(body.Remedy), strings.TrimSpace(body.Evidence), body.Status, body.HitCount, body.SourceProjectID, uid).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "code": code})
}

func (s *Server) handleUpdateLesson(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("lessonId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid lesson id")
		return
	}
	var body struct {
		Category *string `json:"category"`
		Symptom  *string `json:"symptom"`
		Cause    *string `json:"cause"`
		Remedy   *string `json:"remedy"`
		Evidence *string `json:"evidence"`
		Status   *string `json:"status"`
		HitCount *int    `json:"hitCount"`
		Enabled  *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = s.Pool.Exec(r.Context(), `
		UPDATE lessons SET
			category = COALESCE($1, category),
			symptom = COALESCE($2, symptom),
			cause = COALESCE($3, cause),
			remedy = COALESCE($4, remedy),
			evidence = COALESCE($5, evidence),
			status = COALESCE($6, status),
			hit_count = COALESCE($7, hit_count),
			enabled = COALESCE($8, enabled),
			updated_at = NOW()
		WHERE id = $9
	`, body.Category, body.Symptom, body.Cause, body.Remedy, body.Evidence, body.Status, body.HitCount, body.Enabled, id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleDeleteLesson(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("lessonId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid lesson id")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM lessons WHERE id=$1`, id)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
