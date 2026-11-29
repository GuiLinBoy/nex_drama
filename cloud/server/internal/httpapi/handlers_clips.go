package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"nex_drama/server/internal/domain/billing"
	"nex_drama/server/internal/domain/preflight"
	"nex_drama/server/internal/jobs"
)

func (s *Server) queryClips(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT c.id, c.episode_id, e.code, c.code, c.sort_order, c.duration_sec, c.source_story,
		       c.continue_from_clip_id, c.continuity_reason, c.shots, c.narration, c.voice_anchor,
		       c.prompt_text, c.needs_draft, c.draft_media_id, c.draft_status, c.draft_ending_frame_id,
		       c.final_media_id, c.final_status, c.final_ending_frame_id, c.final_from_draft,
		       c.gen_mode, c.first_frame_media_id, c.last_frame_media_id, c.parent_clip_id,
		       c.selected_take_id, c.sampling_steps, c.use_lora,
		       c.fingerprint_sha256, c.updated_at
		FROM clips c
		JOIN episodes e ON e.id = c.episode_id
		WHERE c.project_id = $1
		ORDER BY e.sort_order, c.sort_order, c.code
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()

	// Preload clip_assets bindings
	bindings := map[uuid.UUID][]map[string]any{}
	if bRows, err := s.Pool.Query(ctx, `
		SELECT ca.clip_id, ca.asset_id, ca.role, a.code, a.name, a.asset_type, a.image_media_id
		FROM clip_assets ca
		JOIN assets a ON a.id = ca.asset_id
		WHERE a.project_id = $1
		ORDER BY ca.sort_order, a.code
	`, projectID); err == nil {
		for bRows.Next() {
			var cid, aid uuid.UUID
			var role, code, name, atype string
			var imgID *uuid.UUID
			if bRows.Scan(&cid, &aid, &role, &code, &name, &atype, &imgID) == nil {
				entry := map[string]any{"assetId": aid, "role": role, "code": code, "name": name, "assetType": atype}
				if imgID != nil {
					entry["imageMediaId"] = imgID
					entry["imageUrl"] = "/api/v1/media/" + imgID.String()
				}
				bindings[cid] = append(bindings[cid], entry)
			}
		}
		bRows.Close()
	}

	// Preload multi-take attempt gallery
	takesByClip := map[uuid.UUID][]map[string]any{}
	if tRows, err := s.Pool.Query(ctx, `
		SELECT id, clip_id, task_id, attempt_no, run_tag, gen_mode, seed, steps, use_lora,
		       resolution, duration_sec, media_id, ending_frame_id, sheet_media_id,
		       check_json, auto_pass, status, gen_seconds, provider_driver, provider_task_id,
		       error_message, note, created_at
		FROM clip_takes
		WHERE project_id = $1
		ORDER BY attempt_no DESC, created_at DESC
	`, projectID); err == nil {
		for tRows.Next() {
			var tid, cid uuid.UUID
			var taskID, mid, endID, sheetID *uuid.UUID
			var att, steps, dur int
			var seed int64
			var runTag, gMode, res, st, drv, pTaskID, errMsg, note string
			var useLora bool
			var autoPass *bool
			var genSec *float64
			var chk json.RawMessage
			var at time.Time
			if tRows.Scan(&tid, &cid, &taskID, &att, &runTag, &gMode, &seed, &steps, &useLora,
				&res, &dur, &mid, &endID, &sheetID, &chk, &autoPass, &st, &genSec, &drv, &pTaskID, &errMsg, &note, &at) == nil {
				row := map[string]any{
					"id": tid, "taskId": taskID, "attemptNo": att, "runTag": runTag,
					"genMode": gMode, "seed": seed, "steps": steps, "useLora": useLora,
					"resolution": res, "durationSec": dur, "check": chk, "autoPass": autoPass,
					"status": st, "genSeconds": genSec, "providerDriver": drv,
					"providerTaskId": pTaskID, "errorMessage": errMsg, "note": note, "createdAt": at,
				}
				if mid != nil {
					row["mediaId"] = mid
					row["videoUrl"] = "/api/v1/media/" + mid.String()
				}
				if endID != nil {
					row["endingFrameId"] = endID
					row["endingFrameUrl"] = "/api/v1/media/" + endID.String()
				}
				if sheetID != nil {
					row["sheetMediaId"] = sheetID
					row["sheetUrl"] = "/api/v1/media/" + sheetID.String()
				}
				takesByClip[cid] = append(takesByClip[cid], row)
			}
		}
		tRows.Close()
	}

	out := []map[string]any{}
	for rows.Next() {
		var id, epID uuid.UUID
		var epCode, code, story, contReason, prompt, draftSt, finalSt, genMode, fp string
		var sortOrder, dur, samplingSteps int
		var contID, draftMid, draftEndID, finalMid, finalEndID, ffID, lfID, parentID, selTakeID *uuid.UUID
		var shots, narr, vAnchor json.RawMessage
		var needsDraft, finalFromDraft, useLora bool
		var updatedAt time.Time
		if rows.Scan(&id, &epID, &epCode, &code, &sortOrder, &dur, &story,
			&contID, &contReason, &shots, &narr, &vAnchor, &prompt,
			&needsDraft, &draftMid, &draftSt, &draftEndID, &finalMid, &finalSt, &finalEndID,
			&finalFromDraft, &genMode, &ffID, &lfID, &parentID, &selTakeID, &samplingSteps, &useLora,
			&fp, &updatedAt) == nil {
			takes := takesByClip[id]
			if takes == nil {
				takes = []map[string]any{}
			}
			row := map[string]any{
				"id": id, "episodeId": epID, "episodeCode": epCode, "code": code,
				"sortOrder": sortOrder, "durationSec": dur, "sourceStory": story,
				"continueFromClipId": contID, "continuityReason": contReason,
				"shots": shots, "narration": narr, "voiceAnchor": vAnchor,
				"promptText": prompt, "needsDraft": needsDraft,
				"draftStatus": draftSt, "finalStatus": finalSt, "finalFromDraft": finalFromDraft,
				"genMode": genMode, "firstFrameMediaId": ffID, "lastFrameMediaId": lfID,
				"parentClipId": parentID, "selectedTakeId": selTakeID,
				"samplingSteps": samplingSteps, "useLora": useLora,
				"fingerprint": fp, "updatedAt": updatedAt,
				"assets": bindings[id], "takes": takes,
			}
			if row["assets"] == nil {
				row["assets"] = []map[string]any{}
			}
			if ffID != nil {
				row["firstFrameUrl"] = "/api/v1/media/" + ffID.String()
			}
			if lfID != nil {
				row["lastFrameUrl"] = "/api/v1/media/" + lfID.String()
			}
			if draftMid != nil {
				row["draftMediaId"] = draftMid
				row["draftVideoUrl"] = "/api/v1/media/" + draftMid.String()
			}
			if draftEndID != nil {
				row["draftEndingFrameUrl"] = "/api/v1/media/" + draftEndID.String()
			}
			if finalMid != nil {
				row["finalMediaId"] = finalMid
				row["finalVideoUrl"] = "/api/v1/media/" + finalMid.String()
			}
			if finalEndID != nil {
				row["finalEndingFrameId"] = finalEndID
				row["finalEndingFrameUrl"] = "/api/v1/media/" + finalEndID.String()
			}
			out = append(out, row)
		}
	}
	return out
}

func (s *Server) handleAIBreakdown(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "llm_breakdown", "project", projectID, "全本拆解", jobs.LLMBreakdownArgs{
		ProjectID: projectID,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleCreateClip(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		EpisodeID          *uuid.UUID      `json:"episodeId"`
		Code               string          `json:"code"`
		DurationSec        int             `json:"durationSec"`
		SourceStory        string          `json:"sourceStory"`
		ContinueFromClipID *uuid.UUID      `json:"continueFromClipId"`
		ContinuityReason   string          `json:"continuityReason"`
		Shots              json.RawMessage `json:"shots"`
		Narration          json.RawMessage `json:"narration"`
		PromptText         string          `json:"promptText"`
		AssetIDs           []uuid.UUID     `json:"assetIds"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.DurationSec < 4 || body.DurationSec > 15 {
		body.DurationSec = 6
	}
	var epID uuid.UUID
	var epCode string
	if body.EpisodeID != nil && *body.EpisodeID != uuid.Nil {
		epID = *body.EpisodeID
		if err := s.Pool.QueryRow(r.Context(), `SELECT code FROM episodes WHERE id=$1 AND project_id=$2`, epID, projectID).Scan(&epCode); err != nil {
			writeErr(w, http.StatusBadRequest, "剧集不存在")
			return
		}
	} else {
		if err := s.Pool.QueryRow(r.Context(), `SELECT id, code FROM episodes WHERE project_id=$1 ORDER BY sort_order LIMIT 1`, projectID).Scan(&epID, &epCode); err != nil {
			writeErr(w, http.StatusBadRequest, "请先创建剧集")
			return
		}
	}
	var maxOrd int
	_ = s.Pool.QueryRow(r.Context(), `SELECT COALESCE(MAX(sort_order),0) FROM clips WHERE episode_id=$1`, epID).Scan(&maxOrd)
	sortOrder := maxOrd + 1
	if strings.TrimSpace(body.Code) == "" {
		body.Code = fmt.Sprintf("%s/Clip%05d", epCode, sortOrder)
	}
	if len(body.Shots) == 0 {
		body.Shots = json.RawMessage("[]")
	}
	if len(body.Narration) == 0 {
		body.Narration = json.RawMessage("[]")
	}

	var id uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO clips (project_id, episode_id, code, sort_order, duration_sec, source_story, continue_from_clip_id, continuity_reason, shots, narration, prompt_text)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id
	`, projectID, epID, body.Code, sortOrder, body.DurationSec, body.SourceStory,
		body.ContinueFromClipID, body.ContinuityReason, body.Shots, body.Narration, body.PromptText).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for i, aid := range body.AssetIDs {
		_, _ = s.Pool.Exec(r.Context(), `INSERT INTO clip_assets (clip_id, asset_id, role, sort_order) VALUES ($1,$2,'reference',$3) ON CONFLICT DO NOTHING`, id, aid, i)
	}
	s.logAudit(r.Context(), projectID, r, "编剧", "storyboard", "clip.created", body.Code, "新建分镜片段", nil)
	s.Events.Publish(r.Context(), projectID, "clip.updated", id.String(), nil)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "code": body.Code})
}

func (s *Server) handleUpdateClip(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		DurationSec        *int            `json:"durationSec"`
		SortOrder          *int            `json:"sortOrder"`
		SourceStory        *string         `json:"sourceStory"`
		ContinueFromClipID *uuid.UUID      `json:"continueFromClipId"`
		ClearContinueFrom  bool            `json:"clearContinueFrom"`
		ContinuityReason   *string         `json:"continuityReason"`
		Shots              json.RawMessage `json:"shots"`
		Narration          json.RawMessage `json:"narration"`
		PromptText         *string         `json:"promptText"`
		NeedsDraft         *bool           `json:"needsDraft"`
		GenMode            *string         `json:"genMode"` // r2v | i2v | flf
		FirstFrameMediaID  *uuid.UUID      `json:"firstFrameMediaId"`
		ClearFirstFrame    bool            `json:"clearFirstFrame"`
		LastFrameMediaID   *uuid.UUID      `json:"lastFrameMediaId"`
		ClearLastFrame     bool            `json:"clearLastFrame"`
		SamplingSteps      *int            `json:"samplingSteps"`
		UseLora            *bool           `json:"useLora"`
		AssetBindings      []struct {
			AssetID uuid.UUID `json:"assetId"`
			Role    string    `json:"role"`
		} `json:"assetBindings"`
		ReplaceAssets bool `json:"replaceAssets"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	var projectID uuid.UUID
	var code, oldFinal, oldDraft string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, final_status, draft_status FROM clips WHERE id=$1`, clipID).
		Scan(&projectID, &code, &oldFinal, &oldDraft); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}

	// Preserve MVP automatic downgrade: modifying planning fields downgrades generated/approved -> planned!
	planChanged := body.DurationSec != nil || body.PromptText != nil || len(body.Shots) > 0 || body.ContinueFromClipID != nil || body.ClearContinueFrom || body.ReplaceAssets || body.GenMode != nil
	newFinal, newDraft := oldFinal, oldDraft
	if planChanged {
		if oldFinal == "approved" || oldFinal == "generated" {
			newFinal = "planned"
		}
		if oldDraft == "approved" || oldDraft == "generated" {
			newDraft = "planned"
		}
	}

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	_, err = tx.Exec(r.Context(), `
		UPDATE clips SET
			duration_sec = COALESCE($1, duration_sec),
			sort_order = COALESCE($2, sort_order),
			source_story = COALESCE($3, source_story),
			continue_from_clip_id = CASE WHEN $4 THEN NULL ELSE COALESCE($5, continue_from_clip_id) END,
			continuity_reason = COALESCE($6, continuity_reason),
			shots = COALESCE($7, shots),
			narration = COALESCE($8, narration),
			prompt_text = COALESCE($9, prompt_text),
			needs_draft = COALESCE($10, needs_draft),
			final_status = $11,
			draft_status = $12,
			gen_mode = COALESCE($13, gen_mode),
			first_frame_media_id = CASE WHEN $14 THEN NULL ELSE COALESCE($15, first_frame_media_id) END,
			last_frame_media_id = CASE WHEN $16 THEN NULL ELSE COALESCE($17, last_frame_media_id) END,
			sampling_steps = COALESCE($18, sampling_steps),
			use_lora = COALESCE($19, use_lora),
			updated_at = NOW()
		WHERE id = $20
	`, body.DurationSec, body.SortOrder, body.SourceStory, body.ClearContinueFrom, body.ContinueFromClipID,
		body.ContinuityReason, nilIfEmptyJSON(body.Shots), nilIfEmptyJSON(body.Narration), body.PromptText,
		body.NeedsDraft, newFinal, newDraft, body.GenMode, body.ClearFirstFrame, body.FirstFrameMediaID,
		body.ClearLastFrame, body.LastFrameMediaID, body.SamplingSteps, body.UseLora, clipID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if body.ReplaceAssets {
		_, _ = tx.Exec(r.Context(), `DELETE FROM clip_assets WHERE clip_id=$1`, clipID)
		for i, ab := range body.AssetBindings {
			role := ab.Role
			if role == "" {
				role = "reference"
			}
			_, _ = tx.Exec(r.Context(), `INSERT INTO clip_assets (clip_id, asset_id, role, sort_order) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, clipID, ab.AssetID, role, i)
		}
	}
	if planChanged && (newFinal != oldFinal || newDraft != oldDraft) {
		_, _ = tx.Exec(r.Context(), `UPDATE review_items SET status='stale', updated_at=NOW() WHERE subject_id=$1 AND status='approved'`, clipID)
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"updated": true, "finalStatus": newFinal, "draftStatus": newDraft})
}

func (s *Server) handleDeleteClip(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var projectID uuid.UUID
	_ = s.Pool.QueryRow(r.Context(), `DELETE FROM clips WHERE id=$1 RETURNING project_id`, clipID).Scan(&projectID)
	if projectID != uuid.Nil {
		s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), nil)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSetClipStatus(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		Pass           string `json:"pass"` // final | draft
		Status         string `json:"status"`
		FinalFromDraft *bool  `json:"finalFromDraft"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var projectID uuid.UUID
	var code string
	var finalMid, draftMid *uuid.UUID
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code, final_media_id, draft_media_id FROM clips WHERE id=$1`, clipID).
		Scan(&projectID, &code, &finalMid, &draftMid); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	if body.Pass == "draft" {
		if body.Status == "approved" && draftMid == nil {
			writeErr(w, http.StatusConflict, "缺少试生成视频，不能标为已通过")
			return
		}
		_, _ = s.Pool.Exec(r.Context(), `UPDATE clips SET draft_status=$1, updated_at=NOW() WHERE id=$2`, body.Status, clipID)
	} else {
		if body.Status == "approved" && finalMid == nil && (body.FinalFromDraft == nil || !*body.FinalFromDraft || draftMid == nil) {
			writeErr(w, http.StatusConflict, "缺少定稿视频，不能标为已通过")
			return
		}
		_, _ = s.Pool.Exec(r.Context(), `UPDATE clips SET final_status=$1, final_from_draft=COALESCE($2, final_from_draft), updated_at=NOW() WHERE id=$3`, body.Status, body.FinalFromDraft, clipID)
	}
	s.logAudit(r.Context(), projectID, r, "总导演", "clips", "clip.status", code, "片段状态更新为 "+body.Status, nil)
	s.Events.Publish(r.Context(), projectID, "clip.updated", clipID.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{"status": body.Status})
}

func (s *Server) buildClipPreflightInput(ctx context.Context, clipID uuid.UUID, promptOverride string) (uuid.UUID, string, preflight.CheckInput, error) {
	var projectID uuid.UUID
	var code, promptText, genre, ratio, res, audioMode, genMode string
	var dur int
	var contID, ffID, lfID *uuid.UUID
	err := s.Pool.QueryRow(ctx, `
		SELECT c.project_id, c.code, c.prompt_text, c.duration_sec, c.continue_from_clip_id,
		       c.gen_mode, c.first_frame_media_id, c.last_frame_media_id,
		       p.genre, p.ratio, p.video_resolution, p.video_audio_mode
		FROM clips c
		JOIN projects p ON p.id = c.project_id
		WHERE c.id = $1
	`, clipID).Scan(&projectID, &code, &promptText, &dur, &contID, &genMode, &ffID, &lfID, &genre, &ratio, &res, &audioMode)
	if err != nil {
		return uuid.Nil, "", preflight.CheckInput{}, err
	}
	if promptOverride != "" {
		promptText = promptOverride
	}

	var refs []preflight.Reference
	shortCode := code
	if idx := strings.LastIndex(code, "/"); idx >= 0 {
		shortCode = code[idx+1:]
	}

	if genMode == "i2v" || genMode == "flf" {
		if ffID != nil {
			refs = append(refs, preflight.Reference{Label: shortCode + "-首帧参考", Role: "first_frame", MediaID: ffID.String()})
		} else {
			// Fallback to first bound asset's image if user bound a scene/first-frame asset
			var aCode string
			var imgID *uuid.UUID
			if s.Pool.QueryRow(ctx, `
				SELECT a.code, a.image_media_id FROM clip_assets ca JOIN assets a ON a.id = ca.asset_id
				WHERE ca.clip_id = $1 ORDER BY ca.sort_order LIMIT 1
			`, clipID).Scan(&aCode, &imgID) == nil {
				mid := ""
				if imgID != nil {
					mid = imgID.String()
				}
				refs = append(refs, preflight.Reference{Label: aCode, Role: "first_frame", MediaID: mid})
			}
		}
		if genMode == "flf" && lfID != nil {
			refs = append(refs, preflight.Reference{Label: shortCode + "-尾帧参考", Role: "last_frame", MediaID: lfID.String()})
		}
	} else {
		// 1. Upstream tail frame comes first if continuing from previous clip
		if contID != nil {
			var upCode string
			var tailID *uuid.UUID
			if s.Pool.QueryRow(ctx, `SELECT code, COALESCE(final_ending_frame_id, draft_ending_frame_id) FROM clips WHERE id=$1`, *contID).Scan(&upCode, &tailID) == nil && tailID != nil {
				short := upCode
				if idx := strings.LastIndex(upCode, "/"); idx >= 0 {
					short = upCode[idx+1:]
				}
				refs = append(refs, preflight.Reference{
					Label:   short + "-尾帧",
					Role:    "reference",
					MediaID: tailID.String(),
				})
			}
		}

		// 2. Bound assets
		if aRows, err := s.Pool.Query(ctx, `
			SELECT a.code, ca.role, a.image_media_id
			FROM clip_assets ca
			JOIN assets a ON a.id = ca.asset_id
			WHERE ca.clip_id = $1
			ORDER BY ca.sort_order, a.code
		`, clipID); err == nil {
			for aRows.Next() {
				var aCode, role string
				var imgID *uuid.UUID
				if aRows.Scan(&aCode, &role, &imgID) == nil {
					mid := ""
					if imgID != nil {
						mid = imgID.String()
					}
					refs = append(refs, preflight.Reference{Label: aCode, Role: role, MediaID: mid})
				}
			}
			aRows.Close()
		}

		// 3. Approved voice timbre references mentioned in prompt
		if vRows, err := s.Pool.Query(ctx, `
			SELECT character_code, audio_media_id, (end_sec - start_sec)
			FROM voices WHERE project_id = $1 AND status = 'approved' AND audio_media_id IS NOT NULL
		`, projectID); err == nil {
			for vRows.Next() {
				var charCode string
				var audID uuid.UUID
				var vdur float64
				if vRows.Scan(&charCode, &audID, &vdur) == nil {
					lbl := charCode + "音色参考"
					if strings.Contains(promptText, "["+lbl+"]") {
						refs = append(refs, preflight.Reference{
							Label: lbl, Role: "reference_audio", MediaID: audID.String(), DurationSec: vdur,
						})
					}
				}
			}
			vRows.Close()
		}
	}

	return projectID, code, preflight.CheckInput{
		PromptText:      promptText,
		Genre:           genre,
		DurationSec:     dur,
		Resolution:      res,
		Ratio:           ratio,
		GenMode:         genMode,
		AudioMode:       audioMode,
		HasContinueFrom: contID != nil,
		References:      refs,
	}, nil
}

func (s *Server) handleClipPreflight(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		PromptText string `json:"promptText"`
	}
	_ = decodeJSON(r, &body)
	_, _, in, err := s.buildClipPreflightInput(r.Context(), clipID, body.PromptText)
	if err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	writeJSON(w, http.StatusOK, preflight.Evaluate(in))
}

func (s *Server) handleAIPromptClip(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var projectID uuid.UUID
	var code string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM clips WHERE id=$1`, clipID).Scan(&projectID, &code); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "llm_prompt", "clip", clipID, code, jobs.LLMPromptArgs{
		ProjectID: projectID, TargetType: "clip", TargetID: clipID,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleGenerateClipVideo(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var body struct {
		BudgetBatchID *uuid.UUID `json:"budgetBatchId"`
		Pass          string     `json:"pass"` // final | draft
		Resolution    string     `json:"resolution"`
		GenMode       string     `json:"genMode"` // optional override r2v|i2v|flf
		Seed          int64      `json:"seed"`
		Steps         int        `json:"steps"`
		UseLora       *bool      `json:"useLora"`
		RunTag        string     `json:"runTag"`
		Note          string     `json:"note"`
		ForceSkipWarn bool       `json:"forceSkipWarn"`
	}
	_ = decodeJSON(r, &body)
	if body.Pass == "" {
		body.Pass = "final"
	}

	projectID, code, in, err := s.buildClipPreflightInput(r.Context(), clipID, "")
	if err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	if body.Resolution != "" {
		in.Resolution = body.Resolution
	}
	if body.GenMode != "" {
		in.GenMode = body.GenMode
	}
	rep := preflight.Evaluate(in)
	if !rep.Passed {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":     "视频预检未通过，已拦截提交",
			"preflight": rep,
		})
		return
	}

	// Ensure every referenced asset has an uploaded media file
	for _, ref := range in.References {
		if ref.MediaID == "" {
			writeErr(w, http.StatusConflict, fmt.Sprintf("参考素材 [%s] 尚未生成图片文件，请先完成资产出图", ref.Label))
			return
		}
	}

	var vidProviderID *uuid.UUID
	var videoModel string
	var useContextIR bool
	_ = s.Pool.QueryRow(r.Context(), `SELECT video_provider_id, video_model, use_context_ir FROM projects WHERE id=$1`, projectID).
		Scan(&vidProviderID, &videoModel, &useContextIR)
	var clipSteps int
	var clipLora bool
	_ = s.Pool.QueryRow(r.Context(), `SELECT sampling_steps, use_lora FROM clips WHERE id=$1`, clipID).Scan(&clipSteps, &clipLora)

	prof, err := s.Providers.Resolve(r.Context(), "video", vidProviderID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if videoModel == "" {
		videoModel = prof.DefaultModel
	}

	var batchID uuid.UUID
	if body.BudgetBatchID != nil && *body.BudgetBatchID != uuid.Nil {
		batchID = *body.BudgetBatchID
	} else {
		if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM budget_batches WHERE project_id=$1 AND kind='video' ORDER BY created_at LIMIT 1`, projectID).Scan(&batchID); err != nil {
			writeErr(w, http.StatusConflict, "请先为作品创建视频预算批次")
			return
		}
	}

	seed := body.Seed
	if seed <= 0 {
		seed = rand.Int63n(2147483647) + 1
	}
	steps := body.Steps
	if steps <= 0 {
		steps = clipSteps
	}
	if steps <= 0 {
		steps = 4
	}
	useLora := clipLora
	if body.UseLora != nil {
		useLora = *body.UseLora
	}
	runTag := strings.TrimSpace(body.RunTag)
	if runTag == "" {
		runTag = time.Now().Format("20060102")
	}

	uid, _ := currentActor(r)
	taskID := uuid.New()
	takeID := uuid.New()
	idemp := "nv-" + taskID.String()

	reqPayload, _ := json.Marshal(map[string]any{
		"compiledPrompt": rep.CompiledPrompt,
		"durationSec":    in.DurationSec,
		"resolution":     in.Resolution,
		"ratio":          in.Ratio,
		"genMode":        in.GenMode,
		"seed":           seed,
		"steps":          steps,
		"useLora":        useLora,
		"muteAudio":      in.AudioMode == "mute",
		"useContextIr":   useContextIR,
		"references":     in.References,
		"pass":           body.Pass,
	})
	preflightJSON, _ := json.Marshal(rep)
	refSnapJSON, _ := json.Marshal(in.References)

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	var maxAttempt int
	_ = tx.QueryRow(r.Context(), `SELECT COALESCE(MAX(attempt_no), 0) FROM clip_takes WHERE clip_id = $1`, clipID).Scan(&maxAttempt)
	attemptNo := maxAttempt + 1

	estPts := rep.EstimatePoints
	if prof.Driver == "comfyui" {
		estPts = 0 // Self-hosted / Colab GPU runs zero platform points
	}

	_, err = tx.Exec(r.Context(), `
		INSERT INTO generation_tasks (
			id, project_id, budget_batch_id, provider_profile_id, task_type,
			target_type, target_id, target_code, idempotency_key, provider_driver,
			model, request_json, preflight_json, status, estimate_points, billing_status, created_by
		) VALUES ($1,$2,$3,$4,'video_gen','clip',$5,$6,$7,$8,$9,$10,$11,'queued',$12,'reserved',$13)
	`, taskID, projectID, batchID, prof.ID, clipID, fmt.Sprintf("%s-a%d", code, attemptNo), idemp, prof.Driver,
		videoModel, reqPayload, preflightJSON, estPts, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	_, err = tx.Exec(r.Context(), `
		INSERT INTO clip_takes (
			id, project_id, clip_id, task_id, attempt_no, run_tag, gen_mode,
			seed, steps, use_lora, resolution, duration_sec, prompt_snapshot, ref_snapshot,
			status, provider_driver, note, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'queued',$15,$16,$17)
	`, takeID, projectID, clipID, taskID, attemptNo, runTag, in.GenMode,
		seed, steps, useLora, in.Resolution, in.DurationSec, in.PromptText, refSnapJSON,
		prof.Driver, body.Note, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if err := billing.ReserveInTx(r.Context(), tx, billing.ReserveRequest{
		ProjectID: projectID, BudgetBatchID: batchID, TaskID: taskID,
		OperationID: "charge:" + taskID.String(), ProviderDriver: prof.Driver,
		Kind: "video", EstimatePoints: estPts,
	}); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	inserted, err := s.River.InsertTx(r.Context(), tx, jobs.VideoSubmitArgs{
		TaskID: taskID, ProjectID: projectID, ClipID: clipID, TakeID: takeID, Pass: body.Pass,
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

	s.logAudit(r.Context(), projectID, r, "摄影", "clips", "video.queued", fmt.Sprintf("%s-a%d", code, attemptNo),
		fmt.Sprintf("提交 %s/%s 视频任务 (seed=%d, steps=%d)", in.GenMode, in.Resolution, seed, steps), map[string]any{"taskId": taskID, "takeId": takeID})
	s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": "queued", "takeId": takeID})
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "takeId": takeID, "attemptNo": attemptNo, "seed": seed, "status": "queued", "estimatePoints": estPts})
}

func (s *Server) handleGenerateClipNarration(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var projectID uuid.UUID
	var code string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM clips WHERE id=$1`, clipID).Scan(&projectID, &code); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "tts_narrate", "clip", clipID, code, jobs.TTSNarrateArgs{
		ProjectID: projectID, ClipID: clipID,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleClipASRCheck(w http.ResponseWriter, r *http.Request) {
	clipID, err := parseUUID(r.PathValue("clipId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid clip id")
		return
	}
	var projectID uuid.UUID
	var code string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM clips WHERE id=$1`, clipID).Scan(&projectID, &code); err != nil {
		writeErr(w, http.StatusNotFound, "片段不存在")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "asr_align", "clip", clipID, code, jobs.ASRAlignArgs{
		ProjectID: projectID, ClipID: clipID,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) enqueueSimpleTask(ctx context.Context, r *http.Request, projectID uuid.UUID, taskType, targetType string, targetID uuid.UUID, targetCode string, args river.JobArgs) (uuid.UUID, error) {
	uid, _ := currentActor(r)
	taskID := uuid.New()
	idemp := taskType + "-" + taskID.String()

	// Inject TaskID into typed job args
	switch a := args.(type) {
	case jobs.LLMBreakdownArgs:
		a.TaskID = taskID
		args = a
	case jobs.LLMPromptArgs:
		a.TaskID = taskID
		args = a
	case jobs.TTSNarrateArgs:
		a.TaskID = taskID
		args = a
	case jobs.VoiceCutArgs:
		a.TaskID = taskID
		args = a
	case jobs.ASRAlignArgs:
		a.TaskID = taskID
		args = a
	case jobs.EpisodeAssembleArgs:
		a.TaskID = taskID
		args = a
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO generation_tasks (
			id, project_id, task_type, target_type, target_id, target_code,
			idempotency_key, status, billing_status, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'queued','none',$8)
	`, taskID, projectID, taskType, targetType, targetID, targetCode, idemp, uid)
	if err != nil {
		return uuid.Nil, err
	}
	inserted, err := s.River.InsertTx(ctx, tx, args, nil)
	if err != nil {
		return uuid.Nil, err
	}
	_, _ = tx.Exec(ctx, `UPDATE generation_tasks SET river_job_id=$1 WHERE id=$2`, inserted.Job.ID, taskID)
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	s.Events.Publish(ctx, projectID, "task.updated", taskID.String(), map[string]any{"status": "queued", "taskType": taskType})
	return taskID, nil
}
