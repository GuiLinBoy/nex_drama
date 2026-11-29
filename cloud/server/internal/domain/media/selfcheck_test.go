package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSelfCheckAndReviewSheet(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed in PATH")
	}
	tmp := t.TempDir()
	vid := filepath.Join(tmp, "sample.mp4")
	ref := filepath.Join(tmp, "first.png")
	sheet := filepath.Join(tmp, "sheet.jpg")

	// Generate a clean 2s 640x360 test video with sine audio
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", vid)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test video: %v (%s)", err, string(out))
	}

	// Extract exact frame 0 to verify high SSIM
	cmdRef := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-i", vid, "-frames:v", "1", ref)
	if out, err := cmdRef.CombinedOutput(); err != nil {
		t.Fatalf("extract ref frame: %v (%s)", err, string(out))
	}

	proc := &Processor{}
	rep, err := proc.SelfCheckVideo(context.Background(), vid, 2.0, 640, 360, ref)
	if err != nil {
		t.Fatalf("SelfCheckVideo failed: %v", err)
	}
	if !rep.AutoPass {
		t.Fatalf("expected AutoPass=true, issues=%v", rep.AutoIssues)
	}
	if rep.FirstFrameSSIM == nil || *rep.FirstFrameSSIM < 0.90 {
		t.Fatalf("expected high first-frame SSIM, got %v", rep.FirstFrameSSIM)
	}
	if rep.LoudnessLUFS == nil {
		t.Fatalf("expected loudness LUFS measurement")
	}

	times, sp, err := proc.GenerateReviewSheet(context.Background(), vid, sheet, 240)
	if err != nil {
		t.Fatalf("GenerateReviewSheet failed: %v", err)
	}
	if len(times) != 8 {
		t.Fatalf("expected 8 timestamps, got %d", len(times))
	}
	fi, err := os.Stat(sheet)
	if err != nil || fi.Size() < 1000 {
		t.Fatalf("review sheet missing or too small: err=%v", err)
	}
	if sp == nil || sp.Width != 960 {
		t.Fatalf("expected 4x240=960px wide review sheet, got %+v", sp)
	}
}
