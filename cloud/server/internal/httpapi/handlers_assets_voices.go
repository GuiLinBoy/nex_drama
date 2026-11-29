package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"nex_drama/server/internal/domain/billing"
	"nex_drama/server/internal/domain/voice"
	"nex_drama/server/internal/jobs"
)

func (s *Server) queryDocuments(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, doc_type, title, content_text, sha256, sort_order, updated_at
		FROM source_documents WHERE project_id = $1 ORDER BY doc_type, sort_order, created_at
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var dtype, title, txt, sha string
		var sortOrder int
		var updatedAt time.Time
		if rows.Scan(&id, &dtype, &title, &txt, &sha, &sortOrder, &updatedAt) == nil {
			out = append(out, map[string]any{
				"id": id, "docType": dtype, "title": title, "contentText": txt,
				"sha256": sha, "sortOrder": sortOrder, "updatedAt": updatedAt,
			})
		}
	}
	return out
}

func (s *Server) queryEpisodes(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, code, title, synopsis, target_duration_sec, sort_order, status, updated_at
		FROM episodes WHERE project_id = $1 ORDER BY sort_order, code
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var code, title, syn, st string
		var dur, ord int
		var updatedAt time.Time
		if rows.Scan(&id, &code, &title, &syn, &dur, &ord, &st, &updatedAt) == nil {
			out = append(out, map[string]any{
				"id": id, "code": code, "title": title, "synopsis": syn,
				"targetDurationSec": dur, "sortOrder": ord, "status": st, "updatedAt": updatedAt,
			})
		}
	}
	return out
}

func (s *Server) queryAssets(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT a.id, a.code, a.asset_type, a.name, a.parent_asset_id, a.relation,
		       a.detail_text, a.visual_summary, a.voice_desc, a.prompt_text, a.sheet_prompt_text,
		       a.image_media_id, a.sheet_media_id, a.reference_media_ids, a.status, a.fingerprint_sha256, a.updated_at,
		       mi.width, mi.height
		FROM assets a
		LEFT JOIN media_objects mi ON mi.id = a.image_media_id
		WHERE a.project_id = $1
		ORDER BY a.asset_type, a.code
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()

	// Preload non-clobbering asset version history
	versionsByAsset := map[uuid.UUID][]map[string]any{}
	if vRows, err := s.Pool.Query(ctx, `
		SELECT id, asset_id, version_no, label, operation, prompt_text, base_media_id, media_id,
		       provider_name, model_name, size_label, status, note, created_at
		FROM asset_versions WHERE project_id = $1
		ORDER BY version_no DESC
	`, projectID); err == nil {
		for vRows.Next() {
			var vid, aid, mid uuid.UUID
			var baseMid *uuid.UUID
			var vno int
			var lbl, op, pr, prov, mod, sz, st, note string
			var at time.Time
			if vRows.Scan(&vid, &aid, &vno, &lbl, &op, &pr, &baseMid, &mid, &prov, &mod, &sz, &st, &note, &at) == nil {
				versionsByAsset[aid] = append(versionsByAsset[aid], map[string]any{
					"id": vid, "versionNo": vno, "label": lbl, "operation": op,
					"promptText": pr, "baseMediaId": baseMid, "mediaId": mid,
					"imageUrl": "/api/v1/media/" + mid.String(),
					"providerName": prov, "modelName": mod, "sizeLabel": sz,
					"status": st, "note": note, "createdAt": at,
				})
			}
		}
		vRows.Close()
	}

	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var code, atype, name, rel, detail, vis, vdesc, prompt, sprompt, status, fp string
		var parentID, imgID, sheetID *uuid.UUID
		var refIDs json.RawMessage
		var w, h *int
		var updatedAt time.Time
		if rows.Scan(&id, &code, &atype, &name, &parentID, &rel, &detail, &vis, &vdesc, &prompt, &sprompt,
			&imgID, &sheetID, &refIDs, &status, &fp, &updatedAt, &w, &h) == nil {
			vers := versionsByAsset[id]
			if vers == nil {
				vers = []map[string]any{}
			}
			row := map[string]any{
				"id": id, "code": code, "assetType": atype, "name": name,
				"parentAssetId": parentID, "relation": rel, "detailText": detail,
				"visualSummary": vis, "voiceDesc": vdesc, "promptText": prompt,
				"sheetPromptText": sprompt, "imageMediaId": imgID, "sheetMediaId": sheetID,
				"referenceMediaIds": refIDs, "status": status, "fingerprint": fp,
				"width": w, "height": h, "updatedAt": updatedAt, "versions": vers,
			}
			if imgID != nil {
				row["imageUrl"] = "/api/v1/media/" + imgID.String()
			}
			if sheetID != nil {
				row["sheetUrl"] = "/api/v1/media/" + sheetID.String()
			}
			out = append(out, row)
		}
	}
	return out
}

func (s *Server) queryVoicesWithAudit(ctx context.Context, projectID uuid.UUID) ([]map[string]any, voice.AuditResult) {
	rows, err := s.Pool.Query(ctx, `
		SELECT v.id, v.character_code, v.display_name, v.source_clip_id, v.start_sec, v.end_sec,
		       v.sample_text, v.audio_media_id, v.forms, v.status, v.fingerprint_sha256, v.updated_at,
		       COALESCE(c.code, '')
		FROM voices v
		LEFT JOIN clips c ON c.id = v.source_clip_id
		WHERE v.project_id = $1
		ORDER BY v.character_code
	`, projectID)
	list := []map[string]any{}
	var vRecs []voice.VoiceRecord
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var charCode, disp, txt, status, fp, srcCode string
			var srcClipID, audID *uuid.UUID
			var st, ed float64
			var forms json.RawMessage
			var updatedAt time.Time
			if rows.Scan(&id, &charCode, &disp, &srcClipID, &st, &ed, &txt, &audID, &forms, &status, &fp, &updatedAt, &srcCode) == nil {
				item := map[string]any{
					"id": id, "characterCode": charCode, "displayName": disp,
					"sourceClipId": srcClipID, "sourceClipCode": srcCode,
					"startSec": st, "endSec": ed, "sampleText": txt,
					"audioMediaId": audID, "forms": forms, "status": status,
					"fingerprint": fp, "updatedAt": updatedAt,
				}
				if audID != nil {
					item["audioUrl"] = "/api/v1/media/" + audID.String()
				}
				list = append(list, item)
				aidStr := ""
				if audID != nil {
					aidStr = audID.String()
				}
				cidStr := ""
				if srcClipID != nil {
					cidStr = srcClipID.String()
				}
				vRecs = append(vRecs, voice.VoiceRecord{
					CharacterCode: charCode, SourceClipID: cidStr, AudioMediaID: aidStr, Status: status, DurationSec: ed - st,
				})
			}
		}
	}

	// Build inputs for first-speaking-clip voice closeout audit
	var aInfos []voice.AssetInfo
	if aRows, err := s.Pool.Query(ctx, `SELECT code, name FROM assets WHERE project_id=$1 AND asset_type='character'`, projectID); err == nil {
		for aRows.Next() {
			var ai voice.AssetInfo
			if aRows.Scan(&ai.Code, &ai.Name) == nil {
				aInfos = append(aInfos, ai)
			}
		}
		aRows.Close()
	}
	var audioMode string
	_ = s.Pool.QueryRow(ctx, `SELECT video_audio_mode FROM projects WHERE id=$1`, projectID).Scan(&audioMode)
	var cInfos []voice.ClipInfo
	if cRows, err := s.Pool.Query(ctx, `SELECT id, code, prompt_text, final_status, sort_order FROM clips WHERE project_id=$1`, projectID); err == nil {
		for cRows.Next() {
			var id uuid.UUID
			var ci voice.ClipInfo
			if cRows.Scan(&id, &ci.Code, &ci.PromptText, &ci.FinalStatus, &ci.SortOrder) == nil {
				ci.ID = id.String()
				ci.MuteAudio = audioMode == "mute"
				cInfos = append(cInfos, ci)
			}
		}
		cRows.Close()
	}

	return list, voice.AuditCloseout(cInfos, aInfos, vRecs)
}

func (s *Server) handleCreateAsset(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		Code            string     `json:"code"`
		AssetType       string     `json:"assetType"`
		Name            string     `json:"name"`
		ParentAssetID   *uuid.UUID `json:"parentAssetId"`
		Relation        string     `json:"relation"`
		DetailText      string     `json:"detailText"`
		VoiceDesc       string     `json:"voiceDesc"`
		PromptText      string     `json:"promptText"`
		SheetPromptText string     `json:"sheetPromptText"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, "资产名称不能为空")
		return
	}
	if body.AssetType == "" {
		body.AssetType = "character"
	}
	if strings.TrimSpace(body.Code) == "" {
		var count int
		_ = s.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM assets WHERE project_id=$1 AND asset_type=$2`, projectID, body.AssetType).Scan(&count)
		prefix := "C"
		suffix := "-A"
		if body.AssetType == "scene" {
			prefix, suffix = "S", ""
		} else if body.AssetType == "prop" {
			prefix, suffix = "P", ""
		}
		body.Code = fmt.Sprintf("%s%05d%s", prefix, count+1, suffix)
	}
	var id uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO assets (project_id, code, asset_type, name, parent_asset_id, relation, detail_text, voice_desc, prompt_text, sheet_prompt_text)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id
	`, projectID, body.Code, body.AssetType, strings.TrimSpace(body.Name), body.ParentAssetID,
		body.Relation, body.DetailText, body.VoiceDesc, body.PromptText, body.SheetPromptText).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "编剧", "design", "asset.created", body.Code, "新建资产 "+body.Name, nil)
	s.Events.Publish(r.Context(), projectID, "asset.updated", id.String(), nil)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "code": body.Code})
}

func (s *Server) handleUpdateAsset(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var body struct {
		Name              *string         `json:"name"`
		ParentAssetID     *uuid.UUID      `json:"parentAssetId"`
		Relation          *string         `json:"relation"`
		DetailText        *string         `json:"detailText"`
		VisualSummary     *string         `json:"visualSummary"`
		VoiceDesc         *string         `json:"voiceDesc"`
		PromptText        *string         `json:"promptText"`
		SheetPromptText   *string         `json:"sheetPromptText"`
		ImageMediaID      *uuid.UUID      `json:"imageMediaId"`
		SheetMediaID      *uuid.UUID      `json:"sheetMediaId"`
		ReferenceMediaIDs json.RawMessage `json:"referenceMediaIds"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	var projectID uuid.UUID
	var code, oldStatus string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, status FROM assets WHERE id=$1`, assetID).
		Scan(&projectID, &code, &oldStatus); err != nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}

	// Preserve MVP automatic downgrade rule:
	// Editing detail/visual_summary downgrades approved/generated -> planned; editing prompt/image downgrades approved -> generated.
	newStatus := oldStatus
	if body.DetailText != nil || body.VisualSummary != nil {
		if oldStatus == "approved" || oldStatus == "generated" {
			newStatus = "planned"
		}
	} else if (body.PromptText != nil || body.ImageMediaID != nil || body.SheetMediaID != nil) && oldStatus == "approved" {
		newStatus = "generated"
	}

	_, err = s.Pool.Exec(r.Context(), `
		UPDATE assets SET
			name = COALESCE($1, name),
			parent_asset_id = COALESCE($2, parent_asset_id),
			relation = COALESCE($3, relation),
			detail_text = COALESCE($4, detail_text),
			visual_summary = COALESCE($5, visual_summary),
			voice_desc = COALESCE($6, voice_desc),
			prompt_text = COALESCE($7, prompt_text),
			sheet_prompt_text = COALESCE($8, sheet_prompt_text),
			image_media_id = COALESCE($9, image_media_id),
			sheet_media_id = COALESCE($10, sheet_media_id),
			reference_media_ids = COALESCE($11, reference_media_ids),
			status = $12,
			updated_at = NOW()
		WHERE id = $13
	`, body.Name, body.ParentAssetID, body.Relation, body.DetailText, body.VisualSummary, body.VoiceDesc,
		body.PromptText, body.SheetPromptText, body.ImageMediaID, body.SheetMediaID,
		nilIfEmptyJSON(body.ReferenceMediaIDs), newStatus, assetID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ImageMediaID != nil && *body.ImageMediaID != uuid.Nil {
		// Record manual uploads into asset_versions so nothing is ever lost
		var maxVer int
		_ = s.Pool.QueryRow(r.Context(), `SELECT COALESCE(MAX(version_no), 0) FROM asset_versions WHERE asset_id=$1`, assetID).Scan(&maxVer)
		uid, _ := currentActor(r)
		_, _ = s.Pool.Exec(r.Context(), `UPDATE asset_versions SET status='candidate' WHERE asset_id=$1 AND status='selected'`, assetID)
		_, _ = s.Pool.Exec(r.Context(), `
			INSERT INTO asset_versions (project_id, asset_id, version_no, label, operation, media_id, status, created_by)
			VALUES ($1,$2,$3,$4,'upload',$5,'selected',$6)
		`, projectID, assetID, maxVer+1, fmt.Sprintf("v%d-上传", maxVer+1), *body.ImageMediaID, uid)
	}
	if newStatus != oldStatus {
		// Cascade review item invalidation
		_, _ = s.Pool.Exec(r.Context(), `UPDATE review_items SET status='stale', updated_at=NOW() WHERE subject_id=$1 AND status='approved'`, assetID)
		s.logAudit(r.Context(), projectID, r, "系统", "design", "asset.auto_downgrade", code, fmt.Sprintf("内容变更，状态自动从 %s 降级为 %s", oldStatus, newStatus), nil)
	}
	s.Events.Publish(r.Context(), projectID, "asset.updated", assetID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"updated": true, "status": newStatus})
}

func (s *Server) handleDeleteAsset(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var projectID uuid.UUID
	_ = s.Pool.QueryRow(r.Context(), `DELETE FROM assets WHERE id=$1 RETURNING project_id`, assetID).Scan(&projectID)
	if projectID != uuid.Nil {
		s.Events.Publish(r.Context(), projectID, "asset.updated", assetID.String(), nil)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSetAssetStatus(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var projectID uuid.UUID
	var code string
	var imgID *uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, image_media_id FROM assets WHERE id=$1`, assetID).
		Scan(&projectID, &code, &imgID); err != nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	if body.Status == "approved" && imgID == nil {
		writeErr(w, http.StatusConflict, "缺少参考图文件，不能标为已通过")
		return
	}
	_, err = s.Pool.Exec(r.Context(), `UPDATE assets SET status=$1, updated_at=NOW() WHERE id=$2`, body.Status, assetID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "总导演", "assets", "asset.status", code, "状态更新为 "+body.Status, nil)
	s.Events.Publish(r.Context(), projectID, "asset.updated", assetID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"status": body.Status})
}

func (s *Server) handleGenerateAssetImage(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var body struct {
		BudgetBatchID *uuid.UUID `json:"budgetBatchId"`
		IsSheet       bool       `json:"isSheet"`
		Model         string     `json:"model"`
	}
	_ = decodeJSON(r, &body)

	var projectID uuid.UUID
	var code, promptText, sheetPrompt string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, prompt_text, sheet_prompt_text FROM assets WHERE id=$1`, assetID).
		Scan(&projectID, &code, &promptText, &sheetPrompt); err != nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	if (!body.IsSheet && strings.TrimSpace(promptText) == "") || (body.IsSheet && strings.TrimSpace(sheetPrompt) == "" && strings.TrimSpace(promptText) == "") {
		writeErr(w, http.StatusBadRequest, "生图提示词为空，请先填写或 AI 生成提示词")
		return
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

	// Resolve budget batch (explicit or first image batch for project)
	var batchID uuid.UUID
	if body.BudgetBatchID != nil && *body.BudgetBatchID != uuid.Nil {
		batchID = *body.BudgetBatchID
	} else {
		err = s.Pool.QueryRow(r.Context(), `SELECT id FROM budget_batches WHERE project_id=$1 AND kind='image' ORDER BY created_at LIMIT 1`, projectID).Scan(&batchID)
		if err != nil {
			writeErr(w, http.StatusConflict, "请先为作品创建生图预算批次")
			return
		}
	}

	uid, _ := currentActor(r)
	taskID := uuid.New()
	idemp := "img-" + taskID.String()

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	// Single ACID transaction: insert task + reserve concurrency/budget + enqueue River job!
	_, err = tx.Exec(r.Context(), `
		INSERT INTO generation_tasks (
			id, project_id, budget_batch_id, provider_profile_id, task_type,
			target_type, target_id, target_code, idempotency_key, provider_driver,
			model, status, estimate_images, billing_status, created_by
		) VALUES ($1,$2,$3,$4,'image_gen','asset',$5,$6,$7,$8,$9,'queued',1,'reserved',$10)
	`, taskID, projectID, batchID, prof.ID, assetID, code, idemp, prof.Driver, model, uid)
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
		TaskID: taskID, ProjectID: projectID, AssetID: assetID, IsSheet: body.IsSheet,
	}, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "任务入队失败: "+err.Error())
		return
	}
	_, _ = tx.Exec(r.Context(), `UPDATE generation_tasks SET river_job_id=$1 WHERE id=$2`, inserted.Job.ID, taskID)

	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "美术", "assets", "image.queued", code, "提交生图任务（"+model+"）", map[string]any{"taskId": taskID})
	s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": "queued"})
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleAIPromptAsset(w http.ResponseWriter, r *http.Request) {
	assetID, err := parseUUID(r.PathValue("assetId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	var projectID uuid.UUID
	var code string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM assets WHERE id=$1`, assetID).Scan(&projectID, &code); err != nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "llm_prompt", "asset", assetID, code, jobs.LLMPromptArgs{
		ProjectID: projectID, TargetType: "asset", TargetID: assetID,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleVoiceAudit(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	voices, audit := s.queryVoicesWithAudit(r.Context(), projectID)
	writeJSON(w, http.StatusOK, map[string]any{"voices": voices, "audit": audit})
}

func (s *Server) handleCutVoiceTemplate(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		CharacterCode string   `json:"characterCode"`
		DisplayName   string   `json:"displayName"`
		SourceClipID  string   `json:"sourceClipId"`
		StartSec      float64  `json:"startSec"`
		EndSec        float64  `json:"endSec"`
		SampleText    string   `json:"sampleText"`
		Forms         []string `json:"forms"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	clipID, err := parseUUID(body.SourceClipID)
	if err != nil || body.EndSec <= body.StartSec || strings.TrimSpace(body.CharacterCode) == "" {
		writeErr(w, http.StatusBadRequest, "请填写有效角色编号、源视频片段及起止秒数")
		return
	}
	if body.EndSec-body.StartSec > 6.0 {
		writeErr(w, http.StatusBadRequest, "音色模板建议 3–5 秒（最长不超过 6 秒，避免开头乱语）")
		return
	}
	formsRaw, _ := json.Marshal(body.Forms)
	if len(body.Forms) == 0 {
		formsRaw = []byte("[]")
	}
	var voiceID uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO voices (project_id, character_code, display_name, source_clip_id, start_sec, end_sec, sample_text, forms, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'planned')
		ON CONFLICT (project_id, character_code) DO UPDATE SET
			display_name = EXCLUDED.display_name, source_clip_id = EXCLUDED.source_clip_id,
			start_sec = EXCLUDED.start_sec, end_sec = EXCLUDED.end_sec, sample_text = EXCLUDED.sample_text,
			forms = EXCLUDED.forms, status = 'planned', updated_at = NOW()
		RETURNING id
	`, projectID, body.CharacterCode, body.DisplayName, clipID, body.StartSec, body.EndSec, body.SampleText, formsRaw).Scan(&voiceID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "voice_cut", "voice", voiceID, body.CharacterCode, jobs.VoiceCutArgs{
		ProjectID: projectID, VoiceID: voiceID, SourceClipID: clipID,
		StartSec: body.StartSec, EndSec: body.EndSec, CharacterCode: body.CharacterCode,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"voiceId": voiceID, "taskId": taskID, "status": "queued"})
}

func (s *Server) handleSetVoiceStatus(w http.ResponseWriter, r *http.Request) {
	voiceID, err := parseUUID(r.PathValue("voiceId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid voice id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var projectID uuid.UUID
	var code string
	var audID *uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, character_code, audio_media_id FROM voices WHERE id=$1`, voiceID).
		Scan(&projectID, &code, &audID); err != nil {
		writeErr(w, http.StatusNotFound, "音色记录不存在")
		return
	}
	if body.Status == "approved" && audID == nil {
		writeErr(w, http.StatusConflict, "缺少音色音频文件，不能标为已通过")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE voices SET status=$1, updated_at=NOW() WHERE id=$2`, body.Status, voiceID)
	s.logAudit(r.Context(), projectID, r, "总导演", "voice_closeout", "voice.status", code, "音色状态更新为 "+body.Status, nil)
	s.Events.Publish(r.Context(), projectID, "asset.updated", voiceID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"status": body.Status})
}
