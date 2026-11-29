package media

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var (
	reBlackDetect = regexp.MustCompile(`black_start:([\d.]+)\s+black_end:([\d.]+)`)
	reFreezeStart = regexp.MustCompile(`freeze_start:\s*([\d.]+)`)
	reEBULufs     = regexp.MustCompile(`I:\s+(-?[\d.]+)\s+LUFS`)
	reEBUPeak     = regexp.MustCompile(`Peak:\s+(-?[\d.]+)\s+dBFS`)
	reSSIMAll     = regexp.MustCompile(`All:([\d.]+)`)
)

// SelfCheckReport mirrors h3_colab/selfcheck.py: fast automated technical QA for every generated take.
type SelfCheckReport struct {
	Probe          *ProbeInfo   `json:"probe"`
	BlackRanges    [][2]float64 `json:"blackRanges"`
	FreezeStarts   []float64    `json:"freezeStarts"`
	LoudnessLUFS   *float64     `json:"loudnessLufs,omitempty"`
	TruePeakDBFS   *float64     `json:"truePeakDbfs,omitempty"`
	FirstFrameSSIM *float64     `json:"firstFrameSsim,omitempty"`
	SheetTimes     []float64    `json:"sheetTimes,omitempty"`
	AutoIssues     []string     `json:"autoIssues"`
	AutoPass       bool         `json:"autoPass"`
}

// SelfCheckVideo runs FFprobe + FFmpeg blackdetect/freezedetect/ebur128 + optional frame-0 SSIM check.
func (p *Processor) SelfCheckVideo(ctx context.Context, videoPath string, expectSec float64, expectW, expectH int, firstFramePath string) (*SelfCheckReport, error) {
	info, err := p.Probe(ctx, videoPath)
	if err != nil {
		return nil, err
	}
	rep := &SelfCheckReport{
		Probe:        info,
		BlackRanges:  [][2]float64{},
		FreezeStarts: []float64{},
		AutoIssues:   []string{},
	}

	args := []string{"-nostdin", "-hide_banner", "-nostats", "-i", videoPath,
		"-vf", "blackdetect=d=0.4:pix_th=0.10,freezedetect=n=0.003:d=1.5"}
	if info.AudioCodec != "" {
		args = append(args, "-af", "ebur128=peak=true")
	}
	args = append(args, "-f", "null", "-")

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, p.ffmpeg(), args...)
	cmd.Stderr = &stderr
	_ = cmd.Run()
	logTxt := stderr.String()

	for _, m := range reBlackDetect.FindAllStringSubmatch(logTxt, -1) {
		a, _ := strconv.ParseFloat(m[1], 64)
		b, _ := strconv.ParseFloat(m[2], 64)
		rep.BlackRanges = append(rep.BlackRanges, [2]float64{round2(a), round2(b)})
	}
	for _, m := range reFreezeStart.FindAllStringSubmatch(logTxt, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		rep.FreezeStarts = append(rep.FreezeStarts, round2(v))
	}
	if matches := reEBULufs.FindAllStringSubmatch(logTxt, -1); len(matches) > 0 {
		if v, err := strconv.ParseFloat(matches[len(matches)-1][1], 64); err == nil {
			rep.LoudnessLUFS = &v
		}
	}
	if matches := reEBUPeak.FindAllStringSubmatch(logTxt, -1); len(matches) > 0 {
		if v, err := strconv.ParseFloat(matches[len(matches)-1][1], 64); err == nil {
			rep.TruePeakDBFS = &v
		}
	}

	if firstFramePath != "" && info.Width > 0 && info.Height > 0 {
		if ssim, err := p.FirstFrameSSIM(ctx, videoPath, firstFramePath, info.Width, info.Height); err == nil {
			v := math.Round(ssim*10000) / 10000
			rep.FirstFrameSSIM = &v
			if v < 0.50 {
				rep.AutoIssues = append(rep.AutoIssues, fmt.Sprintf("首帧与参考图 SSIM=%.3f 偏低（<0.50）", v))
			}
		}
	}

	if expectW > 0 && expectH > 0 && (info.Width != expectW || info.Height != expectH) {
		rep.AutoIssues = append(rep.AutoIssues, fmt.Sprintf("分辨率 %dx%d ≠ 预期 %dx%d", info.Width, info.Height, expectW, expectH))
	}
	if expectSec > 0 && info.Duration+0.05 < expectSec {
		rep.AutoIssues = append(rep.AutoIssues, fmt.Sprintf("时长 %.2fs 短于计划 %.2fs", info.Duration, expectSec))
	}
	if info.AudioCodec == "" {
		rep.AutoIssues = append(rep.AutoIssues, "缺少音轨")
	}
	if len(rep.BlackRanges) > 0 {
		rep.AutoIssues = append(rep.AutoIssues, fmt.Sprintf("检测到 %d 处黑帧区间", len(rep.BlackRanges)))
	}
	if len(rep.FreezeStarts) > 0 {
		rep.AutoIssues = append(rep.AutoIssues, fmt.Sprintf("检测到 %d 处冻帧起点", len(rep.FreezeStarts)))
	}
	rep.AutoPass = len(rep.AutoIssues) == 0
	return rep, nil
}

// FirstFrameSSIM measures frame-0 similarity against a target first-frame reference image.
func (p *Processor) FirstFrameSSIM(ctx context.Context, videoPath, refImagePath string, w, h int) (float64, error) {
	filter := fmt.Sprintf(
		"[0:v]trim=end_frame=1,setpts=PTS-STARTPTS,scale=%d:%d[a];[1:v]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d[b];[a][b]ssim",
		w, h, w, h, w, h,
	)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, p.ffmpeg(),
		"-nostdin", "-hide_banner", "-nostats",
		"-i", videoPath, "-i", refImagePath,
		"-filter_complex", filter, "-f", "null", "-")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("ssim failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	matches := reSSIMAll.FindAllStringSubmatch(stderr.String(), -1)
	if len(matches) == 0 {
		return 0, fmt.Errorf("ssim score missing in ffmpeg output")
	}
	return strconv.ParseFloat(matches[len(matches)-1][1], 64)
}

// GenerateReviewSheet renders a 4x2 (8-frame) high-resolution JPEG contact sheet (matching h3_colab/review_sheet.sh)
// so reviewers can inspect direction, props, hats, and unwanted markings at a glance.
func (p *Processor) GenerateReviewSheet(ctx context.Context, videoPath, outJPG string, tileWidth int) ([]float64, *ProbeInfo, error) {
	info, err := p.Probe(ctx, videoPath)
	if err != nil {
		return nil, nil, err
	}
	if tileWidth <= 0 {
		tileWidth = 480
	}
	dur := info.Duration
	if dur <= 0.1 {
		dur = 1.0
	}
	const count = 8
	times := make([]float64, count)
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}
	var filt strings.Builder
	for i := 0; i < count; i++ {
		t := 0.05 + float64(i)*(dur-0.1)/float64(count-1)
		if t > dur-0.05 {
			t = math.Max(0, dur-0.05)
		}
		if t < 0 {
			t = 0
		}
		times[i] = round2(t)
		args = append(args, "-ss", fmt.Sprintf("%.2f", times[i]), "-i", videoPath)
		fmt.Fprintf(&filt, "[%d:v]trim=end_frame=1,scale=%d:-2,setsar=1[f%d];", i, tileWidth, i)
	}
	filt.WriteString("[f0][f1][f2][f3][f4][f5][f6][f7]xstack=inputs=8:layout=0_0|w0_0|w0+w1_0|w0+w1+w2_0|0_h0|w0_h0|w0+w1_h0|w0+w1+w2_h0")
	args = append(args, "-filter_complex", filt.String(), "-frames:v", "1", "-q:v", "3", outJPG)

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, p.ffmpeg(), args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, nil, fmt.Errorf("review sheet failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	sheetProbe, _ := p.Probe(ctx, outJPG)
	return times, sheetProbe, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
