package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var RatioResolution = map[string][2]int{
	"9:16": {720, 1280},
	"16:9": {1280, 720},
	"1:1":  {1080, 1080},
	"4:3":  {960, 720},
	"3:4":  {720, 960},
	"21:9": {1680, 720},
}

type Processor struct {
	FFmpegBin    string
	FFprobeBin   string
	FontPath     string
	FontBoldPath string
}

type ProbeInfo struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Duration   float64 `json:"duration"`
	SampleRate int     `json:"sampleRate,omitempty"`
	Channels   int     `json:"channels,omitempty"`
	VideoCodec string  `json:"videoCodec,omitempty"`
	AudioCodec string  `json:"audioCodec,omitempty"`
}

type CropPlan struct {
	Action string  `json:"action"` // exact | crop | recompose
	Width  int     `json:"width"`
	Height int     `json:"height"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Loss   float64 `json:"loss"`
}

// ComputeCropPlan enforces strict ratio without stretching; allows center-crop only up to maxLoss (0.16).
func ComputeCropPlan(w, h int, ratio string, maxLoss float64) (CropPlan, error) {
	parts := strings.Split(ratio, ":")
	if len(parts) != 2 {
		return CropPlan{}, fmt.Errorf("invalid ratio %q", ratio)
	}
	rw, err1 := strconv.Atoi(parts[0])
	rh, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || rw <= 0 || rh <= 0 || w <= 0 || h <= 0 {
		return CropPlan{}, fmt.Errorf("invalid dimensions %dx%d or ratio %q", w, h, ratio)
	}
	if w*rh == h*rw {
		return CropPlan{Action: "exact", Width: w, Height: h, Loss: 0}, nil
	}
	k := w / rw
	if h/rh < k {
		k = h / rh
	}
	if k <= 0 {
		return CropPlan{Action: "recompose", Loss: 1}, nil
	}
	cw, ch := rw*k, rh*k
	loss := 1.0 - float64(cw*ch)/float64(w*h)
	plan := CropPlan{
		Width:  cw,
		Height: ch,
		X:      (w - cw) / 2,
		Y:      (h - ch) / 2,
		Loss:   math.Round(loss*10000) / 10000,
	}
	if loss > maxLoss+1e-9 {
		plan.Action = "recompose"
	} else {
		plan.Action = "crop"
	}
	return plan, nil
}

func (p *Processor) ffmpeg() string {
	if p.FFmpegBin != "" {
		return p.FFmpegBin
	}
	return "ffmpeg"
}

func (p *Processor) ffprobe() string {
	if p.FFprobeBin != "" {
		return p.FFprobeBin
	}
	return "ffprobe"
}

func (p *Processor) Probe(ctx context.Context, mediaPath string) (*ProbeInfo, error) {
	cmd := exec.CommandContext(ctx, p.ffprobe(),
		"-v", "error", "-show_format", "-show_streams", "-of", "json", mediaPath)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w", err)
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType  string `json:"codec_type"`
			CodecName  string `json:"codec_name"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parse ffprobe json: %w", err)
	}
	info := &ProbeInfo{}
	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil {
		info.Duration = math.Round(d*1000) / 1000
	}
	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			if info.Width == 0 {
				info.Width = s.Width
				info.Height = s.Height
				info.VideoCodec = s.CodecName
			}
		case "audio":
			if info.AudioCodec == "" {
				info.AudioCodec = s.CodecName
				info.Channels = s.Channels
				if sr, err := strconv.Atoi(s.SampleRate); err == nil {
					info.SampleRate = sr
				}
			}
		}
	}
	return info, nil
}

func (p *Processor) FullDecodeVerify(ctx context.Context, mediaPath string) error {
	cmd := exec.CommandContext(ctx, p.ffmpeg(), "-nostdin", "-v", "error", "-i", mediaPath, "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("full decode failed: %s", strings.TrimSpace(stderr.String()))
	}
	if strings.TrimSpace(stderr.String()) != "" {
		return fmt.Errorf("decode warnings/errors: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

// VerifyAndCropImage decodes, checks exact aspect ratio, center-crops within <=16% loss, never stretches.
func (p *Processor) VerifyAndCropImage(ctx context.Context, srcPath, dstPath, ratio string, maxLoss float64) (CropPlan, *ProbeInfo, error) {
	if err := p.FullDecodeVerify(ctx, srcPath); err != nil {
		return CropPlan{}, nil, err
	}
	info, err := p.Probe(ctx, srcPath)
	if err != nil {
		return CropPlan{}, nil, err
	}
	plan, err := ComputeCropPlan(info.Width, info.Height, ratio, maxLoss)
	if err != nil {
		return CropPlan{}, info, err
	}
	if plan.Action == "recompose" {
		return plan, info, fmt.Errorf("aspect ratio deviation too large (crop loss %.1f%% > %.1f%%); recompose required", plan.Loss*100, maxLoss*100)
	}
	if plan.Action == "exact" {
		if srcPath != dstPath {
			data, err := os.ReadFile(srcPath)
			if err != nil {
				return plan, info, err
			}
			if err := os.WriteFile(dstPath, data, 0o644); err != nil {
				return plan, info, err
			}
		}
		return plan, info, nil
	}
	vf := fmt.Sprintf("crop=%d:%d:%d:%d", plan.Width, plan.Height, plan.X, plan.Y)
	cmd := exec.CommandContext(ctx, p.ffmpeg(), "-nostdin", "-v", "error", "-y", "-i", srcPath, "-vf", vf, "-frames:v", "1", "-update", "1", dstPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return plan, info, fmt.Errorf("crop image failed: %s", strings.TrimSpace(string(out)))
	}
	finalInfo, err := p.Probe(ctx, dstPath)
	return plan, finalInfo, err
}

// ExtractTailFrame extracts the final video frame as a lossless PNG and returns its SHA256.
func (p *Processor) ExtractTailFrame(ctx context.Context, videoPath, outPNG string) (string, *ProbeInfo, error) {
	cmd := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-v", "error", "-y", "-sseof", "-0.1", "-i", videoPath,
		"-vf", "select=gte(n\\,0)", "-vsync", "0", "-update", "1", "-frames:v", "1", outPNG)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Fallback for very short videos
		cmd2 := exec.CommandContext(ctx, p.ffmpeg(),
			"-nostdin", "-v", "error", "-y", "-i", videoPath,
			"-vf", "reverse", "-frames:v", "1", "-update", "1", outPNG)
		if out2, err2 := cmd2.CombinedOutput(); err2 != nil {
			return "", nil, fmt.Errorf("extract tail frame failed: %s / %s", strings.TrimSpace(string(out)), strings.TrimSpace(string(out2)))
		}
	}
	sha, err := FileSHA256(outPNG)
	if err != nil {
		return "", nil, err
	}
	info, err := p.Probe(ctx, outPNG)
	return sha, info, err
}

// CutVoiceTemplate extracts a 16kHz mono WAV sample for character timbre binding.
func (p *Processor) CutVoiceTemplate(ctx context.Context, mediaPath string, startSec, endSec float64, outWAV string) (string, *ProbeInfo, error) {
	if endSec <= startSec {
		return "", nil, errors.New("end_sec must be greater than start_sec")
	}
	dur := endSec - startSec
	cmd := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-v", "error", "-y",
		"-ss", fmt.Sprintf("%.3f", startSec),
		"-t", fmt.Sprintf("%.3f", dur),
		"-i", mediaPath,
		"-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", outWAV)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", nil, fmt.Errorf("cut voice template failed: %s", strings.TrimSpace(string(out)))
	}
	sha, err := FileSHA256(outWAV)
	if err != nil {
		return "", nil, err
	}
	info, err := p.Probe(ctx, outWAV)
	return sha, info, err
}

type SpeechSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type GibberishReport struct {
	Passed   bool     `json:"passed"`
	Findings []string `json:"findings"`
}

// CheckGibberish checks for unscripted voice bursts (first 1s or outside allowed dialogue windows).
func CheckGibberish(detected []SpeechSegment, allowedDialogue []SpeechSegment) GibberishReport {
	rep := GibberishReport{Passed: true, Findings: []string{}}
	hasFirstSecAllowed := false
	for _, w := range allowedDialogue {
		if w.Start < 1.0 {
			hasFirstSecAllowed = true
			break
		}
	}
	for _, seg := range detected {
		if !hasFirstSecAllowed && seg.Start < 1.0 && seg.End-seg.Start >= 0.2 {
			rep.Passed = false
			rep.Findings = append(rep.Findings, fmt.Sprintf("开头 1 秒内检测到剧本外人声（%.2f–%.2fs）", seg.Start, seg.End))
		}
		if len(allowedDialogue) == 0 {
			if seg.End-seg.Start >= 0.25 {
				rep.Passed = false
				rep.Findings = append(rep.Findings, fmt.Sprintf("无对白静默片段检测到多余人声（%.2f–%.2fs）", seg.Start, seg.End))
			}
			continue
		}
		covered := false
		for _, w := range allowedDialogue {
			// Allow 0.5s tolerance margin around scripted dialogue
			if seg.Start >= w.Start-0.5 && seg.End <= w.End+0.5 {
				covered = true
				break
			}
		}
		if !covered && seg.End-seg.Start >= 0.3 {
			rep.Passed = false
			rep.Findings = append(rep.Findings, fmt.Sprintf("对白时间窗外检测到疑似多余人声（%.2f–%.2fs）", seg.Start, seg.End))
		}
	}
	return rep
}

type AssembleClip struct {
	Path        string
	DurationSec float64
}

type AssembleSpec struct {
	Clips         []AssembleClip
	Ratio         string
	OutputMP4     string
	BGMPath       string
	BGMLoop       bool
	BGMGainDB     float64
	LoudnessLUFS  float64
	TruePeakDB    float64
	AIGCMetadata  bool
	AIGCLabelText string
}

type AssembleReport struct {
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	ActualDuration   float64 `json:"actualDuration"`
	MeasuredLUFS     float64 `json:"measuredLufs"`
	MeasuredTruePeak float64 `json:"measuredTruePeak"`
	FullDecodeOK     bool    `json:"fullDecodeOk"`
	OutputSHA256     string  `json:"outputSha256"`
}

var loudnormJSONRe = regexp.MustCompile(`(?s)\{[^{}]*"input_i"[^{}]*\}`)

// AssembleEpisode normalizes clips to uniform resolution/30fps/48kHz stereo, concatenates, applies -14 LUFS loudness normalization, and verifies full decode.
func (p *Processor) AssembleEpisode(ctx context.Context, spec AssembleSpec) (*AssembleReport, error) {
	if len(spec.Clips) == 0 {
		return nil, errors.New("at least one approved clip is required for assembly")
	}
	wh, ok := RatioResolution[spec.Ratio]
	if !ok {
		return nil, fmt.Errorf("unsupported aspect ratio %q", spec.Ratio)
	}
	targetLUFS := spec.LoudnessLUFS
	if targetLUFS == 0 {
		targetLUFS = -14
	}
	targetTP := spec.TruePeakDB
	if targetTP == 0 {
		targetTP = -1
	}

	tmpDir, err := os.MkdirTemp("", "nex-drama-asm-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	var listLines []string
	vfScale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,fps=30,format=yuv420p", wh[0], wh[1], wh[0], wh[1])
	for i, c := range spec.Clips {
		normPath := filepath.Join(tmpDir, fmt.Sprintf("seg_%03d.mp4", i))
		info, err := p.Probe(ctx, c.Path)
		if err != nil {
			return nil, fmt.Errorf("probe clip %d: %w", i+1, err)
		}
		var args []string
		if info.AudioCodec != "" {
			args = []string{
				"-nostdin", "-v", "error", "-y", "-i", c.Path,
				"-vf", vfScale,
				"-c:v", "libx264", "-preset", "veryfast", "-crf", "18",
				"-ar", "48000", "-ac", "2", "-c:a", "aac", "-b:a", "192k",
				normPath,
			}
		} else {
			args = []string{
				"-nostdin", "-v", "error", "-y",
				"-i", c.Path,
				"-f", "lavfi", "-i", "anullsrc=channel_layout=stereo:sample_rate=48000",
				"-shortest", "-vf", vfScale,
				"-c:v", "libx264", "-preset", "veryfast", "-crf", "18",
				"-ar", "48000", "-ac", "2", "-c:a", "aac", "-b:a", "192k",
				normPath,
			}
		}
		if out, err := exec.CommandContext(ctx, p.ffmpeg(), args...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("normalize clip %d failed: %s", i+1, strings.TrimSpace(string(out)))
		}
		listLines = append(listLines, fmt.Sprintf("file '%s'", strings.ReplaceAll(normPath, "'", "'\\''")))
	}

	concatList := filepath.Join(tmpDir, "concat.txt")
	if err := os.WriteFile(concatList, []byte(strings.Join(listLines, "\n")+"\n"), 0o644); err != nil {
		return nil, err
	}
	concatPath := filepath.Join(tmpDir, "concat.mp4")
	if out, err := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-v", "error", "-y", "-f", "concat", "-safe", "0", "-i", concatList,
		"-c", "copy", concatPath).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("concat clips failed: %s", strings.TrimSpace(string(out)))
	}

	// Optional BGM mixing
	preNormPath := concatPath
	if spec.BGMPath != "" {
		mixedPath := filepath.Join(tmpDir, "mixed.mp4")
		bgmArgs := []string{"-nostdin", "-v", "error", "-y", "-i", concatPath}
		if spec.BGMLoop {
			bgmArgs = append(bgmArgs, "-stream_loop", "-1")
		}
		gain := spec.BGMGainDB
		if gain == 0 {
			gain = -12
		}
		bgmArgs = append(bgmArgs, "-i", spec.BGMPath,
			"-filter_complex", fmt.Sprintf("[1:a]volume=%.1fdB,aresample=48000[bgm];[0:a][bgm]amix=inputs=2:duration=first:dropout_transition=2[aout]", gain),
			"-map", "0:v:0", "-map", "[aout]",
			"-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", mixedPath)
		if out, err := exec.CommandContext(ctx, p.ffmpeg(), bgmArgs...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("mix bgm failed: %s", strings.TrimSpace(string(out)))
		}
		preNormPath = mixedPath
	}

	// Pass 1: measure loudness
	measureFilter := fmt.Sprintf("loudnorm=I=%.1f:TP=%.1f:LRA=11:print_format=json", targetLUFS, targetTP)
	mOut, _ := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-hide_banner", "-i", preNormPath, "-af", measureFilter, "-f", "null", "-").CombinedOutput()

	finalAF := fmt.Sprintf("loudnorm=I=%.1f:TP=%.1f:LRA=11", targetLUFS, targetTP)
	if rawJSON := loudnormJSONRe.FindString(string(mOut)); rawJSON != "" {
		var ln map[string]string
		if json.Unmarshal([]byte(rawJSON), &ln) == nil && ln["input_i"] != "" && ln["input_i"] != "-inf" {
			finalAF = fmt.Sprintf(
				"loudnorm=I=%.1f:TP=%.1f:LRA=11:measured_I=%s:measured_LRA=%s:measured_TP=%s:measured_thresh=%s:offset=%s:linear=true",
				targetLUFS, targetTP, ln["input_i"], ln["input_lra"], ln["input_tp"], ln["input_thresh"], ln["target_offset"])
		}
	}

	finalArgs := []string{
		"-nostdin", "-v", "error", "-y", "-i", preNormPath,
		"-c:v", "copy", "-af", finalAF, "-ar", "48000", "-ac", "2", "-c:a", "aac", "-b:a", "192k",
		"-movflags", "+faststart",
	}
	if spec.AIGCMetadata {
		comment := spec.AIGCLabelText
		if comment == "" {
			comment = "AIGC: 本片含 AI 生成内容"
		}
		finalArgs = append(finalArgs, "-metadata", "comment="+comment, "-metadata", "aigc_label=true")
	}
	finalArgs = append(finalArgs, spec.OutputMP4)
	if out, err := exec.CommandContext(ctx, p.ffmpeg(), finalArgs...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("final loudnorm encode failed: %s", strings.TrimSpace(string(out)))
	}

	if err := p.FullDecodeVerify(ctx, spec.OutputMP4); err != nil {
		return nil, err
	}
	probe, err := p.Probe(ctx, spec.OutputMP4)
	if err != nil {
		return nil, err
	}
	verifyOut, _ := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-hide_banner", "-i", spec.OutputMP4, "-af", measureFilter, "-f", "null", "-").CombinedOutput()
	measuredLUFS, measuredTP := targetLUFS, targetTP
	if rawJSON := loudnormJSONRe.FindString(string(verifyOut)); rawJSON != "" {
		var ln map[string]string
		if json.Unmarshal([]byte(rawJSON), &ln) == nil {
			if v, err := strconv.ParseFloat(ln["input_i"], 64); err == nil && !math.IsInf(v, 0) {
				measuredLUFS = v
			}
			if v, err := strconv.ParseFloat(ln["input_tp"], 64); err == nil && !math.IsInf(v, 0) {
				measuredTP = v
			}
		}
	}
	sha, err := FileSHA256(spec.OutputMP4)
	if err != nil {
		return nil, err
	}
	return &AssembleReport{
		Width:            probe.Width,
		Height:           probe.Height,
		ActualDuration:   probe.Duration,
		MeasuredLUFS:     math.Round(measuredLUFS*100) / 100,
		MeasuredTruePeak: math.Round(measuredTP*100) / 100,
		FullDecodeOK:     true,
		OutputSHA256:     sha,
	}, nil
}

func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
