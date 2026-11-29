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
	"nex_drama/server/internal/domain/review"
	"nex_drama/server/internal/providers"
)

func (s *Server) queryReviews(ctx context.Context, projectID uuid.UUID) map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, review_key, stage, kind, subject_type, subject_id, subject_code,
		       title, summary, payload_json, depends_on, problems, fingerprint_sha256, status, updated_at
		FROM review_items
		WHERE project_id = $1
		ORDER BY stage, review_key
	`, projectID)
	items := []map[string]any{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var rkey, kind, stype, scode, title, summary, fp, status string
			var stage int
			var sid *uuid.UUID
			var payload, deps, probs json.RawMessage
			var updatedAt time.Time
			if rows.Scan(&id, &rkey, &stage, &kind, &stype, &sid, &scode, &title, &summary, &payload, &deps, &probs, &fp, &status, &updatedAt) == nil {
				items = append(items, map[string]any{
					"id": id, "reviewKey": rkey, "stage": stage, "kind": kind,
					"subjectType": stype, "subjectId": sid, "subjectCode": scode,
					"title": title, "summary": summary, "payload": payload,
					"dependsOn": deps, "problems": probs, "fingerprint": fp,
					"status": status, "updatedAt": updatedAt,
				})
			}
		}
	}

	hist := []map[string]any{}
	if hRows, err := s.Pool.Query(ctx, `
		SELECT d.id, d.seq_no, d.action, d.note, d.item_fingerprint, d.actor_user_id, d.actor_type, d.created_at,
		       r.review_key, r.title, r.kind
		FROM review_decisions d
		JOIN review_items r ON r.id = d.review_item_id
		WHERE d.project_id = $1
		ORDER BY d.seq_no DESC
		LIMIT 200
	`, projectID); err == nil {
		for hRows.Next() {
			var id uuid.UUID
			var seq int64
			var action, note, fp, uid, atype, rkey, title, kind string
			var at time.Time
			if hRows.Scan(&id, &seq, &action, &note, &fp, &uid, &atype, &at, &rkey, &title, &kind) == nil {
				hist = append(hist, map[string]any{
					"id": id, "seqNo": seq, "action": action, "note": note,
					"fingerprint": fp, "actorUserId": uid, "actorType": atype,
					"createdAt": at, "reviewKey": rkey, "title": title, "kind": kind,
				})
			}
		}
		hRows.Close()
	}

	return map[string]any{"items": items, "history": hist}
}

func (s *Server) queryBudgets(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, name, kind, unit, limit_amount::float8, used_amount::float8, pending_settlements, updated_at
		FROM budget_batches WHERE project_id = $1 ORDER BY created_at
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var name, kind, unit string
		var limitAmt, usedAmt float64
		var pending json.RawMessage
		var updatedAt time.Time
		if rows.Scan(&id, &name, &kind, &unit, &limitAmt, &usedAmt, &pending, &updatedAt) == nil {
			out = append(out, map[string]any{
				"id": id, "name": name, "kind": kind, "unit": unit,
				"limitAmount": limitAmt, "usedAmount": usedAmt,
				"pendingSettlements": pending, "updatedAt": updatedAt,
			})
		}
	}
	return out
}

func (s *Server) handleDecideReviews(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		RequestID string `json:"requestId"`
		Action    string `json:"action"` // approve | request_changes | defer | resume | comment
		Note      string `json:"note"`
		Items     []struct {
			ID          uuid.UUID `json:"id"`
			Fingerprint string    `json:"fingerprint"`
		} `json:"items"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.Items) == 0 || len(body.Items) > 100 {
		writeErr(w, http.StatusBadRequest, "请选择 1 至 100 项审核内容")
		return
	}
	if (body.Action == "request_changes" || body.Action == "comment") && strings.TrimSpace(body.Note) == "" {
		writeErr(w, http.StatusBadRequest, "要求修改或补充意见时必须填写说明")
		return
	}
	if strings.TrimSpace(body.RequestID) == "" {
		body.RequestID = uuid.NewString()
	}

	uid, atype := currentActor(r)
	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback(r.Context())

	// Lock latest chain head for this project
	var seqNo int64
	prevHash := strings.Repeat("0", 64)
	_ = tx.QueryRow(r.Context(), `
		SELECT seq_no, record_hash FROM review_decisions
		WHERE project_id = $1 ORDER BY seq_no DESC LIMIT 1 FOR UPDATE
	`, projectID).Scan(&seqNo, &prevHash)

	for idx, entry := range body.Items {
		var curStatus, curFP, kind, subjectType string
		var subjectID *uuid.UUID
		err := tx.QueryRow(r.Context(), `
			SELECT status, fingerprint_sha256, kind, subject_type, subject_id
			FROM review_items WHERE id = $1 AND project_id = $2 FOR UPDATE
		`, entry.ID, projectID).Scan(&curStatus, &curFP, &kind, &subjectType, &subjectID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "审核项不存在")
			return
		}
		if entry.Fingerprint != "" && entry.Fingerprint != curFP {
			writeErr(w, http.StatusConflict, "所选内容版本已变化，请刷新后再审核")
			return
		}
		nextStatus, err := review.NextStatus(curStatus, body.Action)
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}

		seqNo++
		reqKey := fmt.Sprintf("%s:%d", body.RequestID, idx)
		recHash := review.DecisionHash(seqNo, prevHash, reqKey, entry.ID.String(), body.Action, body.Note, curFP, uid)
		_, err = tx.Exec(r.Context(), `
			INSERT INTO review_decisions (
				project_id, review_item_id, seq_no, prev_hash, record_hash,
				request_id, action, note, item_fingerprint, actor_user_id, actor_type
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		`, projectID, entry.ID, seqNo, prevHash, recHash, reqKey, body.Action, body.Note, curFP, uid, atype)
		if err != nil {
			writeErr(w, http.StatusConflict, "重复或冲突的审核提交: "+err.Error())
			return
		}
		prevHash = recHash

		_, err = tx.Exec(r.Context(), `UPDATE review_items SET status = $1, updated_at = NOW() WHERE id = $2`, nextStatus, entry.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}

		// Sync adoption cleanly when approved!
		if body.Action == "approve" && subjectID != nil {
			switch subjectType {
			case "asset":
				_, _ = tx.Exec(r.Context(), `UPDATE assets SET status='approved', updated_at=NOW() WHERE id=$1`, *subjectID)
			case "clip":
				_, _ = tx.Exec(r.Context(), `UPDATE clips SET final_status='approved', updated_at=NOW() WHERE id=$1`, *subjectID)
			case "voice":
				_, _ = tx.Exec(r.Context(), `UPDATE voices SET status='approved', updated_at=NOW() WHERE id=$1`, *subjectID)
			}
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "总导演", "review", "review."+body.Action, fmt.Sprintf("%d项", len(body.Items)), body.Note, nil)
	s.Events.Publish(r.Context(), projectID, "review.updated", projectID.String(), map[string]any{"action": body.Action, "count": len(body.Items)})
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "count": len(body.Items)})
}

func (s *Server) handleCreateBudgetBatch(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var body struct {
		Name        string  `json:"name"`
		Kind        string  `json:"kind"` // video | image | speech
		LimitAmount float64 `json:"limitAmount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" || body.LimitAmount < 0 {
		writeErr(w, http.StatusBadRequest, "批次名称和额度无效")
		return
	}
	unit := "points"
	if body.Kind == "image" {
		unit = "images"
	}
	uid, _ := currentActor(r)
	var id uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO budget_batches (project_id, name, kind, unit, limit_amount, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id
	`, projectID, strings.TrimSpace(body.Name), body.Kind, unit, body.LimitAmount, uid).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleUpdateBudgetBatch(w http.ResponseWriter, r *http.Request) {
	batchID, err := parseUUID(r.PathValue("batchId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid batch id")
		return
	}
	var body struct {
		LimitAmount float64 `json:"limitAmount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = s.Pool.Exec(r.Context(), `UPDATE budget_batches SET limit_amount = $1, updated_at = NOW() WHERE id = $2`, body.LimitAmount, batchID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, task_type, target_type, target_id, target_code, attempt_no, provider_driver,
		       provider_task_id, model, status, estimate_points::float8, actual_points::float8,
		       estimate_images, billing_status, error_message, output_media_id, result_json,
		       submitted_at, completed_at, created_at
		FROM generation_tasks
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT 200
	`, projectID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var ttype, targetType, targetCode, driver, pTaskID, model, status, billSt, errMsg string
		var targetID, outMediaID *uuid.UUID
		var attempt, estImg int
		var estPts float64
		var actPts *float64
		var resJSON json.RawMessage
		var subAt, compAt *time.Time
		var createdAt time.Time
		if rows.Scan(&id, &ttype, &targetType, &targetID, &targetCode, &attempt, &driver,
			&pTaskID, &model, &status, &estPts, &actPts, &estImg, &billSt, &errMsg,
			&outMediaID, &resJSON, &subAt, &compAt, &createdAt) == nil {
			var elapsedMin *float64
			over60 := false
			active := status == "queued" || status == "submitting" || status == "running" || status == "verifying" || status == "unknown"
			if active {
				ref := createdAt
				if subAt != nil {
					ref = *subAt
				}
				m := time.Since(ref).Minutes()
				elapsedMin = &m
				over60 = m >= 60
			}
			row := map[string]any{
				"id": id, "taskType": ttype, "targetType": targetType, "targetId": targetID,
				"targetCode": targetCode, "attemptNo": attempt, "providerDriver": driver,
				"providerTaskId": pTaskID, "model": model, "status": status, "active": active,
				"estimatePoints": estPts, "actualPoints": actPts, "estimateImages": estImg,
				"billingStatus": billSt, "errorMessage": errMsg, "result": resJSON,
				"elapsedMinutes": elapsedMin, "over60Min": over60,
				"submittedAt": subAt, "completedAt": compAt, "createdAt": createdAt,
			}
			if outMediaID != nil {
				row["outputMediaId"] = outMediaID
				row["outputUrl"] = "/api/v1/media/" + outMediaID.String()
			}
			items = append(items, row)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleReconcileTask lets an admin manually query upstream status for an unknown/running video task.
func (s *Server) handleReconcileTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := parseUUID(r.PathValue("taskId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var projectID uuid.UUID
	var providerID *uuid.UUID
	var pTaskID, status string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, provider_profile_id, provider_task_id, status
		FROM generation_tasks WHERE id = $1
	`, taskID).Scan(&projectID, &providerID, &pTaskID, &status); err != nil {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	if pTaskID == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  status,
			"message": "该任务尚未获得平台 Task ID，请确认平台账单后再决定是否释放或新开尝试",
		})
		return
	}
	prof, err := s.Providers.Resolve(r.Context(), "video", providerID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	q, err := providers.NewVideoClient(prof).Query(r.Context(), pTaskID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "平台查询失败（未退款）: "+err.Error())
		return
	}
	if q.Status == "failed" || q.Status == "blocked" || q.Status == "cancelled" {
		if q.PointStatus == "released" {
			_ = billing.Refund(r.Context(), s.Pool, taskID, "manual reconcile: "+q.Status)
		}
		_, _ = s.Pool.Exec(r.Context(), `UPDATE generation_tasks SET status=$1, error_message=$2, completed_at=NOW(), updated_at=NOW() WHERE id=$3`, q.Status, q.ErrorMsg, taskID)
		s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": q.Status})
	}
	writeJSON(w, http.StatusOK, map[string]any{"providerStatus": q.Status, "pointStatus": q.PointStatus, "pointCost": q.PointCost, "error": q.ErrorMsg})
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := parseUUID(r.PathValue("taskId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var projectID uuid.UUID
	var providerID *uuid.UUID
	var status, driver, pTaskID string
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT project_id, provider_profile_id, status, provider_driver, provider_task_id
		FROM generation_tasks WHERE id=$1
	`, taskID).Scan(&projectID, &providerID, &status, &driver, &pTaskID); err != nil {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	if status != "queued" && !(status == "running" && driver == "comfyui") {
		writeErr(w, http.StatusConflict, "仅排队中（queued）或 ComfyUI 运行中任务可直接撤单；云 API 已提交任务请核对平台状态")
		return
	}
	remoteAction := "local_only"
	if pTaskID != "" && driver == "comfyui" {
		if prof, err := s.Providers.Resolve(r.Context(), "video", providerID); err == nil {
			if act, err := providers.NewVideoClient(prof).Cancel(r.Context(), pTaskID); err == nil {
				remoteAction = act
			}
		}
	}
	_, _ = s.Pool.Exec(r.Context(), `UPDATE generation_tasks SET status='cancelled', completed_at=NOW(), updated_at=NOW() WHERE id=$1`, taskID)
	_, _ = s.Pool.Exec(r.Context(), `UPDATE clip_takes SET status='cancelled', error_message='已手动撤单 (' || $1 || ')', updated_at=NOW() WHERE task_id=$2`, remoteAction, taskID)
	_ = billing.Refund(r.Context(), s.Pool, taskID, "cancelled: "+remoteAction)
	s.Events.Publish(r.Context(), projectID, "task.updated", taskID.String(), map[string]any{"status": "cancelled"})
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true, "remoteAction": remoteAction})
}

func (s *Server) handleListLedger(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	rows, err := s.Pool.Query(r.Context(), `
		SELECT l.id, l.operation_id, l.provider_driver, l.event_type, l.points_delta::float8, l.images_delta,
		       l.estimated_points::float8, l.actual_points::float8, l.meta_json, l.created_at,
		       COALESCE(b.name, '')
		FROM ledger_entries l
		LEFT JOIN budget_batches b ON b.id = l.budget_batch_id
		WHERE l.project_id = $1
		ORDER BY l.created_at DESC
		LIMIT 300
	`, projectID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var opID, driver, evType, batchName string
		var ptsDelta float64
		var imgDelta int
		var estPts, actPts *float64
		var meta json.RawMessage
		var at time.Time
		if rows.Scan(&id, &opID, &driver, &evType, &ptsDelta, &imgDelta, &estPts, &actPts, &meta, &at, &batchName) == nil {
			items = append(items, map[string]any{
				"id": id, "operationId": opID, "providerDriver": driver, "eventType": evType,
				"pointsDelta": ptsDelta, "imagesDelta": imgDelta, "estimatedPoints": estPts,
				"actualPoints": actPts, "meta": meta, "batchName": batchName, "createdAt": at,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, actor_user_id, actor_type, role_name, stage, event_type, target_code, note, created_at
		FROM audit_events WHERE project_id = $1 ORDER BY created_at DESC LIMIT 300
	`, projectID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var uid, atype, role, stage, evType, target, note string
		var at time.Time
		if rows.Scan(&id, &uid, &atype, &role, &stage, &evType, &target, &note, &at) == nil {
			items = append(items, map[string]any{
				"id": id, "actorUserId": uid, "actorType": atype, "roleName": role,
				"stage": stage, "eventType": evType, "targetCode": target, "note": note, "createdAt": at,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
