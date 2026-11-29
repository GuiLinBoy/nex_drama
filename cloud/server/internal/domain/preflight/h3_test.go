package preflight

import (
	"strings"
	"testing"
)

func TestH3PreflightCompileAndGuardrails(t *testing.T) {
	prompt := `subject_definitions:
<Subject 1> 老农 [C00001-A]

summary:
清晨麦田里老农抬头望向天空。

detailed_description:
0-4秒，[C00001-A] 站在 [S00001] 中望向远方。<Subject 1> (S1) 低声说：<d>[Chinese] 要变天了。</d>
4-8秒，镜头缓缓拉远，人物始终双唇闭合。

overall_soundscape:
清晨微风拂过麦浪的沙沙声与远处鸟鸣。

non_diegetic_music: N/A`

	rep := Evaluate(CheckInput{
		PromptText:  prompt,
		Genre:       "live-action",
		DurationSec: 8,
		Resolution:  "720P",
		Ratio:       "9:16",
		AudioMode:   "generate",
		References: []Reference{
			{Label: "C00001-A", Role: "reference"},
			{Label: "S00001", Role: "reference"},
		},
	})
	if !rep.Passed {
		t.Fatalf("expected valid prompt to pass, errors=%+v", rep.Errors)
	}
	if rep.EstimatePoints != 80 {
		t.Fatalf("got estimate %.2f, want 80", rep.EstimatePoints)
	}
	if !strings.Contains(rep.CompiledPrompt, "<Picture 1>") || !strings.Contains(rep.CompiledPrompt, "<Picture 2>") {
		t.Fatalf("labels were not compiled: %s", rep.CompiledPrompt)
	}

	// Unverified continuity placeholder & raw tag must fail
	bad := Evaluate(CheckInput{
		PromptText:  "{{承接定义：人物站位}} <Picture 1> 说话",
		Genre:       "live-action",
		DurationSec: 20,
		Resolution:  "1080P",
		AudioMode:   "generate",
	})
	if bad.Passed || len(bad.Errors) < 3 {
		t.Fatalf("expected >=3 errors, got passed=%v errors=%+v", bad.Passed, bad.Errors)
	}
}
