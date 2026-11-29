package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrConcurrencyFull   = errors.New("全局并发名额已满，请稍后再试")
	ErrDailyImageCap     = errors.New("今日生图总量已达全局上限")
	ErrBudgetExceeded    = errors.New("批次预算余额不足，请提高批次限额或新建批次")
	ErrPendingSettlement = errors.New("该批次存在待核对超额结算，请先核对预算后再提交")
)

type ReserveRequest struct {
	ProjectID      uuid.UUID
	BudgetBatchID  uuid.UUID
	TaskID         uuid.UUID
	OperationID    string
	ProviderDriver string
	Kind           string // video | image | speech
	EstimatePoints float64
	EstimateImages int
}

// ReserveInTx enforces global concurrency pools, daily image caps, and batch limits
// inside the caller's PostgreSQL ACID transaction (replacing file-based 4-tier locks).
func ReserveInTx(ctx context.Context, tx pgx.Tx, req ReserveRequest) error {
	// 1. Lock singleton runtime_settings row to serialize admission checks globally.
	var h3Cap, imgCap, imgDailyCap int
	err := tx.QueryRow(ctx, `
		SELECT h3_max_running, image_max_running, image_daily_cap
		FROM runtime_settings WHERE id = 1 FOR UPDATE
	`).Scan(&h3Cap, &imgCap, &imgDailyCap)
	if err != nil {
		return fmt.Errorf("lock runtime settings: %w", err)
	}

	// 2. Check active concurrency pool (H3 + IndexTTS share pool; Image has own pool).
	if req.Kind == "image" {
		var running int
		err = tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM generation_tasks
			WHERE task_type = 'image_gen'
			  AND status IN ('queued','submitting','running','verifying','unknown')
		`).Scan(&running)
		if err != nil {
			return err
		}
		if running >= imgCap {
			return fmt.Errorf("%w（当前进行中 %d / 上限 %d）", ErrConcurrencyFull, running, imgCap)
		}
		var todayImages int
		err = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(images_delta), 0) FROM ledger_entries
			WHERE provider_driver = $1
			  AND created_at >= date_trunc('day', NOW())
		`, req.ProviderDriver).Scan(&todayImages)
		if err != nil {
			return err
		}
		if todayImages+req.EstimateImages > imgDailyCap {
			return fmt.Errorf("%w（今日已用 %d + 本次 %d > 上限 %d）", ErrDailyImageCap, todayImages, req.EstimateImages, imgDailyCap)
		}
	} else {
		var running int
		err = tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM generation_tasks
			WHERE task_type IN ('video_gen','tts_narrate')
			  AND status IN ('queued','submitting','running','verifying','unknown')
		`).Scan(&running)
		if err != nil {
			return err
		}
		if running >= h3Cap {
			return fmt.Errorf("%w（视频/配音共享池当前 %d / 上限 %d）", ErrConcurrencyFull, running, h3Cap)
		}
	}

	// 3. Lock & validate budget batch.
	var batchKind, unit string
	var limitAmt, usedAmt float64
	var pendingRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT kind, unit, limit_amount::float8, used_amount::float8, pending_settlements
		FROM budget_batches
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, req.BudgetBatchID, req.ProjectID).Scan(&batchKind, &unit, &limitAmt, &usedAmt, &pendingRaw)
	if err != nil {
		return fmt.Errorf("预算批次不存在或不属于当前作品: %w", err)
	}
	if batchKind != req.Kind {
		return fmt.Errorf("预算批次类型不匹配（批次为 %s，请求为 %s）", batchKind, req.Kind)
	}
	var pending map[string]any
	_ = json.Unmarshal(pendingRaw, &pending)
	if len(pending) > 0 {
		return ErrPendingSettlement
	}

	delta := req.EstimatePoints
	if req.Kind == "image" {
		delta = float64(req.EstimateImages)
	}
	if delta <= 0 {
		return errors.New("预占额度必须大于 0")
	}
	if math.Round((usedAmt+delta)*100)/100 > math.Round(limitAmt*100)/100 {
		return fmt.Errorf("%w（已用 %.2f + 本次 %.2f > 上限 %.2f %s）", ErrBudgetExceeded, usedAmt, delta, limitAmt, unit)
	}

	// 4. Idempotent ledger entry + budget update.
	tag, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (
			project_id, budget_batch_id, task_id, operation_id, provider_driver,
			event_type, points_delta, images_delta, estimated_points
		) VALUES ($1,$2,$3,$4,$5,'charge',$6,$7,$8)
		ON CONFLICT (operation_id) DO NOTHING
	`, req.ProjectID, req.BudgetBatchID, req.TaskID, req.OperationID, req.ProviderDriver,
		req.EstimatePoints, req.EstimateImages, req.EstimatePoints)
	if err != nil {
		return fmt.Errorf("write charge ledger: %w", err)
	}
	if tag.RowsAffected() == 1 {
		_, err = tx.Exec(ctx, `
			UPDATE budget_batches
			SET used_amount = used_amount + $1, updated_at = NOW()
			WHERE id = $2
		`, delta, req.BudgetBatchID)
		if err != nil {
			return fmt.Errorf("update budget used: %w", err)
		}
	}
	return nil
}

// Settle reconciles estimated points with actual provider points after successful generation.
func Settle(ctx context.Context, pool *pgxpool.Pool, taskID uuid.UUID, actualPoints float64) error {
	if actualPoints < 0 {
		return errors.New("negative actual points")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var projectID uuid.UUID
	var batchID *uuid.UUID
	var providerDriver, billingStatus string
	var estPoints float64
	err = tx.QueryRow(ctx, `
		SELECT project_id, budget_batch_id, provider_driver, billing_status, estimate_points::float8
		FROM generation_tasks WHERE id = $1 FOR UPDATE
	`, taskID).Scan(&projectID, &batchID, &providerDriver, &billingStatus, &estPoints)
	if err != nil {
		return err
	}
	if billingStatus == "settled" || billingStatus == "refunded" || batchID == nil {
		return tx.Commit(ctx)
	}

	delta := math.Round((actualPoints-estPoints)*100) / 100
	opID := "settle:" + taskID.String()

	var limitAmt, usedAmt float64
	var pendingRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT limit_amount::float8, used_amount::float8, pending_settlements
		FROM budget_batches WHERE id = $1 FOR UPDATE
	`, *batchID).Scan(&limitAmt, &usedAmt, &pendingRaw)
	if err != nil {
		return err
	}

	if usedAmt+delta > limitAmt+0.001 {
		// Never silently inflate approved limit; record pending settlement and block batch.
		pending := map[string]any{}
		_ = json.Unmarshal(pendingRaw, &pending)
		pending[opID] = actualPoints
		raw, _ := json.Marshal(pending)
		_, err = tx.Exec(ctx, `UPDATE budget_batches SET pending_settlements = $1, updated_at = NOW() WHERE id = $2`, raw, *batchID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE generation_tasks
			SET actual_points = $1, billing_status = 'settlement_pending', updated_at = NOW()
			WHERE id = $2
		`, actualPoints, taskID)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (
			project_id, budget_batch_id, task_id, operation_id, provider_driver,
			event_type, points_delta, estimated_points, actual_points
		) VALUES ($1,$2,$3,$4,$5,'settle',$6,$7,$8)
		ON CONFLICT (operation_id) DO NOTHING
	`, projectID, *batchID, taskID, opID, providerDriver, delta, estPoints, actualPoints)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		_, err = tx.Exec(ctx, `UPDATE budget_batches SET used_amount = GREATEST(0, used_amount + $1), updated_at = NOW() WHERE id = $2`, delta, *batchID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE generation_tasks
		SET actual_points = $1, billing_status = 'settled', updated_at = NOW()
		WHERE id = $2
	`, actualPoints, taskID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Refund returns reserved points/images on confirmed failure, block, or cancellation.
func Refund(ctx context.Context, pool *pgxpool.Pool, taskID uuid.UUID, reason string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var projectID uuid.UUID
	var batchID *uuid.UUID
	var providerDriver, billingStatus string
	var estPoints float64
	var estImages int
	err = tx.QueryRow(ctx, `
		SELECT project_id, budget_batch_id, provider_driver, billing_status, estimate_points::float8, estimate_images
		FROM generation_tasks WHERE id = $1 FOR UPDATE
	`, taskID).Scan(&projectID, &batchID, &providerDriver, &billingStatus, &estPoints, &estImages)
	if err != nil {
		return err
	}
	if billingStatus == "refunded" || billingStatus == "settled" || billingStatus == "none" || batchID == nil {
		return tx.Commit(ctx)
	}

	opID := "refund:" + taskID.String()
	meta, _ := json.Marshal(map[string]string{"reason": reason})
	tag, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (
			project_id, budget_batch_id, task_id, operation_id, provider_driver,
			event_type, points_delta, images_delta, meta_json
		) VALUES ($1,$2,$3,$4,$5,'refund',$6,$7,$8)
		ON CONFLICT (operation_id) DO NOTHING
	`, projectID, *batchID, taskID, opID, providerDriver, -estPoints, -estImages, meta)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		refundAmt := estPoints
		if estImages > 0 {
			refundAmt = float64(estImages)
		}
		_, err = tx.Exec(ctx, `
			UPDATE budget_batches SET used_amount = GREATEST(0, used_amount - $1), updated_at = NOW() WHERE id = $2
		`, refundAmt, *batchID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE generation_tasks SET billing_status = 'refunded', updated_at = NOW() WHERE id = $1`, taskID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
