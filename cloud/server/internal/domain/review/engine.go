package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// StageForKind maps review packet kinds to the 6-stage production workflow.
func StageForKind(kind string) int {
	switch kind {
	case "plan":
		return 1
	case "storyboard", "image_prompt":
		return 2
	case "image", "audio":
		return 3
	case "video_prompt":
		return 4
	case "video":
		return 5
	case "final":
		return 6
	default:
		return 0
	}
}

// Digest computes a deterministic SHA-256 fingerprint for review payloads & hash-chained decisions.
func Digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("canonical digest marshal failed: %v", err))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DecisionHash computes the tamper-evident hash chain link for an append-only review decision.
func DecisionHash(seqNo int64, prevHash, requestID, reviewItemID, action, note, itemFingerprint, actorUserID string) string {
	return Digest(map[string]any{
		"seqNo":           seqNo,
		"prevHash":        prevHash,
		"requestId":       requestID,
		"reviewItemId":    reviewItemID,
		"action":          action,
		"note":            note,
		"itemFingerprint": itemFingerprint,
		"actorUserId":     actorUserID,
	})
}

// NextStatus calculates the resulting review_item status after a human/director action.
func NextStatus(currentStatus, action string) (string, error) {
	switch action {
	case "approve":
		return "approved", nil
	case "request_changes":
		return "changes_requested", nil
	case "defer":
		return "deferred", nil
	case "resume":
		if currentStatus != "deferred" {
			return "", fmt.Errorf("只有已暂缓的项目才能取消暂缓（当前状态 %s）", currentStatus)
		}
		return "pending", nil
	case "comment":
		return currentStatus, nil
	default:
		return "", fmt.Errorf("不支持的审核操作 %q", action)
	}
}
