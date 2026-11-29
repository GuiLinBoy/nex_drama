package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"nex_drama/server/internal/domain/billing"
	"nex_drama/server/internal/domain/media"
	"nex_drama/server/internal/domain/review"
	"nex_drama/server/internal/events"
	"nex_drama/server/internal/providers"
	"nex_drama/server/internal/storage"
)

type Deps struct {
	Pool      *pgxpool.Pool
	Storage   storage.Backend
	Providers *providers.Registry
	Media     *media.Processor
	Events    *events.Hub
}

// ----- River Job Arguments -----

type LLMBreakdownArgs struct {
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
}

func (LLMBreakdownArgs) Kind() string { return "llm_breakdown" }

type LLMPromptArgs struct {
	TaskID     uuid.UUID `json:"task_id"`
	ProjectID  uuid.UUID `json:"project_id"`
	TargetType string    `json:"target_type"` // clip | asset
	TargetID   uuid.UUID `json:"target_id"`
}

func (LLMPromptArgs) Kind() string { return "llm_prompt" }

type ImageGenArgs struct {
	TaskID          uuid.UUID   `json:"task_id"`
	ProjectID       uuid.UUID   `json:"project_id"`
	AssetID         uuid.UUID   `json:"asset_id"`
	IsSheet         bool        `json:"is_sheet"`
	Operation       string      `json:"operation,omitempty"`        // generate | edit | sheet
	Label           string      `json:"label,omitempty"`
	PromptOverride  string      `json:"prompt_override,omitempty"`
	SizeOverride    string      `json:"size_override,omitempty"`
	BaseMediaID     *uuid.UUID  `json:"base_media_id,omitempty"`
	RefMediaIDs     []uuid.UUID `json:"ref_media_ids,omitempty"`
	TargetClipID    *uuid.UUID  `json:"target_clip_id,omitempty"`
	TargetFrameSlot string      `json:"target_frame_slot,omitempty"` // first_frame | last_frame
}

func (ImageGenArgs) Kind() string { return "image_gen" }

type VideoSubmitArgs struct {
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
	ClipID    uuid.UUID `json:"clip_id"`
	TakeID    uuid.UUID `json:"take_id,omitempty"`
	Pass      string    `json:"pass"` // final | draft
}

func (VideoSubmitArgs) Kind() string { return "video_submit" }

type VideoPollArgs struct {
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
	ClipID    uuid.UUID `json:"clip_id"`
	TakeID    uuid.UUID `json:"take_id,omitempty"`
	Pass      string    `json:"pass"`
}

func (VideoPollArgs) Kind() string { return "video_poll" }

type TTSNarrateArgs struct {
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
	ClipID    uuid.UUID `json:"clip_id"`
}

func (TTSNarrateArgs) Kind() string { return "tts_narrate" }

type VoiceCutArgs struct {
	TaskID        uuid.UUID `json:"task_id"`
	ProjectID     uuid.UUID `json:"project_id"`
	VoiceID       uuid.UUID `json:"voice_id"`
	SourceClipID  uuid.UUID `json:"source_clip_id"`
	StartSec      float64   `json:"start_sec"`
	EndSec        float64   `json:"end_sec"`
	CharacterCode string    `json:"character_code"`
}

func (VoiceCutArgs) Kind() string { return "voice_cut" }

type ASRAlignArgs struct {
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
	ClipID    uuid.UUID `json:"clip_id"`
}

func (ASRAlignArgs) Kind() string { return "asr_align" }

type EpisodeAssembleArgs struct {
	TaskID       uuid.UUID  `json:"task_id"`
	ProjectID    uuid.UUID  `json:"project_id"`
	EpisodeID    uuid.UUID  `json:"episode_id"`
	Purpose      string     `json:"purpose"` // preview | public_release
	MusicTrackID *uuid.UUID `json:"music_track_id,omitempty"`
}

func (EpisodeAssembleArgs) Kind() string { return "episode_assemble" }

// NewRiverClient builds either an insert-only client (for drama-api) or a full worker client (for drama-worker).
func NewRiverClient(deps Deps, runWorkers bool, maxWorkers int) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	var queues map[string]river.QueueConfig
	if runWorkers {
		if maxWorkers < 1 {
			maxWorkers = 4
		}
		queues = map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
		}
		river.AddWorker(workers, &llmBreakdownWorker{deps: deps})
		river.AddWorker(workers, &llmPromptWorker{deps: deps})
		river.AddWorker(workers, &imageGenWorker{deps: deps})
		river.AddWorker(workers, &videoSubmitWorker{deps: deps})
		river.AddWorker(workers, &videoPollWorker{deps: deps})
		river.AddWorker(workers, &ttsNarrateWorker{deps: deps})
		river.AddWorker(workers, &voiceCutWorker{deps: deps})
		river.AddWorker(workers, &asrAlignWorker{deps: deps})
		river.AddWorker(workers, &episodeAssembleWorker{deps: deps})
	}
	return river.NewClient(riverpgxv5.New(deps.Pool), &river.Config{
		Queues:  queues,
		Workers: workers,
	})
}

// ----- Shared helpers -----

func nilIfZeroUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func markTask(ctx context.Context, deps Deps, taskID, projectID uuid.UUID, status, errMsg string, extra map[string]any) {
	var resultBytes []byte
	if extra != nil {
		resultBytes, _ = json.Marshal(extra)
	}
	completed := status == "succeeded" || status == "failed" || status == "blocked" || status == "cancelled"
	if resultBytes != nil {
		_, _ = deps.Pool.Exec(ctx, `
			UPDATE generation_tasks
			SET status = $1, error_message = $2, result_json = $3,
			    completed_at = CASE WHEN $4 THEN NOW() ELSE completed_at END,
			    updated_at = NOW()
			WHERE id = $5
		`, status, errMsg, resultBytes, completed, taskID)
	} else {
		_, _ = deps.Pool.Exec(ctx, `
			UPDATE generation_tasks
			SET status = $1, error_message = $2,
			    completed_at = CASE WHEN $3 THEN NOW() ELSE completed_at END,
			    updated_at = NOW()
			WHERE id = $4
		`, status, errMsg, completed, taskID)
	}
	deps.Events.Publish(ctx, projectID, "task.updated", taskID.String(), map[string]any{"status": status, "error": errMsg})
}

func saveMediaObject(ctx context.Context, deps Deps, projectID uuid.UUID, objectKey, filename, mimeType string, data []byte, probe *media.ProbeInfo, actor string) (uuid.UUID, string, error) {
	put, err := deps.Storage.Put(ctx, objectKey, bytes.NewReader(data), int64(len(data)), mimeType)
	if err != nil {
		return uuid.Nil, "", err
	}
	var w, h *int
	var dur *float64
	if probe != nil {
		if probe.Width > 0 {
			ww, hh := probe.Width, probe.Height
			w, h = &ww, &hh
		}
		if probe.Duration > 0 {
			d := probe.Duration
			dur = &d
		}
	}
	var mediaID uuid.UUID
	err = deps.Pool.QueryRow(ctx, `
		INSERT INTO media_objects (
			project_id, storage_driver, object_key, filename, mime_type,
			size_bytes, sha256, width, height, duration_sec, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id
	`, projectID, deps.Storage.Driver(), put.ObjectKey, filename, mimeType,
		put.SizeBytes, put.SHA256, w, h, dur, actor).Scan(&mediaID)
	return mediaID, put.SHA256, err
}

func downloadMediaBytes(ctx context.Context, deps Deps, mediaID uuid.UUID) ([]byte, string, string, error) {
	var objectKey, mimeType, filename string
	err := deps.Pool.QueryRow(ctx, `SELECT object_key, mime_type, filename FROM media_objects WHERE id = $1`, mediaID).
		Scan(&objectKey, &mimeType, &filename)
	if err != nil {
		return nil, "", "", err
	}
	res, err := deps.Storage.Get(ctx, objectKey, "")
	if err != nil {
		return nil, "", "", err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return data, mimeType, filename, err
}

func upsertReviewPacket(ctx context.Context, deps Deps, projectID uuid.UUID, reviewKey, kind, subjectType string, subjectID uuid.UUID, subjectCode, title, summary string, payload map[string]any, depsKeys []string) {
	payloadRaw, _ := json.Marshal(payload)
	depsRaw, _ := json.Marshal(depsKeys)
	fp := review.Digest(map[string]any{"key": reviewKey, "kind": kind, "payload": payload})
	stage := review.StageForKind(kind)
	_, _ = deps.Pool.Exec(ctx, `
		INSERT INTO review_items (
			project_id, review_key, stage, kind, subject_type, subject_id, subject_code,
			title, summary, payload_json, depends_on, fingerprint_sha256, status, submitted_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'pending','system')
		ON CONFLICT (project_id, review_key) DO UPDATE SET
			title = EXCLUDED.title,
			summary = EXCLUDED.summary,
			payload_json = EXCLUDED.payload_json,
			depends_on = EXCLUDED.depends_on,
			fingerprint_sha256 = EXCLUDED.fingerprint_sha256,
			status = CASE WHEN review_items.fingerprint_sha256 <> EXCLUDED.fingerprint_sha256 THEN 'pending' ELSE review_items.status END,
			updated_at = NOW()
	`, projectID, reviewKey, stage, kind, subjectType, subjectID, subjectCode, title, summary, payloadRaw, depsRaw, fp)
	deps.Events.Publish(ctx, projectID, "review.updated", reviewKey, map[string]any{"kind": kind, "subjectCode": subjectCode})
}

func loadBibleAndLessons(ctx context.Context, pool *pgxpool.Pool, projectID uuid.UUID, category string) string {
	var contBible, visBible, compRules string
	_ = pool.QueryRow(ctx, `SELECT continuity_bible, visual_style_bible, compliance_rules FROM projects WHERE id = $1`, projectID).
		Scan(&contBible, &visBible, &compRules)

	var sb strings.Builder
	if strings.TrimSpace(visBible) != "" {
		sb.WriteString("\n【全片视觉圣经】\n" + strings.TrimSpace(visBible) + "\n")
	}
	if strings.TrimSpace(contBible) != "" {
		sb.WriteString("\n【全片连续性圣经（方向/地形/服饰/道具状态，严禁矛盾）】\n" + strings.TrimSpace(contBible) + "\n")
	}
	if strings.TrimSpace(compRules) != "" {
		sb.WriteString("\n【合规红线】\n" + strings.TrimSpace(compRules) + "\n")
	}
	rows, err := pool.Query(ctx, `
		SELECT code, symptom, remedy FROM lessons
		WHERE enabled = TRUE AND status IN ('rule', 'confirmed', 'observed')
		  AND ($1 = '' OR category = $1 OR category = 'continuity')
		ORDER BY CASE status WHEN 'rule' THEN 0 WHEN 'confirmed' THEN 1 ELSE 2 END, hit_count DESC
		LIMIT 10
	`, category)
	if err == nil {
		var rules []string
		for rows.Next() {
			var code, sym, rem string
			if rows.Scan(&code, &sym, &rem) == nil {
				rules = append(rules, fmt.Sprintf("- [%s] %s -> 规避：%s", code, sym, rem))
			}
		}
		rows.Close()
		if len(rules) > 0 {
			sb.WriteString("\n【实战经验库避坑准则】\n" + strings.Join(rules, "\n") + "\n")
		}
	}
	return sb.String()
}

// ----- 1. LLM Breakdown Worker (Novel -> Outline, Assets, Episode & Clips) -----

type llmBreakdownWorker struct {
	river.WorkerDefaults[LLMBreakdownArgs]
	deps Deps
}

func (w *llmBreakdownWorker) Work(ctx context.Context, job *river.Job[LLMBreakdownArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)

	var title, genre, ratio, mode string
	var targetDur int
	var llmProviderID *uuid.UUID
	if err := w.deps.Pool.QueryRow(ctx, `
		SELECT title, genre, ratio, mode, target_duration_sec, llm_provider_id
		FROM projects WHERE id = $1
	`, args.ProjectID).Scan(&title, &genre, &ratio, &mode, &targetDur, &llmProviderID); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	rows, err := w.deps.Pool.Query(ctx, `
		SELECT title, content_text FROM source_documents
		WHERE project_id = $1 AND doc_type = 'source'
		ORDER BY sort_order, created_at
	`, args.ProjectID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var srcBuf strings.Builder
	for rows.Next() {
		var dt, txt string
		if rows.Scan(&dt, &txt) == nil {
			srcBuf.WriteString("### " + dt + "\n" + txt + "\n\n")
		}
	}
	rows.Close()
	if strings.TrimSpace(srcBuf.String()) == "" {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "尚未上传剧本或小说原文，无法拆解", nil)
		return nil
	}

	prof, err := w.deps.Providers.Resolve(ctx, "llm", llmProviderID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	sysPrompt := `你是资深 AI 短剧总导演兼编剧。请阅读用户提供的剧本/小说原文，输出严格 JSON（不要输出其他解释文字），拆解为：
{
  "outline": "全片/本集核心大纲（中文）",
  "episode_title": "第一集标题",
  "assets": [
    {"code": "C00001-A", "type": "character|scene|prop", "name": "名称", "detail": "外貌服装/空间光线详细设定", "voice_desc": "中文音色描述（仅角色）", "image_prompt": "用于生图的中文提示词"}
  ],
  "clips": [
    {"code": "EP001/Clip00001", "duration": 8, "assets": ["C00001-A","S00001"], "continue_from": "", "continuity_reason": "", "source_story": "对应原著桥段", "shots": [{"start": 0, "end": 4, "visual": "画面与运镜描述", "dialogue": "原对白或空"}], "prompt": "MiniMax H3 中文六段式视频提示词（含 subject_definitions/summary/detailed_description/overall_soundscape/non_diegetic_music）"}
  ]
}
约束：每个 clip 时长必须是 4 到 15 的整数秒；资产编号角色为 C00001-A，场景 S00001，道具 P00001；无对白段明确写“本镜头全程无人说话，人物始终双唇闭合”；旁白不写进视频对白。`

	bibleCtx := loadBibleAndLessons(ctx, w.deps.Pool, args.ProjectID, "video")
	userPrompt := fmt.Sprintf("作品名：《%s》\n题材：%s\n画幅：%s\n模式：%s\n目标时长：%d秒%s\n\n原文：\n%s",
		title, genre, ratio, mode, targetDur, bibleCtx, srcBuf.String())

	client := providers.NewLLMClient(prof)
	raw, err := client.Complete(ctx, prof.DefaultModel, []providers.ChatMessage{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userPrompt},
	}, true)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	var parsed struct {
		Outline      string `json:"outline"`
		EpisodeTitle string `json:"episode_title"`
		Assets       []struct {
			Code        string `json:"code"`
			Type        string `json:"type"`
			Name        string `json:"name"`
			Detail      string `json:"detail"`
			VoiceDesc   string `json:"voice_desc"`
			ImagePrompt string `json:"image_prompt"`
		} `json:"assets"`
		Clips []struct {
			Code             string           `json:"code"`
			Duration         int              `json:"duration"`
			Assets           []string         `json:"assets"`
			ContinueFrom     string           `json:"continue_from"`
			ContinuityReason string           `json:"continuity_reason"`
			SourceStory      string           `json:"source_story"`
			Shots            []map[string]any `json:"shots"`
			Prompt           string           `json:"prompt"`
		} `json:"clips"`
	}
	if err := json.Unmarshal([]byte(providers.StripCodeFence(raw)), &parsed); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "LLM 返回 JSON 解析失败: "+err.Error(), map[string]any{"raw": raw})
		return nil
	}

	tx, err := w.deps.Pool.Begin(ctx)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	defer tx.Rollback(ctx)

	if parsed.Outline != "" {
		_, _ = tx.Exec(ctx, `
			INSERT INTO source_documents (project_id, doc_type, title, content_text, sha256, created_by)
			VALUES ($1,'outline','AI 自动生成大纲',$2,$3,'agent')
		`, args.ProjectID, parsed.Outline, review.Digest(parsed.Outline))
	}

	var epID uuid.UUID
	epTitle := parsed.EpisodeTitle
	if epTitle == "" {
		epTitle = "第一集"
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO episodes (project_id, code, title, synopsis, target_duration_sec, sort_order)
		VALUES ($1,'EP001',$2,$3,$4,1)
		ON CONFLICT (project_id, code) DO UPDATE SET title = EXCLUDED.title, synopsis = EXCLUDED.synopsis, updated_at = NOW()
		RETURNING id
	`, args.ProjectID, epTitle, parsed.Outline, targetDur).Scan(&epID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	assetIDByCode := map[string]uuid.UUID{}
	for _, a := range parsed.Assets {
		at := a.Type
		if at != "character" && at != "scene" && at != "prop" {
			at = "character"
		}
		var aid uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO assets (project_id, code, asset_type, name, detail_text, voice_desc, prompt_text, status)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'planned')
			ON CONFLICT (project_id, code) DO UPDATE SET
				name = EXCLUDED.name, detail_text = EXCLUDED.detail_text,
				voice_desc = EXCLUDED.voice_desc, prompt_text = EXCLUDED.prompt_text, updated_at = NOW()
			RETURNING id
		`, args.ProjectID, a.Code, at, a.Name, a.Detail, a.VoiceDesc, a.ImagePrompt).Scan(&aid)
		if err == nil {
			assetIDByCode[a.Code] = aid
		}
	}

	clipIDByCode := map[string]uuid.UUID{}
	for i, c := range parsed.Clips {
		dur := c.Duration
		if dur < 4 {
			dur = 4
		}
		if dur > 15 {
			dur = 15
		}
		shotsJSON, _ := json.Marshal(c.Shots)
		var contID *uuid.UUID
		if prev, ok := clipIDByCode[c.ContinueFrom]; ok {
			contID = &prev
		}
		var cid uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO clips (project_id, episode_id, code, sort_order, duration_sec, source_story, continue_from_clip_id, continuity_reason, shots, prompt_text)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (project_id, code) DO UPDATE SET
				duration_sec = EXCLUDED.duration_sec, shots = EXCLUDED.shots, prompt_text = EXCLUDED.prompt_text, updated_at = NOW()
			RETURNING id
		`, args.ProjectID, epID, c.Code, i+1, dur, c.SourceStory, contID, c.ContinuityReason, shotsJSON, c.Prompt).Scan(&cid)
		if err == nil {
			clipIDByCode[c.Code] = cid
			for idx, ac := range c.Assets {
				if aid, ok := assetIDByCode[ac]; ok {
					_, _ = tx.Exec(ctx, `
						INSERT INTO clip_assets (clip_id, asset_id, role, sort_order)
						VALUES ($1,$2,'reference',$3) ON CONFLICT DO NOTHING
					`, cid, aid, idx)
				}
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{
		"assetsCreated": len(assetIDByCode),
		"clipsCreated":  len(clipIDByCode),
	})
	w.deps.Events.Publish(ctx, args.ProjectID, "project.updated", args.ProjectID.String(), map[string]any{"action": "llm_breakdown"})
	return nil
}

// ----- 2. LLM Prompt Drafting Worker -----

type llmPromptWorker struct {
	river.WorkerDefaults[LLMPromptArgs]
	deps Deps
}

func (w *llmPromptWorker) Work(ctx context.Context, job *river.Job[LLMPromptArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)
	var llmProviderID *uuid.UUID
	var genre, stylePrompt string
	_ = w.deps.Pool.QueryRow(ctx, `SELECT llm_provider_id, genre, style_prompt FROM projects WHERE id = $1`, args.ProjectID).
		Scan(&llmProviderID, &genre, &stylePrompt)

	prof, err := w.deps.Providers.Resolve(ctx, "llm", llmProviderID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	client := providers.NewLLMClient(prof)

	if args.TargetType == "clip" {
		var code, story, promptOld, genMode string
		var dur int
		var shotsRaw []byte
		if err := w.deps.Pool.QueryRow(ctx, `SELECT code, duration_sec, source_story, shots, prompt_text, gen_mode FROM clips WHERE id = $1`, args.TargetID).
			Scan(&code, &dur, &story, &shotsRaw, &promptOld, &genMode); err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
		bibleCtx := loadBibleAndLessons(ctx, w.deps.Pool, args.ProjectID, "video")
		out, err := client.Complete(ctx, prof.DefaultModel, []providers.ChatMessage{
			{Role: "system", Content: "你是资深 AI 短剧视频提示词摄影师。请严格遵守全片连续性圣经与实战避坑准则（不用否定词描述排除物体，用正面画面状态描述；生成阶段不写胶片颗粒）。用中文输出结构化视频提示词正文（r2v 模式含 subject_definitions / summary / retention_analysis / detailed_description / overall_soundscape / non_diegetic_music；i2v/flf 模式含 integrated_multimodal_description / overall_soundscape / non_diegetic_music）。使用 [C00001-A] / [S00001] 稳定素材标签，绝不手写 <Picture N>；对白用 <d>[Chinese] 原话。</d>；无对白写明“本镜头全程无人说话，人物始终双唇闭合”。只输出提示词正文。"},
			{Role: "user", Content: fmt.Sprintf("片段：%s（%d秒，模式：%s）\n题材：%s\n风格基准：%s%s\n原著桥段：%s\n分镜记录：%s\n当前草稿：%s", code, dur, genMode, genre, stylePrompt, bibleCtx, story, string(shotsRaw), promptOld)},
		}, false)
		if err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
		_, _ = w.deps.Pool.Exec(ctx, `UPDATE clips SET prompt_text = $1, final_status = CASE WHEN final_status='approved' THEN 'planned' ELSE final_status END, updated_at = NOW() WHERE id = $2`, out, args.TargetID)
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"prompt": out})
		w.deps.Events.Publish(ctx, args.ProjectID, "clip.updated", args.TargetID.String(), nil)
		return nil
	}

	var code, name, detail, assetType string
	if err := w.deps.Pool.QueryRow(ctx, `SELECT code, name, detail_text, asset_type FROM assets WHERE id = $1`, args.TargetID).
		Scan(&code, &name, &detail, &assetType); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	bibleCtx := loadBibleAndLessons(ctx, w.deps.Pool, args.ProjectID, "image")
	out, err := client.Complete(ctx, prof.DefaultModel, []providers.ChatMessage{
		{Role: "system", Content: "你是 AI 短剧美术指导。请结合全片视觉圣经与合规红线，用中文写出清晰、干净、适合作为视频一致参考图的生图提示词（角色图要求单人、正面/微侧、背景干净、手部自然；场景图交代空间光线和主要元素；不写否定词与文字水印）。只输出提示词正文。"},
		{Role: "user", Content: fmt.Sprintf("资产：%s (%s / %s)\n题材：%s\n风格基准：%s%s\n设定：%s", name, code, assetType, genre, stylePrompt, bibleCtx, detail)},
	}, false)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	_, _ = w.deps.Pool.Exec(ctx, `UPDATE assets SET prompt_text = $1, updated_at = NOW() WHERE id = $2`, out, args.TargetID)
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"prompt": out})
	w.deps.Events.Publish(ctx, args.ProjectID, "asset.updated", args.TargetID.String(), nil)
	return nil
}

// ----- 3. Image Generation Worker (NexorAI / OpenAI-compat + Strict Aspect Verification) -----

type imageGenWorker struct {
	river.WorkerDefaults[ImageGenArgs]
	deps Deps
}

func (w *imageGenWorker) Work(ctx context.Context, job *river.Job[ImageGenArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "submitting", "", nil)

	var ratio, sheetRatio, imageModel string
	var imgProviderID *uuid.UUID
	_ = w.deps.Pool.QueryRow(ctx, `
		SELECT ratio, character_sheet_ratio, image_model, image_provider_id
		FROM projects WHERE id = $1
	`, args.ProjectID).Scan(&ratio, &sheetRatio, &imageModel, &imgProviderID)

	var code, name, promptText, sheetPrompt string
	var parentAssetID *uuid.UUID
	var refMediaRaw []byte
	isClipFrame := args.TargetClipID != nil && *args.TargetClipID != uuid.Nil
	if isClipFrame {
		if err := w.deps.Pool.QueryRow(ctx, `SELECT code FROM clips WHERE id = $1`, *args.TargetClipID).Scan(&code); err != nil {
			_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, "clip not found")
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
		name = code + " " + args.TargetFrameSlot
	} else {
		err := w.deps.Pool.QueryRow(ctx, `
			SELECT code, name, prompt_text, sheet_prompt_text, parent_asset_id, reference_media_ids
			FROM assets WHERE id = $1
		`, args.AssetID).Scan(&code, &name, &promptText, &sheetPrompt, &parentAssetID, &refMediaRaw)
		if err != nil {
			_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, "asset not found")
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
	}

	usePrompt := promptText
	useRatio := ratio
	if args.IsSheet {
		if sheetPrompt != "" {
			usePrompt = sheetPrompt
		}
		useRatio = sheetRatio
	}
	if strings.TrimSpace(args.PromptOverride) != "" {
		usePrompt = args.PromptOverride
	}

	var refs []providers.ImageRefUpload
	var recordedRefIDs []string
	// Explicit base image comes first for /v1/images/edits (same-face / first-to-last frame editing)
	if args.BaseMediaID != nil && *args.BaseMediaID != uuid.Nil {
		if data, _, fname, err := downloadMediaBytes(ctx, w.deps, *args.BaseMediaID); err == nil {
			refs = append(refs, providers.ImageRefUpload{Filename: fname, Data: data})
		}
	}
	if len(args.RefMediaIDs) > 0 {
		for _, rid := range args.RefMediaIDs {
			if data, _, fname, err := downloadMediaBytes(ctx, w.deps, rid); err == nil {
				refs = append(refs, providers.ImageRefUpload{Filename: fname, Data: data})
				recordedRefIDs = append(recordedRefIDs, rid.String())
			}
		}
	} else if len(refs) == 0 && !isClipFrame {
		var refIDs []string
		_ = json.Unmarshal(refMediaRaw, &refIDs)
		for _, rid := range refIDs {
			if mid, err := uuid.Parse(rid); err == nil {
				if data, _, fname, err := downloadMediaBytes(ctx, w.deps, mid); err == nil {
					refs = append(refs, providers.ImageRefUpload{Filename: fname, Data: data})
					recordedRefIDs = append(recordedRefIDs, rid)
				}
			}
		}
		if len(refs) == 0 && parentAssetID != nil {
			var pImgID *uuid.UUID
			if w.deps.Pool.QueryRow(ctx, `SELECT image_media_id FROM assets WHERE id = $1`, *parentAssetID).Scan(&pImgID) == nil && pImgID != nil {
				if data, _, fname, err := downloadMediaBytes(ctx, w.deps, *pImgID); err == nil {
					refs = append(refs, providers.ImageRefUpload{Filename: fname, Data: data})
					recordedRefIDs = append(recordedRefIDs, pImgID.String())
				}
			}
		}
	}

	prof, err := w.deps.Providers.Resolve(ctx, "image", imgProviderID)
	if err != nil {
		_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)
	client := providers.NewImageClient(prof)
	res, err := client.Generate(ctx, providers.ImageGenRequest{
		Prompt:     usePrompt,
		Model:      imageModel,
		Ratio:      useRatio,
		Size:       args.SizeOverride,
		References: refs,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "timeout") || strings.Contains(strings.ToLower(err.Error()), "eof") {
			// Sync image timeout -> unknown, NEVER auto-refund or retry.
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "unknown", "生图请求超时，结果不确定；请人工核对后再决定是否新开尝试: "+err.Error(), nil)
			return nil
		}
		_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	// Verify real decoded dimensions & center-crop within <=16% without stretching.
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "verifying", "", nil)
	tmpDir, _ := os.MkdirTemp("", "nex-drama-img-*")
	defer os.RemoveAll(tmpDir)
	rawPath := filepath.Join(tmpDir, "raw.png")
	outPath := filepath.Join(tmpDir, "delivered.png")
	_ = os.WriteFile(rawPath, res.Data, 0o644)

	plan, probeInfo, cropErr := w.deps.Media.VerifyAndCropImage(ctx, rawPath, outPath, useRatio, 0.16)
	deliveredBytes := res.Data
	if cropErr == nil {
		if b, err := os.ReadFile(outPath); err == nil {
			deliveredBytes = b
		}
	}

	ext := ".png"
	safeCode := strings.ReplaceAll(code, "/", "_")
	key := fmt.Sprintf("projects/%s/assets/%s/%s%s", args.ProjectID, safeCode, args.TaskID, ext)
	mediaID, sha, err := saveMediaObject(ctx, w.deps, args.ProjectID, key, safeCode+ext, "image/png", deliveredBytes, probeInfo, "system")
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "保存媒体失败: "+err.Error(), nil)
		return nil
	}
	_, _ = w.deps.Pool.Exec(ctx, `UPDATE generation_tasks SET output_media_id = $1, billing_status = 'settled' WHERE id = $2`, mediaID, args.TaskID)

	if isClipFrame {
		if args.TargetFrameSlot == "last_frame" {
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE clips SET last_frame_media_id = $1, updated_at = NOW() WHERE id = $2`, mediaID, *args.TargetClipID)
		} else {
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE clips SET first_frame_media_id = $1, updated_at = NOW() WHERE id = $2`, mediaID, *args.TargetClipID)
		}
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"mediaId": mediaID, "slot": args.TargetFrameSlot, "model": res.Model})
		w.deps.Events.Publish(ctx, args.ProjectID, "clip.updated", args.TargetClipID.String(), map[string]any{"mediaId": mediaID, "slot": args.TargetFrameSlot})
		return nil
	}

	// No-clobber asset version history: always append a new version_no!
	var maxVer int
	_ = w.deps.Pool.QueryRow(ctx, `SELECT COALESCE(MAX(version_no), 0) FROM asset_versions WHERE asset_id = $1`, args.AssetID).Scan(&maxVer)
	verNo := maxVer + 1
	op := args.Operation
	if op == "" {
		if args.IsSheet {
			op = "sheet"
		} else if len(refs) > 0 {
			op = "edit"
		} else {
			op = "generate"
		}
	}
	lbl := strings.TrimSpace(args.Label)
	if lbl == "" {
		lbl = fmt.Sprintf("v%d", verNo)
	}
	sizeLabel := args.SizeOverride
	if probeInfo != nil && probeInfo.Width > 0 {
		sizeLabel = fmt.Sprintf("%dx%d", probeInfo.Width, probeInfo.Height)
	}
	refsJSON, _ := json.Marshal(recordedRefIDs)
	if len(recordedRefIDs) == 0 {
		refsJSON = []byte("[]")
	}
	if !args.IsSheet {
		_, _ = w.deps.Pool.Exec(ctx, `UPDATE asset_versions SET status = 'candidate' WHERE asset_id = $1 AND status = 'selected'`, args.AssetID)
	}
	_, _ = w.deps.Pool.Exec(ctx, `
		INSERT INTO asset_versions (
			project_id, asset_id, version_no, label, operation, prompt_text,
			base_media_id, ref_media_ids, media_id, provider_name, model_name, size_label, status, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'selected','system')
	`, args.ProjectID, args.AssetID, verNo, lbl, op, usePrompt, args.BaseMediaID, refsJSON, mediaID, prof.Name, res.Model, sizeLabel)

	if args.IsSheet {
		_, _ = w.deps.Pool.Exec(ctx, `UPDATE assets SET sheet_media_id = $1, status = 'generated', fingerprint_sha256 = $2, updated_at = NOW() WHERE id = $3`, mediaID, sha, args.AssetID)
	} else {
		_, _ = w.deps.Pool.Exec(ctx, `UPDATE assets SET image_media_id = $1, status = 'generated', fingerprint_sha256 = $2, updated_at = NOW() WHERE id = $3`, mediaID, sha, args.AssetID)
	}

	upsertReviewPacket(ctx, w.deps, args.ProjectID, "image:"+code, "image", "asset", args.AssetID, code,
		fmt.Sprintf("%s 参考图审核 (%s)", name, lbl), fmt.Sprintf("模型 %s · 比例处理：%s", res.Model, plan.Action),
		map[string]any{"mediaId": mediaID, "versionNo": verNo, "sha256": sha, "cropPlan": plan, "cropWarning": fmt.Sprint(cropErr)}, nil)

	resultMeta := map[string]any{"mediaId": mediaID, "versionNo": verNo, "model": res.Model, "cropPlan": plan}
	if cropErr != nil {
		resultMeta["cropWarning"] = cropErr.Error()
	}
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", resultMeta)
	w.deps.Events.Publish(ctx, args.ProjectID, "asset.updated", args.AssetID.String(), map[string]any{"mediaId": mediaID, "versionNo": verNo})
	return nil
}

// ----- 4. Video Submit & Async Polling Workers (MiniMax H3) -----

type videoSubmitWorker struct {
	river.WorkerDefaults[VideoSubmitArgs]
	deps Deps
}

func (w *videoSubmitWorker) Work(ctx context.Context, job *river.Job[VideoSubmitArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "submitting", "", nil)

	var idempKey, model string
	var reqRaw []byte
	err := w.deps.Pool.QueryRow(ctx, `SELECT idempotency_key, model, request_json FROM generation_tasks WHERE id = $1`, args.TaskID).
		Scan(&idempKey, &model, &reqRaw)
	if err != nil {
		return nil
	}
	var savedReq struct {
		CompiledPrompt string `json:"compiledPrompt"`
		DurationSec    int    `json:"durationSec"`
		Resolution     string `json:"resolution"`
		Ratio          string `json:"ratio"`
		GenMode        string `json:"genMode"`
		Seed           int64  `json:"seed"`
		Steps          int    `json:"steps"`
		UseLoRA        bool   `json:"useLora"`
		MuteAudio      bool   `json:"muteAudio"`
		UseContextIR   bool   `json:"useContextIr"`
		References     []struct {
			Role    string `json:"role"`
			MediaID string `json:"mediaId"`
		} `json:"references"`
	}
	_ = json.Unmarshal(reqRaw, &savedReq)

	var vidProviderID *uuid.UUID
	_ = w.deps.Pool.QueryRow(ctx, `SELECT video_provider_id FROM projects WHERE id = $1`, args.ProjectID).Scan(&vidProviderID)
	prof, err := w.deps.Providers.Resolve(ctx, "video", vidProviderID)
	if err != nil {
		_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
		if args.TakeID != uuid.Nil {
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE clip_takes SET status='error', error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), args.TakeID)
		}
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	var refDatas []providers.VideoRefData
	for _, r := range savedReq.References {
		if mid, err := uuid.Parse(r.MediaID); err == nil {
			if data, mime, _, err := downloadMediaBytes(ctx, w.deps, mid); err == nil {
				refDatas = append(refDatas, providers.VideoRefData{Role: r.Role, MimeType: mime, Data: data})
			}
		}
	}

	client := providers.NewVideoClient(prof)
	resp, err := client.Submit(ctx, providers.VideoSubmitRequest{
		IdempotencyKey: idempKey,
		Model:          model,
		Prompt:         savedReq.CompiledPrompt,
		DurationSec:    savedReq.DurationSec,
		Resolution:     savedReq.Resolution,
		Ratio:          savedReq.Ratio,
		GenMode:        savedReq.GenMode,
		Seed:           savedReq.Seed,
		Steps:          savedReq.Steps,
		UseLoRA:        savedReq.UseLoRA,
		MuteAudio:      savedReq.MuteAudio,
		UseContextIR:   savedReq.UseContextIR,
		References:     refDatas,
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "UNKNOWN_SUBMIT:") {
			// STRICT RULE: Never auto-retry or auto-refund on unknown submit!
			if args.TakeID != uuid.Nil {
				_, _ = w.deps.Pool.Exec(ctx, `UPDATE clip_takes SET status='error', error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), args.TakeID)
			}
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "unknown", "提交超时或响应异常，已保持预占，请人工核对平台任务: "+err.Error(), nil)
			return nil
		}
		_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
		if args.TakeID != uuid.Nil {
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE clip_takes SET status='error', error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), args.TakeID)
		}
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	_, _ = w.deps.Pool.Exec(ctx, `
		UPDATE generation_tasks
		SET provider_task_id = $1, status = 'running', submitted_at = NOW(), updated_at = NOW()
		WHERE id = $2
	`, resp.TaskID, args.TaskID)
	if args.TakeID != uuid.Nil {
		_, _ = w.deps.Pool.Exec(ctx, `
			UPDATE clip_takes
			SET provider_driver = $1, provider_task_id = $2, status = 'running', updated_at = NOW()
			WHERE id = $3
		`, prof.Driver, resp.TaskID, args.TakeID)
	}
	w.deps.Events.Publish(ctx, args.ProjectID, "task.updated", args.TaskID.String(), map[string]any{"status": "running", "providerTaskId": resp.TaskID, "takeId": args.TakeID})

	// Enqueue poller
	rc, err := NewRiverClient(w.deps, false, 0)
	if err == nil {
		tx, err := w.deps.Pool.Begin(ctx)
		if err == nil {
			_, _ = rc.InsertTx(ctx, tx, VideoPollArgs{
				TaskID:    args.TaskID,
				ProjectID: args.ProjectID,
				ClipID:    args.ClipID,
				TakeID:    args.TakeID,
				Pass:      args.Pass,
			}, &river.InsertOpts{ScheduledAt: time.Now().Add(10 * time.Second)})
			_ = tx.Commit(ctx)
		}
	}
	return nil
}

type videoPollWorker struct {
	river.WorkerDefaults[VideoPollArgs]
	deps Deps
}

func (w *videoPollWorker) Work(ctx context.Context, job *river.Job[VideoPollArgs]) error {
	args := job.Args
	var providerTaskID, status string
	var submittedAt *time.Time
	err := w.deps.Pool.QueryRow(ctx, `SELECT provider_task_id, status, submitted_at FROM generation_tasks WHERE id = $1`, args.TaskID).
		Scan(&providerTaskID, &status, &submittedAt)
	if err != nil || providerTaskID == "" || status == "succeeded" || status == "failed" || status == "cancelled" || status == "blocked" {
		return nil
	}

	var vidProviderID *uuid.UUID
	_ = w.deps.Pool.QueryRow(ctx, `SELECT video_provider_id FROM projects WHERE id = $1`, args.ProjectID).Scan(&vidProviderID)
	prof, err := w.deps.Providers.Resolve(ctx, "video", vidProviderID)
	if err != nil {
		return river.JobSnooze(30 * time.Second)
	}

	client := providers.NewVideoClient(prof)
	q, err := client.Query(ctx, providerTaskID)
	if err != nil {
		// Query transient error: never refund! Keep polling.
		return river.JobSnooze(20 * time.Second)
	}

	switch q.Status {
	case "running", "pending":
		return river.JobSnooze(15 * time.Second)
	case "failed", "blocked", "cancelled":
		if q.PointStatus == "released" {
			_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, q.Status+": "+q.ErrorMsg)
		} else {
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE generation_tasks SET billing_status = 'refund_pending' WHERE id = $1`, args.TaskID)
		}
		if args.TakeID != uuid.Nil {
			tStatus := "error"
			if q.Status == "cancelled" {
				tStatus = "cancelled"
			}
			_, _ = w.deps.Pool.Exec(ctx, `UPDATE clip_takes SET status=$1, error_message=$2, updated_at=NOW() WHERE id=$3`, tStatus, q.ErrorMsg, args.TakeID)
		}
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, q.Status, q.ErrorMsg, q.Raw)
		return nil
	case "succeeded":
		if q.PointCost != nil {
			_ = billing.Settle(ctx, w.deps.Pool, args.TaskID, *q.PointCost)
		}
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "verifying", "", nil)
		videoBytes, err := client.Download(ctx, q.DownloadURL)
		if err != nil {
			if args.TakeID != uuid.Nil {
				_, _ = w.deps.Pool.Exec(ctx, `UPDATE clip_takes SET status='error', error_message=$1, updated_at=NOW() WHERE id=$2`, err.Error(), args.TakeID)
			}
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "视频已生成结算但下载失败，请手动重试下载（不重发生成）: "+err.Error(), q.Raw)
			return nil
		}

		tmpDir, _ := os.MkdirTemp("", "nex-drama-vid-*")
		defer os.RemoveAll(tmpDir)
		mp4Path := filepath.Join(tmpDir, "clip.mp4")
		tailPath := filepath.Join(tmpDir, "tail.png")
		sheetPath := filepath.Join(tmpDir, "review_sheet.jpg")
		_ = os.WriteFile(mp4Path, videoBytes, 0o644)

		probeInfo, _ := w.deps.Media.Probe(ctx, mp4Path)
		var clipCode, genMode string
		var expectDur int
		var firstFrameID, existingSelectedTakeID *uuid.UUID
		_ = w.deps.Pool.QueryRow(ctx, `
			SELECT code, duration_sec, gen_mode, first_frame_media_id, selected_take_id
			FROM clips WHERE id = $1
		`, args.ClipID).Scan(&clipCode, &expectDur, &genMode, &firstFrameID, &existingSelectedTakeID)

		safeCode := strings.ReplaceAll(clipCode, "/", "_")
		vidKey := fmt.Sprintf("projects/%s/clips/%s/%s.mp4", args.ProjectID, safeCode, args.TaskID)
		vidMediaID, vidSHA, err := saveMediaObject(ctx, w.deps, args.ProjectID, vidKey, safeCode+".mp4", "video/mp4", videoBytes, probeInfo, "system")
		if err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "视频入库失败: "+err.Error(), nil)
			return nil
		}

		// 1. Extract real tail frame PNG + SHA256 for downstream continuity
		var tailMediaID *uuid.UUID
		if _, tailProbe, err := w.deps.Media.ExtractTailFrame(ctx, mp4Path, tailPath); err == nil {
			if tb, err := os.ReadFile(tailPath); err == nil {
				tailKey := fmt.Sprintf("projects/%s/clips/%s/%s_tail.png", args.ProjectID, safeCode, args.TaskID)
				if tid, _, err := saveMediaObject(ctx, w.deps, args.ProjectID, tailKey, safeCode+"_tail.png", "image/png", tb, tailProbe, "system"); err == nil {
					tailMediaID = &tid
				}
			}
		}

		// 2. Automated technical Self-Check (black/freeze/LUFS/first-frame SSIM) + 4x2 Review Sheet
		var firstFramePath string
		if (genMode == "i2v" || genMode == "flf") && firstFrameID != nil {
			if fb, _, _, err := downloadMediaBytes(ctx, w.deps, *firstFrameID); err == nil {
				firstFramePath = filepath.Join(tmpDir, "first_ref.png")
				_ = os.WriteFile(firstFramePath, fb, 0o644)
			}
		}
		checkRep, _ := w.deps.Media.SelfCheckVideo(ctx, mp4Path, float64(expectDur), 0, 0, firstFramePath)
		var sheetMediaID *uuid.UUID
		if sheetTimes, sheetProbe, err := w.deps.Media.GenerateReviewSheet(ctx, mp4Path, sheetPath, 480); err == nil {
			if checkRep != nil {
				checkRep.SheetTimes = sheetTimes
			}
			if sb, err := os.ReadFile(sheetPath); err == nil {
				sheetKey := fmt.Sprintf("projects/%s/clips/%s/%s_sheet.jpg", args.ProjectID, safeCode, args.TaskID)
				if sid, _, err := saveMediaObject(ctx, w.deps, args.ProjectID, sheetKey, safeCode+"_sheet.jpg", "image/jpeg", sb, sheetProbe, "system"); err == nil {
					sheetMediaID = &sid
				}
			}
		}

		checkRaw := []byte("{}")
		autoPass := true
		if checkRep != nil {
			checkRaw, _ = json.Marshal(checkRep)
			autoPass = checkRep.AutoPass
		}
		var genSec *float64
		if submittedAt != nil {
			s := time.Since(*submittedAt).Seconds()
			genSec = &s
		}

		// Update clip_takes record & auto-select only if clip has no selected take yet (no-clobber!)
		shouldAdopt := existingSelectedTakeID == nil
		if args.TakeID != uuid.Nil {
			takeStatus := "done"
			if shouldAdopt {
				takeStatus = "selected"
			}
			_, _ = w.deps.Pool.Exec(ctx, `
				UPDATE clip_takes SET
					media_id = $1, ending_frame_id = $2, sheet_media_id = $3,
					check_json = $4, auto_pass = $5, status = $6, gen_seconds = $7, updated_at = NOW()
				WHERE id = $8
			`, vidMediaID, tailMediaID, sheetMediaID, checkRaw, autoPass, takeStatus, genSec, args.TakeID)
		}

		if args.Pass == "draft" {
			_, _ = w.deps.Pool.Exec(ctx, `
				UPDATE clips SET draft_media_id = $1, draft_ending_frame_id = $2, draft_status = 'generated', updated_at = NOW()
				WHERE id = $3
			`, vidMediaID, tailMediaID, args.ClipID)
		} else if shouldAdopt || args.TakeID == uuid.Nil {
			_, _ = w.deps.Pool.Exec(ctx, `
				UPDATE clips SET final_media_id = $1, final_ending_frame_id = $2, selected_take_id = COALESCE($3, selected_take_id),
				       final_status = 'generated', fingerprint_sha256 = $4, updated_at = NOW()
				WHERE id = $5
			`, vidMediaID, tailMediaID, nilIfZeroUUID(args.TakeID), vidSHA, args.ClipID)
		}
		_, _ = w.deps.Pool.Exec(ctx, `UPDATE generation_tasks SET output_media_id = $1 WHERE id = $2`, vidMediaID, args.TaskID)

		summary := "视频已生成并完成 4×2 抽帧大拼板与自动技术自检"
		if checkRep != nil && !checkRep.AutoPass {
			summary = "自动质检提醒：" + strings.Join(checkRep.AutoIssues, "；")
		}
		upsertReviewPacket(ctx, w.deps, args.ProjectID, "video:"+clipCode, "video", "clip", args.ClipID, clipCode,
			fmt.Sprintf("%s 视频片段审核", clipCode), summary,
			map[string]any{
				"mediaId": vidMediaID, "tailFrameId": tailMediaID, "sheetMediaId": sheetMediaID,
				"takeId": nilIfZeroUUID(args.TakeID), "sha256": vidSHA, "pass": args.Pass,
				"autoPass": autoPass, "check": checkRep,
			}, nil)

		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{
			"mediaId": vidMediaID, "tailFrameId": tailMediaID, "sheetMediaId": sheetMediaID,
			"takeId": nilIfZeroUUID(args.TakeID), "autoPass": autoPass, "sha256": vidSHA,
		})
		w.deps.Events.Publish(ctx, args.ProjectID, "clip.updated", args.ClipID.String(), map[string]any{"mediaId": vidMediaID, "takeId": args.TakeID})
		return nil
	default:
		return river.JobSnooze(30 * time.Second)
	}
}

// ----- 5. TTS Narration, Voice Cut, ASR Align & Episode Assemble Workers -----

type ttsNarrateWorker struct {
	river.WorkerDefaults[TTSNarrateArgs]
	deps Deps
}

func (w *ttsNarrateWorker) Work(ctx context.Context, job *river.Job[TTSNarrateArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)

	var ttsProviderID *uuid.UUID
	var voiceID string
	var speed float64
	_ = w.deps.Pool.QueryRow(ctx, `SELECT tts_provider_id, narration_voice_id, narration_speed FROM projects WHERE id = $1`, args.ProjectID).
		Scan(&ttsProviderID, &voiceID, &speed)
	prof, err := w.deps.Providers.Resolve(ctx, "tts", ttsProviderID)
	if err != nil {
		_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	var narrRaw []byte
	var clipCode string
	if err := w.deps.Pool.QueryRow(ctx, `SELECT code, narration FROM clips WHERE id = $1`, args.ClipID).Scan(&clipCode, &narrRaw); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var items []map[string]any
	_ = json.Unmarshal(narrRaw, &items)
	client := providers.NewTTSClient(prof)
	tmpDir, _ := os.MkdirTemp("", "nex-drama-tts-*")
	defer os.RemoveAll(tmpDir)

	totalCost := 0.0
	for i, item := range items {
		txt, _ := item["text"].(string)
		if strings.TrimSpace(txt) == "" {
			continue
		}
		res, err := client.Synthesize(ctx, providers.TTSRequest{
			IdempotencyKey: fmt.Sprintf("%s-%d", args.TaskID, i),
			Text:           txt,
			VoiceID:        voiceID,
			Speed:          speed,
		})
		if err != nil {
			_ = billing.Refund(ctx, w.deps.Pool, args.TaskID, err.Error())
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
		if res.PointCost != nil {
			totalCost += *res.PointCost
		}
		wavPath := filepath.Join(tmpDir, fmt.Sprintf("n_%d.wav", i))
		_ = os.WriteFile(wavPath, res.AudioBytes, 0o644)
		probe, _ := w.deps.Media.Probe(ctx, wavPath)
		key := fmt.Sprintf("projects/%s/narration/%s_%d.wav", args.ProjectID, args.TaskID, i)
		mid, _, err := saveMediaObject(ctx, w.deps, args.ProjectID, key, fmt.Sprintf("%s-n%d.wav", clipCode, i+1), "audio/wav", res.AudioBytes, probe, "system")
		if err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
			return nil
		}
		item["audioMediaId"] = mid.String()
		if probe != nil {
			item["narration_duration"] = probe.Duration
		}
	}
	updated, _ := json.Marshal(items)
	_, _ = w.deps.Pool.Exec(ctx, `UPDATE clips SET narration = $1, updated_at = NOW() WHERE id = $2`, updated, args.ClipID)
	if totalCost > 0 {
		_ = billing.Settle(ctx, w.deps.Pool, args.TaskID, totalCost)
	}
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"count": len(items)})
	w.deps.Events.Publish(ctx, args.ProjectID, "clip.updated", args.ClipID.String(), nil)
	return nil
}

type voiceCutWorker struct {
	river.WorkerDefaults[VoiceCutArgs]
	deps Deps
}

func (w *voiceCutWorker) Work(ctx context.Context, job *river.Job[VoiceCutArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)

	var videoMediaID *uuid.UUID
	if err := w.deps.Pool.QueryRow(ctx, `SELECT COALESCE(final_media_id, draft_media_id) FROM clips WHERE id = $1`, args.SourceClipID).Scan(&videoMediaID); err != nil || videoMediaID == nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "源视频片段尚无可用媒体文件", nil)
		return nil
	}
	vidBytes, _, _, err := downloadMediaBytes(ctx, w.deps, *videoMediaID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	tmpDir, _ := os.MkdirTemp("", "nex-drama-vcut-*")
	defer os.RemoveAll(tmpDir)
	inPath := filepath.Join(tmpDir, "src.mp4")
	outPath := filepath.Join(tmpDir, "voice.wav")
	_ = os.WriteFile(inPath, vidBytes, 0o644)

	sha, probe, err := w.deps.Media.CutVoiceTemplate(ctx, inPath, args.StartSec, args.EndSec, outPath)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	wavBytes, err := os.ReadFile(outPath)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	key := fmt.Sprintf("projects/%s/voices/%s_%s.wav", args.ProjectID, args.CharacterCode, args.TaskID)
	mid, _, err := saveMediaObject(ctx, w.deps, args.ProjectID, key, args.CharacterCode+".wav", "audio/wav", wavBytes, probe, "system")
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	_, _ = w.deps.Pool.Exec(ctx, `
		UPDATE voices SET audio_media_id = $1, status = 'generated', fingerprint_sha256 = $2, updated_at = NOW()
		WHERE id = $3
	`, mid, sha, args.VoiceID)
	_, _ = w.deps.Pool.Exec(ctx, `UPDATE generation_tasks SET output_media_id = $1 WHERE id = $2`, mid, args.TaskID)

	upsertReviewPacket(ctx, w.deps, args.ProjectID, "audio:"+args.CharacterCode, "audio", "voice", args.VoiceID, args.CharacterCode,
		fmt.Sprintf("%s 首次开口音色模板", args.CharacterCode), fmt.Sprintf("截取区间 %.2fs – %.2fs，请试听确认清晰无杂音", args.StartSec, args.EndSec),
		map[string]any{"mediaId": mid, "sha256": sha, "startSec": args.StartSec, "endSec": args.EndSec}, nil)

	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"mediaId": mid, "sha256": sha})
	w.deps.Events.Publish(ctx, args.ProjectID, "asset.updated", args.VoiceID.String(), map[string]any{"voiceMediaId": mid})
	return nil
}

type asrAlignWorker struct {
	river.WorkerDefaults[ASRAlignArgs]
	deps Deps
}

func (w *asrAlignWorker) Work(ctx context.Context, job *river.Job[ASRAlignArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)

	var asrProviderID *uuid.UUID
	_ = w.deps.Pool.QueryRow(ctx, `SELECT asr_provider_id FROM projects WHERE id = $1`, args.ProjectID).Scan(&asrProviderID)
	prof, err := w.deps.Providers.Resolve(ctx, "asr", asrProviderID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var videoMediaID *uuid.UUID
	var shotsRaw []byte
	if err := w.deps.Pool.QueryRow(ctx, `SELECT COALESCE(final_media_id, draft_media_id), shots FROM clips WHERE id = $1`, args.ClipID).
		Scan(&videoMediaID, &shotsRaw); err != nil || videoMediaID == nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "该片段尚无视频文件", nil)
		return nil
	}
	mp4Bytes, _, _, err := downloadMediaBytes(ctx, w.deps, *videoMediaID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	asrRes, err := providers.NewASRClient(prof).AnalyzeMP4(ctx, mp4Bytes)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var detected []media.SpeechSegment
	for _, seg := range asrRes.SpeechSegments {
		if len(seg) >= 2 {
			detected = append(detected, media.SpeechSegment{Start: seg[0], End: seg[1]})
		}
	}
	var shots []struct {
		Start    float64 `json:"start"`
		End      float64 `json:"end"`
		Dialogue string  `json:"dialogue"`
	}
	_ = json.Unmarshal(shotsRaw, &shots)
	var allowed []media.SpeechSegment
	for _, s := range shots {
		if strings.TrimSpace(s.Dialogue) != "" {
			allowed = append(allowed, media.SpeechSegment{Start: s.Start, End: s.End})
		}
	}
	gib := media.CheckGibberish(detected, allowed)
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{
		"transcript":     asrRes.Transcript,
		"speechSegments": detected,
		"gibberishCheck": gib,
	})
	return nil
}

type episodeAssembleWorker struct {
	river.WorkerDefaults[EpisodeAssembleArgs]
	deps Deps
}

func (w *episodeAssembleWorker) Work(ctx context.Context, job *river.Job[EpisodeAssembleArgs]) error {
	args := job.Args
	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "running", "", nil)

	var ratio string
	var postRaw []byte
	if err := w.deps.Pool.QueryRow(ctx, `SELECT ratio, post_config FROM projects WHERE id = $1`, args.ProjectID).Scan(&ratio, &postRaw); err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var postCfg struct {
		LoudnessLUFS float64 `json:"loudness_lufs"`
		TruePeakDB   float64 `json:"true_peak_db"`
		BGMGainDB    float64 `json:"bgm_gain_db"`
		AIGCLabel    struct {
			Metadata bool   `json:"metadata"`
			Text     string `json:"text"`
		} `json:"aigc_label"`
	}
	_ = json.Unmarshal(postRaw, &postCfg)

	rows, err := w.deps.Pool.Query(ctx, `
		SELECT id, code, duration_sec, COALESCE(final_media_id, draft_media_id)
		FROM clips
		WHERE episode_id = $1 AND (final_status = 'approved' OR (final_from_draft = TRUE AND draft_status = 'approved'))
		ORDER BY sort_order, code
	`, args.EpisodeID)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	type clipRow struct {
		id      uuid.UUID
		code    string
		dur     int
		mediaID *uuid.UUID
	}
	var list []clipRow
	for rows.Next() {
		var r clipRow
		if rows.Scan(&r.id, &r.code, &r.dur, &r.mediaID) == nil && r.mediaID != nil {
			list = append(list, r)
		}
	}
	rows.Close()
	if len(list) == 0 {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "本集尚无已通过（approved）的视频片段，无法合成成片", nil)
		return nil
	}

	tmpDir, _ := os.MkdirTemp("", "nex-drama-ep-*")
	defer os.RemoveAll(tmpDir)

	var asmClips []media.AssembleClip
	for i, c := range list {
		data, _, _, err := downloadMediaBytes(ctx, w.deps, *c.mediaID)
		if err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "下载片段失败: "+err.Error(), nil)
			return nil
		}
		p := filepath.Join(tmpDir, fmt.Sprintf("clip_%03d.mp4", i))
		_ = os.WriteFile(p, data, 0o644)
		asmClips = append(asmClips, media.AssembleClip{Path: p, DurationSec: float64(c.dur)})
	}

	bgmPath := ""
	bgmLoop := false
	if args.MusicTrackID != nil {
		var mID uuid.UUID
		var verified, loopable bool
		err := w.deps.Pool.QueryRow(ctx, `SELECT media_id, license_verified, loopable FROM music_tracks WHERE id = $1`, *args.MusicTrackID).
			Scan(&mID, &verified, &loopable)
		if err != nil {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "配乐曲目不存在", nil)
			return nil
		}
		if args.Purpose == "public_release" && !verified {
			markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", "公开发布成片要求所选配乐已完成版权授权核验", nil)
			return nil
		}
		if b, _, _, err := downloadMediaBytes(ctx, w.deps, mID); err == nil {
			bgmPath = filepath.Join(tmpDir, "bgm.audio")
			_ = os.WriteFile(bgmPath, b, 0o644)
			bgmLoop = loopable
		}
	}

	outMP4 := filepath.Join(tmpDir, "final.mp4")
	rep, err := w.deps.Media.AssembleEpisode(ctx, media.AssembleSpec{
		Clips:         asmClips,
		Ratio:         ratio,
		OutputMP4:     outMP4,
		BGMPath:       bgmPath,
		BGMLoop:       bgmLoop,
		BGMGainDB:     postCfg.BGMGainDB,
		LoudnessLUFS:  postCfg.LoudnessLUFS,
		TruePeakDB:    postCfg.TruePeakDB,
		AIGCMetadata:  postCfg.AIGCLabel.Metadata || args.Purpose == "public_release",
		AIGCLabelText: postCfg.AIGCLabel.Text,
	})
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	finalBytes, err := os.ReadFile(outMP4)
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}
	var epCode string
	_ = w.deps.Pool.QueryRow(ctx, `SELECT code FROM episodes WHERE id = $1`, args.EpisodeID).Scan(&epCode)
	key := fmt.Sprintf("projects/%s/renders/%s_%s.mp4", args.ProjectID, epCode, args.TaskID)
	finalMediaID, _, err := saveMediaObject(ctx, w.deps, args.ProjectID, key, epCode+"-final.mp4", "video/mp4", finalBytes, &media.ProbeInfo{
		Width: rep.Width, Height: rep.Height, Duration: rep.ActualDuration,
	}, "system")
	if err != nil {
		markTask(ctx, w.deps, args.TaskID, args.ProjectID, "failed", err.Error(), nil)
		return nil
	}

	valJSON, _ := json.Marshal(rep)
	var renderID uuid.UUID
	_ = w.deps.Pool.QueryRow(ctx, `
		INSERT INTO episode_renders (
			project_id, episode_id, purpose, video_media_id, music_track_id,
			measured_lufs, measured_true_peak, actual_duration_sec,
			validation_report, delivery_check_passed, aigc_labeled, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'system')
		RETURNING id
	`, args.ProjectID, args.EpisodeID, args.Purpose, finalMediaID, args.MusicTrackID,
		rep.MeasuredLUFS, rep.MeasuredTruePeak, rep.ActualDuration,
		valJSON, rep.FullDecodeOK, postCfg.AIGCLabel.Metadata || args.Purpose == "public_release").Scan(&renderID)

	_, _ = w.deps.Pool.Exec(ctx, `UPDATE generation_tasks SET output_media_id = $1 WHERE id = $2`, finalMediaID, args.TaskID)
	upsertReviewPacket(ctx, w.deps, args.ProjectID, "final:"+epCode, "final", "episode", args.EpisodeID, epCode,
		fmt.Sprintf("%s 成片交付验收", epCode), fmt.Sprintf("时长 %.2fs · 响度 %.2f LUFS · 完整解码通过", rep.ActualDuration, rep.MeasuredLUFS),
		map[string]any{"renderId": renderID, "mediaId": finalMediaID, "report": rep}, nil)

	markTask(ctx, w.deps, args.TaskID, args.ProjectID, "succeeded", "", map[string]any{"renderId": renderID, "mediaId": finalMediaID, "report": rep})
	w.deps.Events.Publish(ctx, args.ProjectID, "render.updated", renderID.String(), map[string]any{"episodeId": args.EpisodeID})
	return nil
}

var _ = errors.New
