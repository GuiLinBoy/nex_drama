package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nex_drama/server/internal/domain/media"
	"nex_drama/server/internal/domain/review"
	"nex_drama/server/internal/storage"
)

type legacyProject struct {
	Title               string `json:"title"`
	Mode                string `json:"mode"`
	Genre               string `json:"genre"`
	Ratio               string `json:"ratio"`
	CharacterSheetRatio string `json:"character_sheet_ratio"`
	TargetDuration      int    `json:"target_duration"`
	MaxRevisions        int    `json:"max_revisions"`
	Image               struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	} `json:"image"`
	Video struct {
		Provider        string `json:"provider"`
		Model           string `json:"model"`
		DraftResolution string `json:"draft_resolution"`
		FinalResolution string `json:"final_resolution"`
		UseContextIR    bool   `json:"use_context_ir"`
		Audio           string `json:"audio"`
	} `json:"video"`
	Post   json.RawMessage `json:"post"`
	Source struct {
		Path  string `json:"path"`
		Range string `json:"range"`
	} `json:"source"`
}

type legacyAsset struct {
	ID            string `json:"id"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Detail        string `json:"detail"`
	Prompt        string `json:"prompt"`
	Image         string `json:"image"`
	Status        string `json:"status"`
	SourceAssetID string `json:"source_asset_id"`
	Relation      string `json:"relation"`
}

type legacyClip struct {
	ID          string   `json:"id"`
	Episode     string   `json:"episode"`
	Duration    int      `json:"duration"`
	Assets      []string `json:"assets"`
	Prompt      string   `json:"prompt"`
	Video       string   `json:"video"`
	Status      string   `json:"status"`
	SourceStory string   `json:"source_story"`
	Draft       *struct {
		Status string `json:"status"`
		Video  string `json:"video"`
	} `json:"draft"`
}

type legacyRegistry struct {
	Jobs map[string]legacyRunJob `json:"jobs"`
}

type legacyRunJob struct {
	JobID      string   `json:"job_id"`
	Clip       string   `json:"clip"`
	Attempt    int      `json:"attempt"`
	Mode       string   `json:"mode"`
	Prompt     *string  `json:"prompt"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Seconds    int      `json:"seconds"`
	Seed       int64    `json:"seed"`
	Lora       bool     `json:"lora"`
	Refs       []string `json:"refs"`
	FirstFrame string   `json:"first_frame"`
	LastFrame  string   `json:"last_frame"`
	Submitted  float64  `json:"submitted"`
	Started    float64  `json:"started"`
	Status     string   `json:"status"`
	Error      *string  `json:"error"`
	GenSeconds *float64 `json:"gen_seconds"`
}

type legacyCheckJSON struct {
	Probe struct {
		Duration      float64 `json:"duration"`
		Width         int     `json:"width"`
		Height        int     `json:"height"`
		FPS           float64 `json:"fps"`
		Audio         bool    `json:"audio"`
		AudioRate     string  `json:"audio_rate"`
		AudioChannels int     `json:"audio_channels"`
	} `json:"probe"`
	Detect struct {
		Black        [][2]float64 `json:"black"`
		FreezeStarts []float64    `json:"freeze_starts"`
		LoudnessLUFS *float64     `json:"loudness_lufs"`
		TruePeakDBFS *float64     `json:"true_peak_dbfs"`
	} `json:"detect"`
	Sheet struct {
		Times []float64 `json:"times"`
	} `json:"sheet"`
	FirstFrameSSIM *float64 `json:"first_frame_ssim"`
	AutoIssues     []string `json:"auto_issues"`
	AutoPass       bool     `json:"auto_pass"`
}

type mediaMeta struct {
	ID       uuid.UUID
	SHA256   string
	Width    int
	Height   int
	Duration float64
}

type importer struct {
	pool      *pgxpool.Pool
	store     storage.Backend
	proc      *media.Processor
	projectID uuid.UUID
	owner     string
	mediaCnt  int
}

func (im *importer) ingestFile(ctx context.Context, localPath, relKey string) (*mediaMeta, error) {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(localPath))
	mimeType := "application/octet-stream"
	switch ext {
	case ".png":
		mimeType = "image/png"
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".webp":
		mimeType = "image/webp"
	case ".mp4":
		mimeType = "video/mp4"
	case ".wav":
		mimeType = "audio/wav"
	case ".mp3":
		mimeType = "audio/mpeg"
	}

	key := fmt.Sprintf("projects/%s/import/%s", im.projectID, strings.TrimLeft(strings.ReplaceAll(relKey, "\\", "/"), "/"))
	put, err := im.store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), mimeType)
	if err != nil {
		return nil, err
	}

	var w, h int
	var dur float64
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			w, h = cfg.Width, cfg.Height
		}
	} else if ext == ".mp4" || ext == ".wav" || ext == ".mp3" {
		if info, err := im.proc.Probe(ctx, localPath); err == nil && info != nil {
			w, h, dur = info.Width, info.Height, info.Duration
		}
	}

	var wPtr, hPtr *int
	var dPtr *float64
	if w > 0 && h > 0 {
		wPtr, hPtr = &w, &h
	}
	if dur > 0 {
		dPtr = &dur
	}

	var id uuid.UUID
	err = im.pool.QueryRow(ctx, `
		INSERT INTO media_objects (
			project_id, storage_driver, object_key, filename, mime_type,
			size_bytes, sha256, width, height, duration_sec, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id
	`, im.projectID, im.store.Driver(), put.ObjectKey, filepath.Base(localPath),
		mimeType, put.SizeBytes, put.SHA256, wPtr, hPtr, dPtr, im.owner).Scan(&id)
	if err != nil {
		return nil, err
	}
	im.mediaCnt++
	return &mediaMeta{ID: id, SHA256: put.SHA256, Width: w, Height: h, Duration: dur}, nil
}

func mapResolution(r string) string {
	switch strings.ToUpper(strings.TrimSpace(r)) {
	case "480P":
		return "480P"
	case "720P", "768P":
		return "720P"
	case "1080P":
		return "1080P"
	case "2K":
		return "2K"
	case "4K":
		return "4K"
	default:
		return "1080P"
	}
}

func readTextIfExists(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
}

func firstNonEmptyLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimSpace(ln)
		if t != "" && !strings.HasPrefix(t, "#") {
			if len([]rune(t)) > 120 {
				return string([]rune(t)[:120]) + "…"
			}
			return t
		}
	}
	return ""
}

func convertCheckReport(raw []byte) (json.RawMessage, *bool) {
	var lc legacyCheckJSON
	if err := json.Unmarshal(raw, &lc); err != nil {
		return json.RawMessage("{}"), nil
	}
	audioCodec := ""
	if lc.Probe.Audio {
		audioCodec = "aac"
	}
	var sr int
	if lc.Probe.AudioRate != "" {
		fmt.Sscanf(lc.Probe.AudioRate, "%d", &sr)
	}
	rep := media.SelfCheckReport{
		Probe: &media.ProbeInfo{
			Width:      lc.Probe.Width,
			Height:     lc.Probe.Height,
			Duration:   lc.Probe.Duration,
			SampleRate: sr,
			Channels:   lc.Probe.AudioChannels,
			VideoCodec: "h264",
			AudioCodec: audioCodec,
		},
		BlackRanges:    lc.Detect.Black,
		FreezeStarts:   lc.Detect.FreezeStarts,
		LoudnessLUFS:   lc.Detect.LoudnessLUFS,
		TruePeakDBFS:   lc.Detect.TruePeakDBFS,
		FirstFrameSSIM: lc.FirstFrameSSIM,
		SheetTimes:     lc.Sheet.Times,
		AutoIssues:     lc.AutoIssues,
		AutoPass:       lc.AutoPass,
	}
	if rep.BlackRanges == nil {
		rep.BlackRanges = [][2]float64{}
	}
	if rep.FreezeStarts == nil {
		rep.FreezeStarts = []float64{}
	}
	if rep.AutoIssues == nil {
		rep.AutoIssues = []string{}
	}
	b, _ := json.Marshal(rep)
	ap := lc.AutoPass
	return b, &ap
}

func main() {
	projectDir := flag.String("project-dir", "", "Path to legacy project directory (containing project.json)")
	runsDir := flag.String("runs-dir", "", "Optional path to h3_colab/runs directory")
	dbURL := flag.String("database-url", os.Getenv("DATABASE_URL"), "PostgreSQL DSN")
	storageDir := flag.String("storage-dir", os.Getenv("STORAGE_LOCAL_DIR"), "Local media storage root directory")
	owner := flag.String("owner", "dev-admin", "Owner user ID")
	replace := flag.Bool("replace", false, "Delete existing project with the same title before importing")
	flag.Parse()

	if *projectDir == "" {
		log.Fatal("-project-dir is required")
	}
	if *dbURL == "" {
		*dbURL = "postgres://nex_drama:nex_drama_dev@127.0.0.1:5432/nex_drama?sslmode=disable"
	}
	if *storageDir == "" {
		*storageDir = `d:\ProgrammingProjects\nex_drama\data\media`
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, *dbURL)
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	store, err := storage.NewLocalBackend(*storageDir)
	if err != nil {
		log.Fatalf("init local storage: %v", err)
	}
	proc := &media.Processor{}

	// 1. Read project.json
	projBytes, err := os.ReadFile(filepath.Join(*projectDir, "project.json"))
	if err != nil {
		log.Fatalf("read project.json: %v", err)
	}
	var lp legacyProject
	if err := json.Unmarshal(projBytes, &lp); err != nil {
		log.Fatalf("parse project.json: %v", err)
	}

	if *replace {
		var oldID uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT id FROM projects WHERE title=$1 LIMIT 1`, lp.Title).Scan(&oldID); err == nil {
			log.Printf("replacing existing project %q (%s)...", lp.Title, oldID)
			if _, err := pool.Exec(ctx, `DELETE FROM projects WHERE id=$1`, oldID); err != nil {
				log.Fatalf("delete existing project: %v", err)
			}
		}
	}

	conventionsMD := readTextIfExists(filepath.Join(*projectDir, "作品约定.md"))
	outlineTxt := readTextIfExists(filepath.Join(*projectDir, "大纲.txt"))
	continuityMD := readTextIfExists(filepath.Join(*projectDir, "单集制作", "EP001", "衔接表-EP001.md"))
	sourceTxt := ""
	sourceTitle := "原稿剧本"
	if lp.Source.Path != "" {
		sourceTxt = readTextIfExists(filepath.Join(*projectDir, filepath.FromSlash(lp.Source.Path)))
		sourceTitle = filepath.Base(lp.Source.Path)
	}

	visualBible := `画风基准：写实二战历史电影质感，阴天正午的漫射自然光，天空是明亮均匀的乳白色阴天、几乎看不到云的纹理，远处一层薄雾，低对比、色彩自然克制，黄绿相间、即将成熟的麦田，长焦纪实镜头。
画面净度：画面是干净的原始镜头，不出现任何字幕、标题、时间地点、水印、黑场或变速，所有后期元素一律留给剪辑/调色阶段。
生成禁区（L007）：生成阶段不写胶片颗粒，避免后续超分时将颗粒放大为干裂纹；颗粒与调色在后期统一叠加。`

	continuityBible := `• 方向统一：威胁来自画面右侧（西）；战车、马车、难民、飞机一律从右往左行进；人物看威胁朝右、目送离去朝左。
• 同一山坡：Clip00001 / 00003 / 00004 共用同一道平缓光秃长坡（对照 S00005）；03 坡顶空无一物，揭示留给 04。
• 农民帽子：02–07 镜 1 戴黑色贝雷帽；07 镜 2 蹲下护住男孩时滑落出画；08–09 无帽、灰褐色短发凌乱（09 用 C00001-B）。
• 道具接戏：02–03 农民握镰刀、男孩抱麦束；04 镜 2 扔下镰刀、麦束散落；05 起两人空手。
• 人群规模：固定七八名逃难村民 + 一辆棕色挽马马车（S00006）；02–07 在土路，08 已远去，09 停在右侧远处。
• 远方黑烟：08 之前无烟；08 村庄地平线一缕细烟；09 升起两道黑烟并在 6–8 秒变浓。
• 飞机高度：全片飞机只在极高空飞行，仅为小小的深色剪影，绝不俯冲或低空掠过麦田。`

	complianceRules := `• 全片所有载具、军机与军服一律素净纯色涂装，严禁任何铁十字、卐字、政治符号、编号、条纹或文字。
• 规避先验补画（L004）：敏感载具与飞机保持远景/剪影或运动模糊，避免近景机腹/车身特写。
• 强制抽帧核查：每支生成的视频 Take 必须通过 4×2 抽帧大拼板逐帧目检，一旦发现任何自动补画徽记立即废弃重出。`

	stylePrompt := "写实二战历史电影质感，阴天正午的漫射自然光，明亮均匀的乳白色阴天、几乎看不到云的纹理，远处一层薄雾，黄绿相间、即将成熟的麦田，长焦纪实镜头"
	desc := "1939年9月1日波兰西部麦田 · 全程无台词反战写实短剧（完整导入自真实生产工程：含 11 项资产多版本演进、9 段主分镜 + Clip00004W 首尾帧子镜头、4 轮 36 支 Colab 抽卡样片与 4×2 抽帧拼板）"

	res := mapResolution(lp.Video.FinalResolution)
	audioMode := lp.Video.Audio
	if audioMode != "generate" && audioMode != "mute" {
		audioMode = "generate"
	}
	mode := lp.Mode
	if mode != "short" && mode != "series" {
		mode = "series"
	}
	ratio := lp.Ratio
	if ratio == "" {
		ratio = "16:9"
	}
	charRatio := lp.CharacterSheetRatio
	if charRatio == "" {
		charRatio = "16:9"
	}
	targetDur := lp.TargetDuration
	if targetDur <= 0 {
		targetDur = 52
	}
	postCfg := lp.Post
	if len(postCfg) == 0 {
		postCfg = json.RawMessage(`{"loudness_lufs":-14,"true_peak_db":-1,"bgm_duck_db":12,"subtitles":"srt","burn_subtitles":false}`)
	}

	var projectID uuid.UUID
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (
			owner_user_id, title, description, genre, mode, ratio, character_sheet_ratio,
			target_duration_sec, max_revisions, workflow_mode, library_status, spec_status,
			image_model, video_model, video_resolution, video_audio_mode, use_context_ir,
			style_prompt, conventions_md, continuity_bible, visual_style_bible, compliance_rules, post_config
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'streamlined','in_progress','approved',$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		RETURNING id
	`, *owner, lp.Title, desc, lp.Genre, mode, ratio, charRatio,
		targetDur, maxInt(lp.MaxRevisions, 2), lp.Image.Model, lp.Video.Model, res, audioMode, lp.Video.UseContextIR,
		stylePrompt, conventionsMD, continuityBible, visualBible, complianceRules, postCfg).Scan(&projectID)
	if err != nil {
		log.Fatalf("insert project: %v", err)
	}

	im := &importer{pool: pool, store: store, proc: proc, projectID: projectID, owner: *owner}

	// Default budgets
	_, _ = pool.Exec(ctx, `
		INSERT INTO budget_batches (project_id, name, kind, unit, limit_amount, created_by)
		VALUES ($1,'EP001-视频定稿','video','points',1000,$2),
		       ($1,'EP001-参考图','image','images',60,$2),
		       ($1,'EP001-旁白配音','speech','points',200,$2)
	`, projectID, *owner)

	// Documents
	docCount := 0
	insertDoc := func(docType, title, content string, order int) {
		if strings.TrimSpace(content) == "" {
			return
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO source_documents (project_id, doc_type, title, content_text, sha256, sort_order, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
		`, projectID, docType, title, content, review.Digest(content), order, *owner)
		if err == nil {
			docCount++
		}
	}
	insertDoc("source", sourceTitle, sourceTxt, 1)
	insertDoc("outline", "《九月的麦浪》大纲", outlineTxt, 2)
	insertDoc("style_guide", "作品约定（八轮真实迭代决策）", conventionsMD, 3)
	insertDoc("style_guide", "EP001 镜头衔接表（连续性规划）", continuityMD, 4)

	// Episode EP001
	var epID uuid.UUID
	err = pool.QueryRow(ctx, `
		INSERT INTO episodes (project_id, code, title, synopsis, target_duration_sec, sort_order, status)
		VALUES ($1,'EP001','第一幕：麦浪与铁蹄',$2,$3,1,'in_progress') RETURNING id
	`, projectID, "1939年9月1日波兰西部麦田，阴天正午漫射光下，波兰中年农民与男孩及逃难人群被宽正面散开推进的铁灰履带战车与高空螺旋桨机群合围。", targetDur).Scan(&epID)
	if err != nil {
		log.Fatalf("insert episode: %v", err)
	}

	// 2. Import Assets + Multi-version history
	assetsBytes, err := os.ReadFile(filepath.Join(*projectDir, "assets.json"))
	if err != nil {
		log.Fatalf("read assets.json: %v", err)
	}
	var legacyAssets []legacyAsset
	if err := json.Unmarshal(assetsBytes, &legacyAssets); err != nil {
		log.Fatalf("parse assets.json: %v", err)
	}

	assetIDByCode := map[string]uuid.UUID{}
	assetMetaByCode := map[string]*mediaMeta{}
	assetStatusByCode := map[string]string{}
	assetNameByCode := map[string]string{}
	totalVersions := 0

	// Pass 1: create asset rows & ingest every chronological PNG version
	for _, la := range legacyAssets {
		detailTxt := readTextIfExists(filepath.Join(*projectDir, filepath.FromSlash(la.Detail)))
		promptTxt := readTextIfExists(filepath.Join(*projectDir, filepath.FromSlash(la.Prompt)))
		visSummary := firstNonEmptyLine(detailTxt)
		status := la.Status
		if status != "planned" && status != "generated" && status != "approved" && status != "failed" {
			status = "generated"
		}

		var aid uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO assets (
				project_id, code, asset_type, name, relation, detail_text, visual_summary, prompt_text, status
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id
		`, projectID, la.ID, la.Type, la.Name, la.Relation, detailTxt, visSummary, promptTxt, status).Scan(&aid)
		if err != nil {
			log.Fatalf("insert asset %s: %v", la.ID, err)
		}
		assetIDByCode[la.ID] = aid
		assetStatusByCode[la.ID] = status
		assetNameByCode[la.ID] = la.Name

		// Discover all PNG versions in the corresponding folder matching "<ID>-*.png"
		folder := map[string]string{"character": "角色", "scene": "场景", "prop": "道具"}[la.Type]
		dirPath := filepath.Join(*projectDir, folder)
		type fileEntry struct {
			path    string
			name    string
			modTime time.Time
		}
		var pngs []fileEntry
		if entries, err := os.ReadDir(dirPath); err == nil {
			prefix := la.ID + "-"
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				name := ent.Name()
				if strings.HasPrefix(name, prefix) && strings.HasSuffix(strings.ToLower(name), ".png") {
					info, _ := ent.Info()
					mt := time.Now()
					if info != nil {
						mt = info.ModTime()
					}
					pngs = append(pngs, fileEntry{
						path:    filepath.Join(dirPath, name),
						name:    name,
						modTime: mt,
					})
				}
			}
		}
		sort.Slice(pngs, func(i, j int) bool {
			if !pngs[i].modTime.Equal(pngs[j].modTime) {
				return pngs[i].modTime.Before(pngs[j].modTime)
			}
			return pngs[i].name < pngs[j].name
		})

		activeImgAbs := filepath.Clean(filepath.Join(*projectDir, filepath.FromSlash(la.Image)))
		var activeMedia *mediaMeta

		for idx, fe := range pngs {
			relKey := fmt.Sprintf("assets/%s/v%02d_%s", la.ID, idx+1, fe.name)
			mm, err := im.ingestFile(ctx, fe.path, relKey)
			if err != nil {
				log.Printf("warn: ingest asset version %s: %v", fe.path, err)
				continue
			}

			stem := strings.TrimSuffix(fe.name, filepath.Ext(fe.name))
			verPrompt := readTextIfExists(filepath.Join(dirPath, stem+".prompt.txt"))
			if verPrompt == "" && strings.HasSuffix(stem, "-16x9") {
				verPrompt = readTextIfExists(filepath.Join(dirPath, strings.TrimSuffix(stem, "-16x9")+".prompt.txt"))
			}
			label := strings.TrimPrefix(stem, la.ID+"-")
			op := "generate"
			if idx > 0 {
				op = "edit"
			}
			verStatus := "candidate"
			note := ""
			if filepath.Clean(fe.path) == activeImgAbs {
				verStatus = "selected"
				activeMedia = mm
				note = "当前定版采用图"
			} else if strings.Contains(stem, "金色") || strings.Contains(stem, "德军") || strings.Contains(stem, "老农") || strings.Contains(stem, "贴地") {
				verStatus = "rejected"
				note = "早期迭代版本（画风改版前或已迭代替换）"
			} else {
				note = "历史迭代版本（可一键回滚切换）"
			}

			sizeLabel := ""
			if mm.Width > 0 && mm.Height > 0 {
				sizeLabel = fmt.Sprintf("%dx%d", mm.Width, mm.Height)
			}

			_, err = pool.Exec(ctx, `
				INSERT INTO asset_versions (
					project_id, asset_id, version_no, label, operation, prompt_text, media_id,
					provider_name, model_name, size_label, status, note, created_by, created_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7,'magpie',$8,$9,$10,$11,$12,$13)
			`, projectID, aid, idx+1, label, op, verPrompt, mm.ID, lp.Image.Model, sizeLabel, verStatus, note, *owner, fe.modTime)
			if err == nil {
				totalVersions++
			}
		}

		// Fallback if active image wasn't matched by prefix scan
		if activeMedia == nil && la.Image != "" {
			if mm, err := im.ingestFile(ctx, activeImgAbs, fmt.Sprintf("assets/%s/active_%s", la.ID, filepath.Base(activeImgAbs))); err == nil {
				activeMedia = mm
				_, _ = pool.Exec(ctx, `
					INSERT INTO asset_versions (
						project_id, asset_id, version_no, label, operation, prompt_text, media_id,
						provider_name, model_name, size_label, status, note, created_by
					) VALUES ($1,$2,1,$3,'generate',$4,$5,'magpie',$6,$7,'selected','当前采用图',$8)
				`, projectID, aid, la.Name, promptTxt, mm.ID, lp.Image.Model, fmt.Sprintf("%dx%d", mm.Width, mm.Height), *owner)
				totalVersions++
			}
		}

		if activeMedia != nil {
			assetMetaByCode[la.ID] = activeMedia
			_, _ = pool.Exec(ctx, `
				UPDATE assets SET image_media_id=$1, fingerprint_sha256=$2, updated_at=NOW() WHERE id=$3
			`, activeMedia.ID, activeMedia.SHA256, aid)
		}
	}

	// Pass 2: link parent_asset_id & bump S00001 updated_at so world-map is the project cover
	for _, la := range legacyAssets {
		if la.SourceAssetID != "" {
			if pid, ok := assetIDByCode[la.SourceAssetID]; ok {
				_, _ = pool.Exec(ctx, `UPDATE assets SET parent_asset_id=$1 WHERE id=$2`, pid, assetIDByCode[la.ID])
			}
		}
	}
	if s1ID, ok := assetIDByCode["S00001"]; ok {
		_, _ = pool.Exec(ctx, `UPDATE assets SET updated_at = NOW() + interval '5 seconds' WHERE id = $1`, s1ID)
	}

	// 3. Import 9 Main Clips + Real Sub-Shot EP001/Clip00004W
	clipsBytes, err := os.ReadFile(filepath.Join(*projectDir, "clips.json"))
	if err != nil {
		log.Fatalf("read clips.json: %v", err)
	}
	var legacyClips []legacyClip
	if err := json.Unmarshal(clipsBytes, &legacyClips); err != nil {
		log.Fatalf("parse clips.json: %v", err)
	}

	continuityNotes := map[string]string{
		"EP001/Clip00001":  "硬切开场闪前钩子 · I2V 锁 S00005 坡顶构图，第 0 秒战车翻坡+贴地履带碾麦",
		"EP001/Clip00002":  "硬切回跳平静田边 · 戴贝雷帽握镰刀、男孩抱麦束，目光追逃难马车向左侧",
		"EP001/Clip00003":  "硬切预兆 · 众人与父子转身望向右侧空坡，鸟群惊飞向左，低频地鸣渐强",
		"EP001/Clip00004":  "硬切战车压境 · 高机位慢揭示（已拆子镜头 4W 用 FLF 锁难民）→ 5s 切父子路边中景丢下镰刀麦束",
		"EP001/Clip00004W": "拆出子镜头（FLF 首尾帧）· 尾帧锁定土路难民像素防滑行，仅战车右→左推进",
		"EP001/Clip00005":  "硬切机群压顶 · 两人空手，高空零散机群右→左飞过，村民与父子路边仰头",
		"EP001/Clip00006":  "硬切冷漠一瞥 · 父子过肩中景，战车从右向左开过，车顶乘员冷漠瞥一眼后驶离",
		"EP001/Clip00007":  "硬切高空压顶 · 飞机只在高空剪影，人群伏低；农民蹲下护男孩时贝雷帽滑落出画",
		"EP001/Clip00008":  "硬切机影扫过 · I2V 锁父子远景首帧 v4，无帽农民撑起身搂住男孩，远处出现履带车辙与一缕细烟",
		"EP001/Clip00009":  "硬切集尾主观视角 · 无帽农民（C00001-B）搂肩背影切主观推近，车队驶向地平线两道变浓黑烟",
	}

	clipIDByCode := map[string]uuid.UUID{}
	clipShortToFull := map[string]string{}
	clipApprovedSeed := map[string]bool{
		"EP001/Clip00003":  true,
		"EP001/Clip00004":  true,
		"EP001/Clip00004W": true,
	}

	// Pre-ingest clip-specific first/last frames
	firstFrameByClip := map[string]*mediaMeta{}
	lastFrameByClip := map[string]*mediaMeta{}
	if s5, ok := assetMetaByCode["S00005"]; ok {
		firstFrameByClip["EP001/Clip00001"] = s5
	}
	c8FFPath := filepath.Join(*projectDir, "单集制作", "EP001", "首帧", "Clip00008-父子远景首帧-v4-16x9.png")
	if mm, err := im.ingestFile(ctx, c8FFPath, "keyframes/Clip00008_first_v4_16x9.png"); err == nil {
		firstFrameByClip["EP001/Clip00008"] = mm
	}
	c4wFFPath := filepath.Join(*projectDir, "单集制作", "EP001", "首帧", "Clip00004-远景首帧-v2-16x9.png")
	if mm, err := im.ingestFile(ctx, c4wFFPath, "keyframes/Clip00004W_first_v2_16x9.png"); err == nil {
		firstFrameByClip["EP001/Clip00004W"] = mm
	}
	c4wLFPath := filepath.Join(*projectDir, "单集制作", "EP001", "首帧", "Clip00004-远景尾帧-v2-16x9-难民锁定.png")
	if mm, err := im.ingestFile(ctx, c4wLFPath, "keyframes/Clip00004W_last_v2_16x9_locked.png"); err == nil {
		lastFrameByClip["EP001/Clip00004W"] = mm
	}

	for idx, lc := range legacyClips {
		promptTxt := readTextIfExists(filepath.Join(*projectDir, filepath.FromSlash(lc.Prompt)))
		genMode := "r2v"
		if lc.ID == "EP001/Clip00001" || lc.ID == "EP001/Clip00008" {
			genMode = "i2v"
		}
		var ffID, lfID *uuid.UUID
		if m := firstFrameByClip[lc.ID]; m != nil {
			ffID = &m.ID
		}
		if m := lastFrameByClip[lc.ID]; m != nil {
			lfID = &m.ID
		}
		dur := lc.Duration
		if dur < 4 || dur > 15 {
			dur = 6
		}
		var cid uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO clips (
				project_id, episode_id, code, sort_order, duration_sec, source_story,
				continuity_reason, prompt_text, gen_mode, first_frame_media_id, last_frame_media_id,
				sampling_steps, use_lora, final_status
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,4,TRUE,'planned') RETURNING id
		`, projectID, epID, lc.ID, idx+1, dur, lc.SourceStory,
			continuityNotes[lc.ID], promptTxt, genMode, ffID, lfID).Scan(&cid)
		if err != nil {
			log.Fatalf("insert clip %s: %v", lc.ID, err)
		}
		clipIDByCode[lc.ID] = cid
		shortCode := lc.ID
		if slash := strings.LastIndex(shortCode, "/"); slash >= 0 {
			shortCode = shortCode[slash+1:]
		}
		clipShortToFull[shortCode] = lc.ID

		for aIdx, aCode := range lc.Assets {
			if aid, ok := assetIDByCode[aCode]; ok {
				_, _ = pool.Exec(ctx, `
					INSERT INTO clip_assets (clip_id, asset_id, role, sort_order)
					VALUES ($1,$2,'reference',$3) ON CONFLICT DO NOTHING
				`, cid, aid, aIdx)
			}
		}
	}

	// Create real sub-shot EP001/Clip00004W if prompt exists
	c4wPromptPath := filepath.Join(*projectDir, "单集制作", "EP001", "视频_Clip00004W.prompt.txt")
	if c4wPrompt := readTextIfExists(c4wPromptPath); c4wPrompt != "" {
		parentID := clipIDByCode["EP001/Clip00004"]
		var ffID, lfID *uuid.UUID
		if m := firstFrameByClip["EP001/Clip00004W"]; m != nil {
			ffID = &m.ID
		}
		if m := lastFrameByClip["EP001/Clip00004W"]; m != nil {
			lfID = &m.ID
		}
		var c4wID uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO clips (
				project_id, episode_id, code, sort_order, duration_sec, source_story,
				continuity_reason, prompt_text, gen_mode, first_frame_media_id, last_frame_media_id,
				parent_clip_id, sampling_steps, use_lora, final_status
			) VALUES ($1,$2,'EP001/Clip00004W',4,5,$3,$4,$5,'flf',$6,$7,$8,4,TRUE,'planned') RETURNING id
		`, projectID, epID,
			"原文/第一幕-九月的麦浪.md#镜头三（拆出远景子镜头：FLF 首尾帧锁难民不动、战车右→左推进）",
			continuityNotes["EP001/Clip00004W"], c4wPrompt, ffID, lfID, parentID).Scan(&c4wID)
		if err != nil {
			log.Fatalf("insert subshot Clip00004W: %v", err)
		}
		clipIDByCode["EP001/Clip00004W"] = c4wID
		clipShortToFull["Clip00004W"] = "EP001/Clip00004W"
		_, _ = pool.Exec(ctx, `
			INSERT INTO clip_assets (clip_id, asset_id, role, sort_order)
			SELECT $1, asset_id, role, sort_order FROM clip_assets WHERE clip_id = $2
			ON CONFLICT DO NOTHING
		`, c4wID, parentID)
	}

	// 4. Import All Colab Runs (MP4 takes + 4x2 contact sheets + SelfCheckReport JSON)
	type importedTake struct {
		takeID       uuid.UUID
		clipCode     string
		clipID       uuid.UUID
		attemptNo    int
		runTag       string
		genMode      string
		localMP4Path string
		media        *mediaMeta
		sheetMedia   *mediaMeta
		autoPass     *bool
		checkJSON    json.RawMessage
		isLegacyVert bool
		createdAt    time.Time
	}
	takesByClip := map[string][]*importedTake{}
	attemptCounter := map[string]int{}
	totalTakes := 0
	totalSheets := 0

	if *runsDir != "" {
		entries, err := os.ReadDir(*runsDir)
		if err != nil {
			log.Printf("warn: read runs-dir %s: %v", *runsDir, err)
		} else {
			var runNames []string
			for _, e := range entries {
				if e.IsDir() {
					runNames = append(runNames, e.Name())
				}
			}
			sort.Strings(runNames)

			for _, runName := range runNames {
				runPath := filepath.Join(*runsDir, runName)
				regBytes, err := os.ReadFile(filepath.Join(runPath, "registry.json"))
				if err != nil {
					continue
				}
				var reg legacyRegistry
				if err := json.Unmarshal(regBytes, &reg); err != nil {
					continue
				}
				runPrompts := map[string]string{}
				if pb, err := os.ReadFile(filepath.Join(runPath, "prompts.json")); err == nil {
					_ = json.Unmarshal(pb, &runPrompts)
				}

				jobsList := make([]legacyRunJob, 0, len(reg.Jobs))
				for _, j := range reg.Jobs {
					jobsList = append(jobsList, j)
				}
				sort.Slice(jobsList, func(i, j int) bool {
					if jobsList[i].Submitted != jobsList[j].Submitted {
						return jobsList[i].Submitted < jobsList[j].Submitted
					}
					if jobsList[i].Clip != jobsList[j].Clip {
						return jobsList[i].Clip < jobsList[j].Clip
					}
					if jobsList[i].Attempt != jobsList[j].Attempt {
						return jobsList[i].Attempt < jobsList[j].Attempt
					}
					return jobsList[i].JobID < jobsList[j].JobID
				})

				for _, job := range jobsList {
					fullCode, ok := clipShortToFull[job.Clip]
					if !ok {
						continue
					}
					clipID := clipIDByCode[fullCode]
					mp4Path := filepath.Join(runPath, "videos", job.JobID+".mp4")
					if _, err := os.Stat(mp4Path); err != nil {
						continue
					}

					vidMeta, err := im.ingestFile(ctx, mp4Path, fmt.Sprintf("runs/%s/videos/%s.mp4", runName, job.JobID))
					if err != nil {
						log.Printf("warn: ingest video %s: %v", mp4Path, err)
						continue
					}

					// Prefer high-res 4x2 review.jpg, fallback to sheet.png
					var sheetMeta *mediaMeta
					reviewJPG := filepath.Join(runPath, "checks", job.JobID+"_review.jpg")
					sheetPNG := filepath.Join(runPath, "checks", job.JobID+"_sheet.png")
					if _, err := os.Stat(reviewJPG); err == nil {
						sheetMeta, _ = im.ingestFile(ctx, reviewJPG, fmt.Sprintf("runs/%s/sheets/%s_review.jpg", runName, job.JobID))
					} else if _, err := os.Stat(sheetPNG); err == nil {
						sheetMeta, _ = im.ingestFile(ctx, sheetPNG, fmt.Sprintf("runs/%s/sheets/%s_sheet.png", runName, job.JobID))
					}
					if sheetMeta != nil {
						totalSheets++
					}

					checkRaw := json.RawMessage("{}")
					var autoPass *bool
					checkPath := filepath.Join(runPath, "checks", job.JobID+"_check.json")
					if cb, err := os.ReadFile(checkPath); err == nil {
						checkRaw, autoPass = convertCheckReport(cb)
					}

					attemptCounter[fullCode]++
					attNo := attemptCounter[fullCode]
					gMode := strings.ToLower(strings.TrimSpace(job.Mode))
					if gMode != "r2v" && gMode != "i2v" && gMode != "flf" {
						gMode = "r2v"
					}
					isVert := job.Height > job.Width || strings.HasPrefix(runName, "20261128")
					tStatus := "done"
					note := ""
					if isVert {
						tStatus = "rejected"
						note = "初版 9:16 竖屏暖金样片（已改版转向 16:9 阴天纪实画风）"
					} else if runName == "20261129-ep001-r3" {
						note = "FLF 首尾帧锁难民实测一次通过（L003 最佳实践）"
					} else if runName == "20261129-ep001-r2" {
						note = "第 2 轮精修抽卡"
					} else {
						note = "16:9 阴天写实改版首轮抽卡"
					}

					promptSnap := runPrompts[job.Clip]
					if job.Prompt != nil && strings.TrimSpace(*job.Prompt) != "" {
						promptSnap = *job.Prompt
					}
					refSnap, _ := json.Marshal(job.Refs)
					if len(refSnap) == 0 || string(refSnap) == "null" {
						refSnap = json.RawMessage("[]")
					}
					createdAt := time.Now()
					if job.Submitted > 1e9 {
						createdAt = time.Unix(int64(job.Submitted), 0)
					}
					var sheetID *uuid.UUID
					if sheetMeta != nil {
						sheetID = &sheetMeta.ID
					}

					var tid uuid.UUID
					err = pool.QueryRow(ctx, `
						INSERT INTO clip_takes (
							project_id, clip_id, attempt_no, run_tag, gen_mode, seed, steps, use_lora,
							resolution, duration_sec, prompt_snapshot, ref_snapshot, media_id, sheet_media_id,
							check_json, auto_pass, status, gen_seconds, provider_driver, provider_task_id,
							note, created_by, created_at, updated_at
						) VALUES ($1,$2,$3,$4,$5,$6,4,$7,'720P',$8,$9,$10,$11,$12,$13,$14,$15,$16,'comfyui',$17,$18,$19,$20,$20)
						RETURNING id
					`, projectID, clipID, attNo, runName, gMode, job.Seed, job.Lora,
						maxInt(job.Seconds, 4), promptSnap, refSnap, vidMeta.ID, sheetID,
						checkRaw, autoPass, tStatus, job.GenSeconds, job.JobID, note, *owner, createdAt).Scan(&tid)
					if err != nil {
						log.Printf("warn: insert clip_take %s: %v", job.JobID, err)
						continue
					}
					totalTakes++
					takesByClip[fullCode] = append(takesByClip[fullCode], &importedTake{
						takeID:       tid,
						clipCode:     fullCode,
						clipID:       clipID,
						attemptNo:    attNo,
						runTag:       runName,
						genMode:      gMode,
						localMP4Path: mp4Path,
						media:        vidMeta,
						sheetMedia:   sheetMeta,
						autoPass:     autoPass,
						checkJSON:    checkRaw,
						isLegacyVert: isVert,
						createdAt:    createdAt,
					})
				}
			}
		}
	}

	// 5. Select winning take per clip, extract tail frame PNG, update clips, and create review_items + hash-chained decisions
	tmpDir, _ := os.MkdirTemp("", "drama-import-tail-*")
	defer os.RemoveAll(tmpDir)

	var seqNo int64
	prevHash := strings.Repeat("0", 64)
	reviewCount := 0
	decisionCount := 0

	// Ordered clip codes for deterministic review order
	orderedClipCodes := make([]string, 0, len(clipIDByCode))
	for _, lc := range legacyClips {
		orderedClipCodes = append(orderedClipCodes, lc.ID)
		if lc.ID == "EP001/Clip00004" {
			if _, ok := clipIDByCode["EP001/Clip00004W"]; ok {
				orderedClipCodes = append(orderedClipCodes, "EP001/Clip00004W")
			}
		}
	}

	for _, fullCode := range orderedClipCodes {
		takes := takesByClip[fullCode]
		if len(takes) == 0 {
			continue
		}
		// Pick latest non-vertical take; fallback to latest overall
		var winner *importedTake
		for i := len(takes) - 1; i >= 0; i-- {
			if !takes[i].isLegacyVert {
				winner = takes[i]
				break
			}
		}
		if winner == nil {
			winner = takes[len(takes)-1]
		}

		// Extract real tail frame for the selected take
		var endFrameID *uuid.UUID
		safeName := strings.ReplaceAll(fullCode, "/", "_")
		tailPath := filepath.Join(tmpDir, safeName+"_tail.png")
		if _, _, err := proc.ExtractTailFrame(ctx, winner.localMP4Path, tailPath); err == nil {
			if tm, err := im.ingestFile(ctx, tailPath, fmt.Sprintf("tailframes/%s_a%d_tail.png", safeName, winner.attemptNo)); err == nil {
				endFrameID = &tm.ID
			}
		}

		finalStatus := "generated"
		if clipApprovedSeed[fullCode] {
			finalStatus = "approved"
		}
		_, _ = pool.Exec(ctx, `UPDATE clip_takes SET status='selected', ending_frame_id=$1, updated_at=NOW() WHERE id=$2`, endFrameID, winner.takeID)
		_, _ = pool.Exec(ctx, `
			UPDATE clips SET selected_take_id=$1, final_media_id=$2, final_ending_frame_id=$3,
			       fingerprint_sha256=$4, final_status=$5, updated_at=NOW()
			WHERE id=$6
		`, winner.takeID, winner.media.ID, endFrameID, winner.media.SHA256, finalStatus, winner.clipID)

		// Create director review packet for this video clip (includes 4x2 sheet + playable MP4 + selfcheck)
		payload := map[string]any{
			"mediaId":   winner.media.ID,
			"takeId":    winner.takeID,
			"attemptNo": winner.attemptNo,
			"runTag":    winner.runTag,
			"genMode":   winner.genMode,
			"autoPass":  winner.autoPass,
			"check":     winner.checkJSON,
		}
		if winner.sheetMedia != nil {
			payload["sheetMediaId"] = winner.sheetMedia.ID
		}
		payloadRaw, _ := json.Marshal(payload)
		fp := review.Digest(map[string]any{"clip": fullCode, "take": winner.takeID, "sha": winner.media.SHA256})
		rvStatus := "pending"
		if finalStatus == "approved" {
			rvStatus = "approved"
		}
		summary := fmt.Sprintf("模式 %s · 选定 Take a%d（批次 %s · 共 %d 次抽卡）", strings.ToUpper(winner.genMode), winner.attemptNo, winner.runTag, len(takes))

		var rvID uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO review_items (
				project_id, review_key, stage, kind, subject_type, subject_id, subject_code,
				title, summary, payload_json, fingerprint_sha256, status, submitted_by
			) VALUES ($1,$2,5,'video','clip',$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id
		`, projectID, "video:"+fullCode, winner.clipID, fullCode,
			fmt.Sprintf("视频片段审片 · %s (a%d)", strings.TrimPrefix(fullCode, "EP001/"), winner.attemptNo),
			summary, payloadRaw, fp, rvStatus, *owner).Scan(&rvID)
		if err == nil {
			reviewCount++
			if rvStatus == "approved" {
				seqNo++
				reqID := fmt.Sprintf("import-%s-%d", projectID.String()[:8], seqNo)
				note := "16:9 阴天画风与方向连续性达标，4×2 抽帧拼板核查无敏感标志，审核通过并采用。"
				if fullCode == "EP001/Clip00004W" {
					note = "FLF 首尾帧锁定难民像素，彻底解决远景人物滑行问题，一次通过并采用。"
				}
				recHash := review.DecisionHash(seqNo, prevHash, reqID, rvID.String(), "approve", note, fp, *owner)
				_, err = pool.Exec(ctx, `
					INSERT INTO review_decisions (
						project_id, review_item_id, seq_no, prev_hash, record_hash,
						request_id, action, note, item_fingerprint, actor_user_id, actor_type
					) VALUES ($1,$2,$3,$4,$5,$6,'approve',$7,$8,$9,'user')
				`, projectID, rvID, seqNo, prevHash, recHash, reqID, note, fp, *owner)
				if err == nil {
					prevHash = recHash
					decisionCount++
				}
			}
		}
	}

	// Create pending image review items for assets still in 'generated' status (not yet approved)
	for _, la := range legacyAssets {
		if assetStatusByCode[la.ID] == "generated" {
			mm := assetMetaByCode[la.ID]
			if mm == nil {
				continue
			}
			payloadRaw, _ := json.Marshal(map[string]any{"mediaId": mm.ID, "assetCode": la.ID})
			fp := review.Digest(map[string]any{"asset": la.ID, "sha": mm.SHA256})
			_, err := pool.Exec(ctx, `
				INSERT INTO review_items (
					project_id, review_key, stage, kind, subject_type, subject_id, subject_code,
					title, summary, payload_json, fingerprint_sha256, status, submitted_by
				) VALUES ($1,$2,3,'image','asset',$3,$4,$5,$6,$7,$8,'pending',$9)
			`, projectID, "image:"+la.ID, assetIDByCode[la.ID], la.ID,
				fmt.Sprintf("参考图定版核验 · %s %s", la.ID, la.Name),
				"gpt-image-2.6 生成，待总导演确认无穿帮后锁定采用", payloadRaw, fp, *owner)
			if err == nil {
				reviewCount++
			}
		}
	}

	// Link pre-seeded lessons citing 九月的麦浪 to this project
	_, _ = pool.Exec(ctx, `UPDATE lessons SET source_project_id=$1 WHERE evidence LIKE '%九月的麦浪%' AND source_project_id IS NULL`, projectID)

	// Audit event
	metaRaw, _ := json.Marshal(map[string]any{
		"documents":     docCount,
		"assets":        len(legacyAssets),
		"assetVersions": totalVersions,
		"clips":         len(clipIDByCode),
		"takes":         totalTakes,
		"sheets":        totalSheets,
		"mediaObjects":  im.mediaCnt,
		"reviews":       reviewCount,
	})
	_, _ = pool.Exec(ctx, `
		INSERT INTO audit_events (project_id, actor_user_id, actor_type, role_name, stage, event_type, target_code, note, meta_json)
		VALUES ($1,$2,'system','总导演','ingest','project.imported',$3,'从真实生产目录完整导入作品、资产多版本与 Colab 抽卡记录',$4)
	`, projectID, *owner, lp.Title, metaRaw)

	// Suppress unused import check if pgx only used indirectly
	_ = pgx.ErrNoRows

	fmt.Printf("IMPORT_OK projectId=%s title=%s docs=%d assets=%d assetVersions=%d clips=%d takes=%d sheets=%d media=%d reviews=%d decisions=%d\n",
		projectID, lp.Title, docCount, len(legacyAssets), totalVersions, len(clipIDByCode), totalTakes, totalSheets, im.mediaCnt, reviewCount, decisionCount)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
