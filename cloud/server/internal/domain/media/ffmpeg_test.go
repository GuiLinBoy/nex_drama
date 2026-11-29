package media

import "testing"

func TestCropPlanAndGibberishCheck(t *testing.T) {
	exact, err := ComputeCropPlan(720, 1280, "9:16", 0.16)
	if err != nil || exact.Action != "exact" {
		t.Fatalf("expected exact, got %+v err=%v", exact, err)
	}
	// GPT 1024x1536 -> 9:16 center crop (864x1536), loss = 15.625% <= 16%
	crop, err := ComputeCropPlan(1024, 1536, "9:16", 0.16)
	if err != nil || crop.Action != "crop" || crop.Width != 864 || crop.Height != 1536 {
		t.Fatalf("expected valid crop, got %+v err=%v", crop, err)
	}
	// 16:9 image into 9:16 -> way over 16% loss -> recompose
	bad, err := ComputeCropPlan(1280, 720, "9:16", 0.16)
	if err != nil || bad.Action != "recompose" {
		t.Fatalf("expected recompose, got %+v err=%v", bad, err)
	}

	gib := CheckGibberish(
		[]SpeechSegment{{Start: 0.1, End: 0.7}, {Start: 3.0, End: 4.5}},
		[]SpeechSegment{{Start: 2.8, End: 4.6}},
	)
	if gib.Passed || len(gib.Findings) < 1 {
		t.Fatalf("expected gibberish finding, got %+v", gib)
	}
}
