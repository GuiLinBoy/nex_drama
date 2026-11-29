package preflight

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// PointsPerSecond estimates per-second generation cost by standard video resolution tier.
var PointsPerSecond = map[string]float64{
	"480P":  5,
	"720P":  10,
	"768P":  10,
	"1080P": 19,
	"2K":    20,
	"4K":    22,
}

var (
	labelPattern      = regexp.MustCompile(`\[((?:[A-Z]\d{5}(?:-[A-Z]+)?)|(?:Clip\d+-尾帧)|(?:[^\[\]\s]{1,24}参考))\]`)
	rawMediaTagRe     = regexp.MustCompile(`(?i)<\s*(?:Picture|Video|Audio)\s*\d+\s*>|(?:图|图片)\s*\d+|@图片?\d+|<Image\s*\d+>`)
	continuityRe      = regexp.MustCompile(`(?s)\{\{(承接定义|承接开场)(·已核对)?：(.*?)\}\}`)
	dialogueRe        = regexp.MustCompile(`(?s)<d>(.*?)</d>`)
	langPrefixRe      = regexp.MustCompile(`^\s*\[[^\]]+\]\s*`)
	endPunctRe        = regexp.MustCompile(`[。？！.?!]\s*$`)
	silenceDeclRe     = regexp.MustCompile(`(?i)\bsilently\b|No one speaks|无人(?:说话|讲话|开口)|没有人(?:说话|讲话)|全程无(?:对白|台词)|双唇闭合`)
	soundscapeRe      = regexp.MustCompile(`(?s)overall_soundscape:\s*(.*?)(?:\n\s*\n|non_diegetic_music:|$)`)
	negNarrationRe    = regexp.MustCompile(`(?i)\bno\s+narrator\b|(?:禁止|不要|不允许|不需要|无需|不得|不)(?:生成|添加|出现|加入|使用|有)?(?:任何)?旁白|无旁白`)
	posNarrationRe    = regexp.MustCompile(`(?i)\bnarrator\b|旁白`)
	timeRangeRe       = regexp.MustCompile(`(?:\D|^)(\d+(?:\.\d+)?)\s*[—–~-]\s*(\d+(?:\.\d+)?)\s*秒`)
	residueRe         = regexp.MustCompile(`(?i)\b(?:assets\.json|clips\.json|pipeline_state|attempt-\d{3}|codex_cli)\b`)
	liveFaceColorRe   = regexp.MustCompile(`脸色发青|面色发青|发青泛红|面色惨白|脸色发紫`)
	postDialogueMeta  = regexp.MustCompile(`(?i)(?:再|再次|重新|重复).{0,12}?(?:说|念|讲|读)(?:出|完)?(?:一|1)(?:次|遍)|对白(?:时段|时间|窗口).{0,12}?(?:窗口|可用|时长|不是|不代表)|提前说完的余下时间|不拖长尾音`)
	negVisualPitfall  = regexp.MustCompile(`(?i)(?:没有|无|不要)(?:天线|战车|坦克|飞机|马车|人群|标志|条纹|漂浮物)|\bno\s+music\b`)
	filmGrainPitfall  = regexp.MustCompile(`(?i)胶片颗粒|film\s+grain`)
	forbiddenSymRules = []struct {
		re  *regexp.Regexp
		why string
	}{
		{regexp.MustCompile(`…|\.\.\.|——|--`), "对白含省略号或破折号，建议改用逗号"},
		{regexp.MustCompile(`[~～]`), "对白含波浪号（~），H3 指南建议移除"},
		{regexp.MustCompile(`[!！?？]{2,}`), "对白含连续感叹号/问号，建议只保留单个标点"},
		{regexp.MustCompile(`[（(][^）)]*[）)]`), "对白 <d> 内含括号舞台指示，可能被直接朗读，请移到 <d> 外部"},
		{regexp.MustCompile(`<#[\d.]+#>`), "含 Speech 停顿标签，非 H3 语法"},
	}
)

type Reference struct {
	Label       string  `json:"label"`
	Role        string  `json:"role"` // reference | first_frame | last_frame | reference_audio | reference_video
	MediaID     string  `json:"mediaId,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

type CheckInput struct {
	PromptText      string      `json:"promptText"`
	Genre           string      `json:"genre"`
	DurationSec     int         `json:"durationSec"`
	Resolution      string      `json:"resolution"`
	Ratio           string      `json:"ratio"`
	GenMode         string      `json:"genMode,omitempty"` // r2v | i2v | flf
	AudioMode       string      `json:"audioMode"`         // generate | mute
	HasContinueFrom bool        `json:"hasContinueFrom"`
	References      []Reference `json:"references"`
}

type Finding struct {
	Group    string `json:"group"`
	Severity string `json:"severity"` // error | warning
	Message  string `json:"message"`
}

type Report struct {
	Passed         bool              `json:"passed"`
	EstimatePoints float64           `json:"estimatePoints"`
	Mode           string            `json:"mode"` // full_reference | first_last_frame | text_to_video
	CompiledPrompt string            `json:"compiledPrompt"`
	LabelMapping   map[string]string `json:"labelMapping"`
	Errors         []Finding         `json:"errors"`
	Warnings       []Finding         `json:"warnings"`
	GroupStatus    map[string]string `json:"groupStatus"` // pass | warn | fail
}

// Evaluate runs the ported 13-group H3 execution preflight check and compiles [LABEL] tags.
func Evaluate(in CheckInput) Report {
	rep := Report{
		LabelMapping: map[string]string{},
		Errors:       []Finding{},
		Warnings:     []Finding{},
		GroupStatus:  map[string]string{},
	}
	groups := []string{
		"request", "source_mapping", "references", "structure",
		"dialogue", "audio_binding", "timing", "silence",
		"soundscape", "continuity", "residue",
	}
	for _, g := range groups {
		rep.GroupStatus[g] = "pass"
	}
	addErr := func(group, msg string) {
		rep.Errors = append(rep.Errors, Finding{Group: group, Severity: "error", Message: msg})
		rep.GroupStatus[group] = "fail"
	}
	addWarn := func(group, msg string) {
		rep.Warnings = append(rep.Warnings, Finding{Group: group, Severity: "warning", Message: msg})
		if rep.GroupStatus[group] == "pass" {
			rep.GroupStatus[group] = "warn"
		}
	}

	// 1. Request parameters & pricing
	if in.DurationSec < 4 || in.DurationSec > 15 {
		addErr("request", fmt.Sprintf("片段时长必须在 4–15 整数秒内（当前 %d 秒）", in.DurationSec))
	}
	pps, ok := PointsPerSecond[in.Resolution]
	if !ok {
		addErr("request", fmt.Sprintf("不支持的视频分辨率 %q（可选 480P/720P/1080P/2K/4K）", in.Resolution))
	} else if in.DurationSec > 0 {
		rep.EstimatePoints = math.Round(pps*float64(in.DurationSec)*100) / 100
	}
	body := strings.TrimSpace(in.PromptText)
	if body == "" {
		addErr("request", "视频提示词为空")
	} else if len([]rune(body)) > 7000 {
		addErr("request", fmt.Sprintf("视频提示词超过 7000 字符上限（当前 %d）", len([]rune(body))))
	}

	// 2. Reference slots & mode detection
	var refImages, frameSlots, refAudios, refVideos int
	refByLabel := map[string]Reference{}
	for _, r := range in.References {
		refByLabel[r.Label] = r
		switch r.Role {
		case "reference", "composition", "":
			refImages++
		case "first_frame", "last_frame":
			frameSlots++
		case "reference_audio":
			refAudios++
			if r.DurationSec > 5.0 {
				addWarn("audio_binding", fmt.Sprintf("参考音色 %s 时长 %.1fs，超过建议上限 5.0s（易引发开头乱语）", r.Label, r.DurationSec))
			}
		case "reference_video":
			refVideos++
		default:
			addErr("references", fmt.Sprintf("不支持的参考角色 %q（%s）", r.Role, r.Label))
		}
	}
	if frameSlots > 0 && refImages > 0 {
		addErr("references", "不允许同时混用首尾帧（first_frame/last_frame）与全能参考图（reference）")
	}
	if in.GenMode == "i2v" {
		hasFirst := false
		for _, r := range in.References {
			if r.Role == "first_frame" {
				hasFirst = true
			}
		}
		if !hasFirst {
			addErr("references", "严格首帧模式（i2v）必须绑定首帧图片")
		}
	}
	if in.GenMode == "flf" {
		hasFirst, hasLast := false, false
		for _, r := range in.References {
			if r.Role == "first_frame" {
				hasFirst = true
			}
			if r.Role == "last_frame" {
				hasLast = true
			}
		}
		if !hasFirst || !hasLast {
			addErr("references", "首尾帧模式（flf）必须同时绑定首帧与尾帧图片")
		}
	}
	if refImages > 9 {
		addErr("references", fmt.Sprintf("全能参考图最多 9 张（当前 %d 张）", refImages))
	}
	if refAudios > 3 {
		addErr("references", fmt.Sprintf("参考音频最多 3 段（当前 %d 段）", refAudios))
	}
	switch {
	case frameSlots > 0:
		rep.Mode = "first_last_frame"
	case refImages > 0 || refAudios > 0 || refVideos > 0:
		rep.Mode = "full_reference"
	default:
		rep.Mode = "text_to_video"
	}

	// 3. Continuity markers & stripping
	contMatches := continuityRe.FindAllStringSubmatch(body, -1)
	for _, m := range contMatches {
		if m[2] == "" {
			addErr("continuity", fmt.Sprintf("存在尚未核对真实尾帧的承接占位符 {{%s：...}}，核对尾帧后请确认或移除占位标记", m[1]))
		}
	}
	if in.HasContinueFrom && len(in.References) == 0 {
		addWarn("continuity", "该片段标记了上游承接（continue_from），但尚未挂载尾帧或参考图")
	}
	stripped := continuityRe.ReplaceAllStringFunc(body, func(match string) string {
		parts := continuityRe.FindStringSubmatch(match)
		if len(parts) == 4 {
			return strings.TrimSpace(parts[3])
		}
		return match
	})

	// 4. Raw tag check & [LABEL] compilation
	if rawMediaTagRe.MatchString(stripped) {
		addErr("source_mapping", "源提示词不应手写 <Picture N> / 图N 原始编号，请改用 [C00001-A] / [S00001] 等稳定素材标签")
	}
	picIdx, audIdx, vidIdx := 0, 0, 0
	for _, r := range in.References {
		switch r.Role {
		case "reference_audio":
			audIdx++
			rep.LabelMapping[r.Label] = fmt.Sprintf("<Audio %d>", audIdx)
		case "reference_video":
			vidIdx++
			rep.LabelMapping[r.Label] = fmt.Sprintf("<Video %d>", vidIdx)
		default:
			picIdx++
			rep.LabelMapping[r.Label] = fmt.Sprintf("<Picture %d>", picIdx)
		}
	}
	usedLabels := map[string]bool{}
	compiled := labelPattern.ReplaceAllStringFunc(stripped, func(token string) string {
		label := token[1 : len(token)-1]
		usedLabels[label] = true
		if mapped, ok := rep.LabelMapping[label]; ok {
			return mapped
		}
		addErr("source_mapping", fmt.Sprintf("提示词引用了未挂载的素材标签 [%s]", label))
		return token
	})
	for _, r := range in.References {
		if !usedLabels[r.Label] && r.Role != "first_frame" && r.Role != "last_frame" {
			addWarn("references", fmt.Sprintf("已挂载参考素材 [%s]，但提示词正文未引用它", r.Label))
		}
	}
	rep.CompiledPrompt = compiled

	// 5. Section structure check
	if rep.Mode == "full_reference" {
		if !strings.Contains(body, "detailed_description:") && !strings.Contains(body, "integrated_multimodal_description:") {
			addWarn("structure", "缺少 detailed_description 或 integrated_multimodal_description 结构段")
		}
		if strings.Contains(body, "subject_definitions:") {
			for _, req := range []string{"summary:", "detailed_description:", "overall_soundscape:"} {
				if !strings.Contains(body, req) {
					addWarn("structure", fmt.Sprintf("全参考六段式结构缺少 %s 段", req))
				}
			}
		}
	} else {
		if !strings.Contains(body, "integrated_multimodal_description:") && !strings.Contains(body, "detailed_description:") {
			addWarn("structure", "建议包含 integrated_multimodal_description 与 overall_soundscape 标准分段")
		}
	}

	// 6. Dialogue rules
	dialogues := dialogueRe.FindAllStringSubmatch(body, -1)
	if strings.Count(body, "<d>") != strings.Count(body, "</d>") {
		addErr("dialogue", "<d> 与 </d> 对白标签未闭合")
	}
	for i, d := range dialogues {
		line := strings.TrimSpace(langPrefixRe.ReplaceAllString(d[1], ""))
		if line == "" {
			addErr("dialogue", fmt.Sprintf("第 %d 句对白内容为空", i+1))
			continue
		}
		if !strings.Contains(line, "<cutoff>") && !endPunctRe.MatchString(line) {
			addWarn("dialogue", fmt.Sprintf("第 %d 句对白未以 。？！ 结尾，可能影响断句收口", i+1))
		}
		for _, rule := range forbiddenSymRules {
			if rule.re.MatchString(line) {
				addWarn("dialogue", fmt.Sprintf("第 %d 句对白：%s", i+1, rule.why))
			}
		}
	}
	if postDialogueMeta.MatchString(body) {
		addWarn("dialogue", "检测到对白后元指令（如“再说一遍/对白时段”），易导致 H3 重复朗读")
	}

	// 7. Silence & anti-gibberish checks
	hasPeople := strings.Contains(body, "<Subject")
	if !hasPeople {
		for _, r := range in.References {
			if strings.HasPrefix(r.Label, "C") && len(r.Label) >= 6 {
				hasPeople = true
				break
			}
		}
	}
	if hasPeople && len(dialogues) == 0 && !silenceDeclRe.MatchString(body) {
		addWarn("silence", "画面存在人物但无对白，且未写明静默约束（如“本镜头全程无人说话，人物始终双唇闭合”），H3 易自发乱语")
	}

	// 8. Soundscape & narration separation
	if in.AudioMode != "mute" {
		m := soundscapeRe.FindStringSubmatch(body)
		if len(m) < 2 || strings.TrimSpace(m[1]) == "" || strings.HasPrefix(strings.ToUpper(strings.TrimSpace(m[1])), "N/A") {
			addWarn("soundscape", "overall_soundscape 缺失或为空：有声模式下建议写明具体环境声，防止模型用人声填补静音")
		}
	}
	cleanedForNarration := negNarrationRe.ReplaceAllString(body, "")
	if posNarrationRe.MatchString(cleanedForNarration) {
		addWarn("soundscape", "提示词中出现旁白指令：真正旁白应由后期 TTS 配音，勿交由 H3 直接生成")
	}

	// 9. Timing monotonicity
	timeMatches := timeRangeRe.FindAllStringSubmatch(body, -1)
	prevEnd := -1.0
	for _, tm := range timeMatches {
		st, err1 := strconv.ParseFloat(tm[1], 64)
		ed, err2 := strconv.ParseFloat(tm[2], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if ed <= st {
			addErr("timing", fmt.Sprintf("时间区间 %s-%s 秒无效（结束时间应大于开始时间）", tm[1], tm[2]))
		}
		if in.DurationSec > 0 && ed > float64(in.DurationSec)+0.01 {
			addErr("timing", fmt.Sprintf("时间区间 %s-%s 秒超出片段总时长 %d 秒", tm[1], tm[2], in.DurationSec))
		}
		if prevEnd >= 0 && st+0.01 < prevEnd {
			addWarn("timing", fmt.Sprintf("时间区间 %s-%s 秒早于前段结束 %.1f 秒，请确认是否重叠", tm[1], tm[2], prevEnd))
		}
		if ed > prevEnd {
			prevEnd = ed
		}
	}

	// 10. Residue & genre-specific checks
	if residueRe.MatchString(body) {
		addErr("residue", "提示词含内部工程文件名或执行流程残留文本，请清理后再提交")
	}
	if (in.Genre == "live-action" || in.Genre == "urban") && liveFaceColorRe.MatchString(body) {
		addWarn("residue", "写实真人题材禁用字面肤色词（如发青/惨白），建议改用肢体动作与环境光线表现情绪")
	}
	if negVisualPitfall.MatchString(body) {
		addWarn("residue", "经验库 L002：提示词含否定视觉描述（如“没有天线/战车/no music”），视频模型可能反向生成对应元素；请改用正面描述或直接修改参考图/首帧")
	}
	if filmGrainPitfall.MatchString(body) {
		addWarn("residue", "经验库 L007：提示词含“胶片颗粒/film grain”，若后续需要超分可能被放大成满屏干裂纹，建议改在后期母带阶段统一叠加")
	}

	rep.Passed = len(rep.Errors) == 0
	return rep
}
