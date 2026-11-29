package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nex_drama/server/internal/jobs"
)

func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	defer file.Close()

	var projectID *uuid.UUID
	if rawPID := strings.TrimSpace(r.FormValue("projectId")); rawPID != "" {
		if pid, err := uuid.Parse(rawPID); err == nil {
			projectID = &pid
		}
	}

	data, err := io.ReadAll(io.LimitReader(file, 128<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".bin"
	}
	scope := "shared"
	if projectID != nil {
		scope = "projects/" + projectID.String()
	}
	objectKey := fmt.Sprintf("%s/uploads/%s%s", scope, uuid.NewString(), ext)
	put, err := s.Storage.Put(r.Context(), objectKey, bytes.NewReader(data), int64(len(data)), mimeType)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "上传存储失败: "+err.Error())
		return
	}

	// Best-effort probe for dimensions/duration
	var wPtr, hPtr *int
	var durPtr *float64
	if tmp, err := os.CreateTemp("", "probe-*"+ext); err == nil {
		_, _ = tmp.Write(data)
		tmp.Close()
		if info, err := s.Media.Probe(r.Context(), tmp.Name()); err == nil {
			if info.Width > 0 {
				ww, hh := info.Width, info.Height
				wPtr, hPtr = &ww, &hh
			}
			if info.Duration > 0 {
				d := info.Duration
				durPtr = &d
			}
		}
		_ = os.Remove(tmp.Name())
	}

	uid, _ := currentActor(r)
	var mediaID uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO media_objects (
			project_id, storage_driver, object_key, filename, mime_type,
			size_bytes, sha256, width, height, duration_sec, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id
	`, projectID, s.Storage.Driver(), put.ObjectKey, header.Filename, mimeType,
		put.SizeBytes, put.SHA256, wPtr, hPtr, durPtr, uid).Scan(&mediaID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": mediaID, "url": "/api/v1/media/" + mediaID.String(),
		"filename": header.Filename, "mimeType": mimeType,
		"sizeBytes": put.SizeBytes, "sha256": put.SHA256,
		"width": wPtr, "height": hPtr, "durationSec": durPtr,
	})
}

// handleMediaServe proxies private OSS / local media through admin authentication with HTTP Range support.
func (s *Server) handleMediaServe(w http.ResponseWriter, r *http.Request) {
	mediaID, err := parseUUID(r.PathValue("mediaId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid media id")
		return
	}
	var objectKey, mimeType string
	if err := s.Pool.QueryRow(r.Context(), `SELECT object_key, mime_type FROM media_objects WHERE id = $1`, mediaID).
		Scan(&objectKey, &mimeType); err != nil {
		writeErr(w, http.StatusNotFound, "媒体文件不存在")
		return
	}
	res, err := s.Storage.Get(r.Context(), objectKey, r.Header.Get("Range"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "读取存储对象失败")
		return
	}
	defer res.Body.Close()

	ct := res.ContentType
	if ct == "" {
		ct = mimeType
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if res.AcceptRanges != "" {
		w.Header().Set("Accept-Ranges", res.AcceptRanges)
	}
	if res.ContentRange != "" {
		w.Header().Set("Content-Range", res.ContentRange)
	}
	if res.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, res.Body)
}

func (s *Server) handleListMusic(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, title, artist, mood_tags, media_id, duration_sec, loopable,
		       license_name, source_url, attribution, license_verified, usage_scope, created_at
		FROM music_tracks ORDER BY created_at DESC LIMIT 200
	`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, mediaID uuid.UUID
		var title, artist, lic, srcURL, attr string
		var dur float64
		var loopable, verified bool
		var moods, scope json.RawMessage
		var at time.Time
		if rows.Scan(&id, &title, &artist, &moods, &mediaID, &dur, &loopable, &lic, &srcURL, &attr, &verified, &scope, &at) == nil {
			items = append(items, map[string]any{
				"id": id, "title": title, "artist": artist, "moodTags": moods,
				"mediaId": mediaID, "audioUrl": "/api/v1/media/" + mediaID.String(),
				"durationSec": dur, "loopable": loopable, "licenseName": lic,
				"sourceUrl": srcURL, "attribution": attr, "licenseVerified": verified,
				"usageScope": scope, "createdAt": at,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateMusic(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title           string          `json:"title"`
		Artist          string          `json:"artist"`
		MoodTags        json.RawMessage `json:"moodTags"`
		MediaID         uuid.UUID       `json:"mediaId"`
		DurationSec     float64         `json:"durationSec"`
		Loopable        bool            `json:"loopable"`
		LicenseName     string          `json:"licenseName"`
		SourceURL       string          `json:"sourceUrl"`
		Attribution     string          `json:"attribution"`
		LicenseVerified bool            `json:"licenseVerified"`
		UsageScope      json.RawMessage `json:"usageScope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Title) == "" || body.MediaID == uuid.Nil {
		writeErr(w, http.StatusBadRequest, "曲名和音频文件不能为空")
		return
	}
	if len(body.MoodTags) == 0 {
		body.MoodTags = json.RawMessage("[]")
	}
	if len(body.UsageScope) == 0 {
		body.UsageScope = json.RawMessage(`{"platforms":[],"uses":[]}`)
	}
	uid, _ := currentActor(r)
	var id uuid.UUID
	err := s.Pool.QueryRow(r.Context(), `
		INSERT INTO music_tracks (
			title, artist, mood_tags, media_id, duration_sec, loopable,
			license_name, source_url, attribution, license_verified, usage_scope, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id
	`, strings.TrimSpace(body.Title), body.Artist, body.MoodTags, body.MediaID, body.DurationSec,
		body.Loopable, body.LicenseName, body.SourceURL, body.Attribution, body.LicenseVerified, body.UsageScope, uid).Scan(&id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleUpdateMusic(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("musicId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid music id")
		return
	}
	var body struct {
		Title           *string         `json:"title"`
		Loopable        *bool           `json:"loopable"`
		LicenseName     *string         `json:"licenseName"`
		SourceURL       *string         `json:"sourceUrl"`
		Attribution     *string         `json:"attribution"`
		LicenseVerified *bool           `json:"licenseVerified"`
		UsageScope      json.RawMessage `json:"usageScope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err = s.Pool.Exec(r.Context(), `
		UPDATE music_tracks SET
			title = COALESCE($1, title),
			loopable = COALESCE($2, loopable),
			license_name = COALESCE($3, license_name),
			source_url = COALESCE($4, source_url),
			attribution = COALESCE($5, attribution),
			license_verified = COALESCE($6, license_verified),
			usage_scope = COALESCE($7, usage_scope)
		WHERE id = $8
	`, body.Title, body.Loopable, body.LicenseName, body.SourceURL, body.Attribution,
		body.LicenseVerified, nilIfEmptyJSON(body.UsageScope), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleDeleteMusic(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUID(r.PathValue("musicId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid music id")
		return
	}
	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM music_tracks WHERE id = $1`, id)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAssembleEpisode(w http.ResponseWriter, r *http.Request) {
	epID, err := parseUUID(r.PathValue("epId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid episode id")
		return
	}
	var body struct {
		Purpose      string     `json:"purpose"` // preview | public_release
		MusicTrackID *uuid.UUID `json:"musicTrackId"`
	}
	_ = decodeJSON(r, &body)
	if body.Purpose == "" {
		body.Purpose = "preview"
	}
	var projectID uuid.UUID
	var epCode string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM episodes WHERE id=$1`, epID).Scan(&projectID, &epCode); err != nil {
		writeErr(w, http.StatusNotFound, "剧集不存在")
		return
	}
	taskID, err := s.enqueueSimpleTask(r.Context(), r, projectID, "video_assemble", "episode", epID, epCode, jobs.EpisodeAssembleArgs{
		ProjectID: projectID, EpisodeID: epID, Purpose: body.Purpose, MusicTrackID: body.MusicTrackID,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.logAudit(r.Context(), projectID, r, "剪辑", "assemble", "episode.assemble_queued", epCode, "提交成片合成任务（"+body.Purpose+"）", map[string]any{"taskId": taskID})
	writeJSON(w, http.StatusAccepted, map[string]any{"taskId": taskID, "status": "queued"})
}

func (s *Server) handleImportEpisodeRender(w http.ResponseWriter, r *http.Request) {
	epID, err := parseUUID(r.PathValue("epId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid episode id")
		return
	}
	var body struct {
		VideoMediaID        uuid.UUID       `json:"videoMediaId"`
		SRTMediaID          *uuid.UUID      `json:"srtMediaId"`
		Purpose             string          `json:"purpose"` // preview | public_release
		MeasuredLufs        *float64        `json:"measuredLufs"`
		MeasuredTruePeak    *float64        `json:"measuredTruePeak"`
		ActualDurationSec   *float64        `json:"actualDurationSec"`
		ValidationReport    json.RawMessage `json:"validationReport"`
		DeliveryCheckPassed *bool           `json:"deliveryCheckPassed"`
		AIGCLabeled         *bool           `json:"aigcLabeled"`
		Note                string          `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.VideoMediaID == uuid.Nil {
		writeErr(w, http.StatusBadRequest, "videoMediaId 不能为空")
		return
	}

	var projectID uuid.UUID
	var epCode string
	if err := s.Pool.QueryRow(r.Context(), `SELECT project_id, code FROM episodes WHERE id=$1`, epID).Scan(&projectID, &epCode); err != nil {
		writeErr(w, http.StatusNotFound, "剧集不存在")
		return
	}
	var mediaDur *float64
	if err := s.Pool.QueryRow(r.Context(), `SELECT duration_sec FROM media_objects WHERE id=$1`, body.VideoMediaID).Scan(&mediaDur); err != nil {
		writeErr(w, http.StatusBadRequest, "videoMediaId 对应的媒体文件不存在")
		return
	}

	purpose := strings.TrimSpace(body.Purpose)
	if purpose != "preview" && purpose != "public_release" {
		purpose = "public_release"
	}
	actualDur := body.ActualDurationSec
	if actualDur == nil {
		actualDur = mediaDur
	}
	report := body.ValidationReport
	if len(report) == 0 || string(report) == "null" {
		report = json.RawMessage("{}")
	}
	passed := true
	if body.DeliveryCheckPassed != nil {
		passed = *body.DeliveryCheckPassed
	}
	aigc := false
	if body.AIGCLabeled != nil {
		aigc = *body.AIGCLabeled
	}
	uid, _ := currentActor(r)

	var renderID uuid.UUID
	err = s.Pool.QueryRow(r.Context(), `
		INSERT INTO episode_renders (
			project_id, episode_id, purpose, video_media_id, srt_media_id,
			measured_lufs, measured_true_peak, actual_duration_sec,
			validation_report, delivery_check_passed, aigc_labeled, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id
	`, projectID, epID, purpose, body.VideoMediaID, body.SRTMediaID,
		body.MeasuredLufs, body.MeasuredTruePeak, actualDur,
		report, passed, aigc, uid).Scan(&renderID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "写入成片记录失败: "+err.Error())
		return
	}

	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = "导入手工剪辑定稿成片（" + purpose + "）"
	}
	s.logAudit(r.Context(), projectID, r, "剪辑", "assemble", "episode.render_imported", epCode, note, map[string]any{"renderId": renderID, "videoMediaId": body.VideoMediaID})
	s.Events.Publish(r.Context(), projectID, "render.created", renderID.String(), map[string]any{"episodeId": epID, "videoMediaId": body.VideoMediaID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":           renderID,
		"episodeId":    epID,
		"episodeCode":  epCode,
		"videoMediaId": body.VideoMediaID,
		"videoUrl":     "/api/v1/media/" + body.VideoMediaID.String(),
		"purpose":      purpose,
	})
}

func (s *Server) queryRenders(ctx context.Context, projectID uuid.UUID) []map[string]any {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.id, r.episode_id, e.code, r.purpose, r.video_media_id, r.srt_media_id,
		       r.measured_lufs, r.measured_true_peak, r.actual_duration_sec,
		       r.validation_report, r.delivery_check_passed, r.aigc_labeled, r.created_at
		FROM episode_renders r
		JOIN episodes e ON e.id = r.episode_id
		WHERE r.project_id = $1
		ORDER BY r.created_at DESC
		LIMIT 50
	`, projectID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, epID uuid.UUID
		var epCode, purpose string
		var vidID, srtID *uuid.UUID
		var lufs, tp, dur *float64
		var report json.RawMessage
		var passed, aigc bool
		var at time.Time
		if rows.Scan(&id, &epID, &epCode, &purpose, &vidID, &srtID, &lufs, &tp, &dur, &report, &passed, &aigc, &at) == nil {
			item := map[string]any{
				"id": id, "episodeId": epID, "episodeCode": epCode, "purpose": purpose,
				"measuredLufs": lufs, "measuredTruePeak": tp, "actualDurationSec": dur,
				"validationReport": report, "deliveryCheckPassed": passed, "aigcLabeled": aigc,
				"createdAt": at,
			}
			if vidID != nil {
				item["videoMediaId"] = vidID
				item["videoUrl"] = "/api/v1/media/" + vidID.String()
			}
			if srtID != nil {
				item["srtUrl"] = "/api/v1/media/" + srtID.String()
			}
			out = append(out, item)
		}
	}
	return out
}

func (s *Server) handleListRenders(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": s.queryRenders(r.Context(), projectID)})
}
