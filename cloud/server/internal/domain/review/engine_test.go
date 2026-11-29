package review

import "testing"

func TestReviewStageHashChainAndTransitions(t *testing.T) {
	if got := StageForKind("video_prompt"); got != 4 {
		t.Fatalf("StageForKind(video_prompt) = %d, want 4", got)
	}
	if got := StageForKind("final"); got != 6 {
		t.Fatalf("StageForKind(final) = %d, want 6", got)
	}

	h1 := DecisionHash(1, "", "req-1", "item-1", "approve", "ok", "fp-1", "u-admin")
	h2 := DecisionHash(2, h1, "req-2", "item-1", "comment", "note", "fp-1", "u-admin")
	h2Tampered := DecisionHash(2, h1, "req-2", "item-1", "comment", "tampered", "fp-1", "u-admin")
	if h1 == "" || h2 == "" || h1 == h2 {
		t.Fatalf("expected distinct non-empty hash chain values: h1=%q h2=%q", h1, h2)
	}
	if h2 == h2Tampered {
		t.Fatalf("hash chain failed to detect note modification")
	}

	next, err := NextStatus("pending", "defer")
	if err != nil || next != "deferred" {
		t.Fatalf("defer failed: next=%q err=%v", next, err)
	}
	next, err = NextStatus("deferred", "resume")
	if err != nil || next != "pending" {
		t.Fatalf("resume failed: next=%q err=%v", next, err)
	}
	if _, err := NextStatus("pending", "resume"); err == nil {
		t.Fatalf("expected error resuming non-deferred item")
	}
}
