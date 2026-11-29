package voice

import (
	"regexp"
	"sort"
	"strings"
)

var (
	charCodeRe   = regexp.MustCompile(`^(C\d{5})(?:-[A-Z]+)?$`)
	subjectDefRe = regexp.MustCompile(`(?m)^subject_definitions:[ \t]*\r?\n([\s\S]*?)(?:\n[a-z_]+:[ \t]*\r?\n|\z)`)
	subjectRowRe = regexp.MustCompile(`(?m)^<Subject (\d+)>[ \t]*(.+)$`)
	dialogueRe   = regexp.MustCompile(`(?s)<d>.*?</d>`)
	speakerTagRe = regexp.MustCompile(`<Subject (\d+)>\s*\(S\d+\)`)
)

type AssetInfo struct {
	Code string
	Name string
}

type ClipInfo struct {
	ID          string
	Code        string
	PromptText  string
	FinalStatus string
	MuteAudio   bool
	SortOrder   int
}

type VoiceRecord struct {
	CharacterCode string
	SourceClipID  string
	AudioMediaID  string
	Status        string // planned | generated | approved | failed
	DurationSec   float64
}

type CharacterCloseout struct {
	CharacterCode string `json:"characterCode"`
	Name          string `json:"name"`
	SourceClipID  string `json:"sourceClipId"`
	SourceClip    string `json:"sourceClip"`
	State         string `json:"state"` // extract | confirm | adopt | complete
	Action        string `json:"action"`
	Complete      bool   `json:"complete"`
}

type AuditResult struct {
	Characters []CharacterCloseout `json:"characters"`
	Pending    int                 `json:"pending"`
	Complete   int                 `json:"complete"`
	Errors     []string            `json:"errors"`
}

// ExtractSpeakers determines which character base codes actually speak (<d>...</d>) in a prompt.
func ExtractSpeakers(prompt string, muteAudio bool, assets []AssetInfo) []string {
	if muteAudio || !strings.Contains(prompt, "<d>") {
		return nil
	}
	nameToCodes := map[string][]string{}
	for _, a := range assets {
		m := charCodeRe.FindStringSubmatch(a.Code)
		if m == nil || strings.TrimSpace(a.Name) == "" {
			continue
		}
		base := m[1]
		if !contains(nameToCodes[a.Name], base) {
			nameToCodes[a.Name] = append(nameToCodes[a.Name], base)
		}
	}

	matchName := func(line string) string {
		matched := map[string]bool{}
		for name, codes := range nameToCodes {
			if strings.Contains(line, name) {
				for _, c := range codes {
					matched[c] = true
				}
			}
		}
		if len(matched) == 1 {
			for c := range matched {
				return c
			}
		}
		// Fallback: direct [C00001-A] code in line
		for _, a := range assets {
			if strings.Contains(line, "["+a.Code+"]") {
				if m := charCodeRe.FindStringSubmatch(a.Code); m != nil {
					return m[1]
				}
			}
		}
		return ""
	}

	subjects := map[string]string{}
	if def := subjectDefRe.FindStringSubmatch(prompt); len(def) == 2 {
		for _, row := range subjectRowRe.FindAllStringSubmatch(def[1], -1) {
			if person := matchName(row[2]); person != "" {
				subjects[row[1]] = person
			}
		}
	}

	var speakers []string
	for _, loc := range dialogueRe.FindAllStringIndex(prompt, -1) {
		prefix := prompt[:loc[0]]
		if nl := strings.LastIndex(prefix, "\n"); nl >= 0 {
			prefix = prefix[nl+1:]
		}
		person := ""
		if sm := speakerTagRe.FindStringSubmatch(prefix); len(sm) == 2 {
			person = subjects[sm[1]]
		}
		if person == "" {
			person = matchName(prefix)
		}
		if person != "" && !contains(speakers, person) {
			speakers = append(speakers, person)
		}
	}
	return speakers
}

// AuditCloseout computes first-speaking-clip voice closeout requirements across approved clips.
func AuditCloseout(clips []ClipInfo, assets []AssetInfo, voices []VoiceRecord) AuditResult {
	res := AuditResult{Characters: []CharacterCloseout{}, Errors: []string{}}
	nameByBase := map[string]string{}
	for _, a := range assets {
		if m := charCodeRe.FindStringSubmatch(a.Code); m != nil && a.Name != "" {
			if _, exists := nameByBase[m[1]]; !exists {
				nameByBase[m[1]] = a.Name
			}
		}
	}
	voiceByChar := map[string]VoiceRecord{}
	for _, v := range voices {
		voiceByChar[v.CharacterCode] = v
	}

	ordered := append([]ClipInfo(nil), clips...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].SortOrder != ordered[j].SortOrder {
			return ordered[i].SortOrder < ordered[j].SortOrder
		}
		return ordered[i].Code < ordered[j].Code
	})

	firstClipByChar := map[string]ClipInfo{}
	var orderChars []string
	for _, c := range ordered {
		if c.FinalStatus != "approved" {
			continue
		}
		for _, sp := range ExtractSpeakers(c.PromptText, c.MuteAudio, assets) {
			if _, seen := firstClipByChar[sp]; !seen {
				firstClipByChar[sp] = c
				orderChars = append(orderChars, sp)
			}
		}
	}

	for _, charCode := range orderChars {
		src := firstClipByChar[charCode]
		name := nameByBase[charCode]
		if name == "" {
			name = charCode
		}
		vr, hasVoice := voiceByChar[charCode]
		item := CharacterCloseout{
			CharacterCode: charCode,
			Name:          name,
			SourceClipID:  src.ID,
			SourceClip:    src.Code,
		}
		switch {
		case !hasVoice || vr.AudioMediaID == "":
			item.State = "extract"
			item.Action = "从首次开口已通过片段提取约 4 秒干净音色模板"
		case vr.Status == "generated" || vr.Status == "planned":
			item.State = "confirm"
			item.Action = "试听并确认角色音色模板"
		case vr.Status == "approved":
			item.State = "complete"
			item.Action = "音色收尾完成，后续对白自动绑定"
			item.Complete = true
		default:
			item.State = "extract"
			item.Action = "音色模板未通过，请重新截取干净对白段"
		}
		if item.Complete {
			res.Complete++
		} else {
			res.Pending++
		}
		res.Characters = append(res.Characters, item)
	}
	return res
}

func contains(list []string, target string) bool {
	for _, x := range list {
		if x == target {
			return true
		}
	}
	return false
}
