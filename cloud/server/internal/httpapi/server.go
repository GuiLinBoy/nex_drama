package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"nex_drama/server/internal/auth"
	"nex_drama/server/internal/config"
	"nex_drama/server/internal/crypto"
	"nex_drama/server/internal/domain/media"
	"nex_drama/server/internal/events"
	"nex_drama/server/internal/providers"
	"nex_drama/server/internal/storage"
)

type Server struct {
	Cfg       *config.Config
	Pool      *pgxpool.Pool
	Auth      *auth.Authenticator
	Vault     *crypto.Vault
	Storage   storage.Backend
	Providers *providers.Registry
	Media     *media.Processor
	Events    *events.Hub
	River     *river.Client[pgx.Tx]
	MCP       http.Handler
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public health & auth bootstrap routes
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.Pool.Ping(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unhealthy", "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "storage": s.Storage.Driver()})
	})
	mux.HandleFunc("GET /api/v1/auth/session", s.handleSession)
	mux.HandleFunc("GET /api/v1/auth/login", s.handleLoginRedirect)
	mux.HandleFunc("GET /api/v1/auth/logout", s.handleLogoutRedirect)

	// Protected API router (nex_user admin session + CSRF, or MCP Bearer token)
	api := http.NewServeMux()

	// Global settings & configurable AI providers
	api.HandleFunc("GET /api/v1/settings/runtime", s.handleGetRuntimeSettings)
	api.HandleFunc("PATCH /api/v1/settings/runtime", s.handleUpdateRuntimeSettings)
	api.HandleFunc("GET /api/v1/providers", s.handleListProviders)
	api.HandleFunc("POST /api/v1/providers", s.handleCreateProvider)
	api.HandleFunc("PATCH /api/v1/providers/{id}", s.handleUpdateProvider)
	api.HandleFunc("DELETE /api/v1/providers/{id}", s.handleDeleteProvider)
	api.HandleFunc("POST /api/v1/providers/{id}/test", s.handleTestProvider)

	// Projects, documents, episodes & canvas layout
	api.HandleFunc("GET /api/v1/projects", s.handleListProjects)
	api.HandleFunc("POST /api/v1/projects", s.handleCreateProject)
	api.HandleFunc("GET /api/v1/projects/{id}", s.handleGetProject)
	api.HandleFunc("PATCH /api/v1/projects/{id}", s.handleUpdateProject)
	api.HandleFunc("DELETE /api/v1/projects/{id}", s.handleDeleteProject)
	api.HandleFunc("POST /api/v1/projects/{id}/documents", s.handleUpsertDocument)
	api.HandleFunc("DELETE /api/v1/documents/{docId}", s.handleDeleteDocument)
	api.HandleFunc("POST /api/v1/projects/{id}/episodes", s.handleCreateEpisode)
	api.HandleFunc("PATCH /api/v1/episodes/{epId}", s.handleUpdateEpisode)
	api.HandleFunc("GET /api/v1/projects/{id}/canvas-layout", s.handleGetCanvasLayout)
	api.HandleFunc("PUT /api/v1/projects/{id}/canvas-layout", s.handleSaveCanvasLayout)
	api.HandleFunc("GET /api/v1/projects/{id}/events", s.handleProjectSSE)

	// Assets & Voices
	api.HandleFunc("POST /api/v1/projects/{id}/assets", s.handleCreateAsset)
	api.HandleFunc("PATCH /api/v1/assets/{assetId}", s.handleUpdateAsset)
	api.HandleFunc("DELETE /api/v1/assets/{assetId}", s.handleDeleteAsset)
	api.HandleFunc("POST /api/v1/assets/{assetId}/generate", s.handleGenerateAssetImage)
	api.HandleFunc("POST /api/v1/assets/{assetId}/edit", s.handleEditAssetImage)
	api.HandleFunc("POST /api/v1/assets/{assetId}/versions/{versionId}/select", s.handleSelectAssetVersion)
	api.HandleFunc("POST /api/v1/assets/{assetId}/ai-prompt", s.handleAIPromptAsset)
	api.HandleFunc("POST /api/v1/assets/{assetId}/status", s.handleSetAssetStatus)
	api.HandleFunc("GET /api/v1/projects/{id}/voices/audit", s.handleVoiceAudit)
	api.HandleFunc("POST /api/v1/projects/{id}/voices/cut", s.handleCutVoiceTemplate)
	api.HandleFunc("POST /api/v1/voices/{voiceId}/status", s.handleSetVoiceStatus)

	// Clips, Storyboards, Preflight, Takes & AI Generation
	api.HandleFunc("POST /api/v1/projects/{id}/ai-breakdown", s.handleAIBreakdown)
	api.HandleFunc("POST /api/v1/projects/{id}/clips", s.handleCreateClip)
	api.HandleFunc("PATCH /api/v1/clips/{clipId}", s.handleUpdateClip)
	api.HandleFunc("DELETE /api/v1/clips/{clipId}", s.handleDeleteClip)
	api.HandleFunc("POST /api/v1/clips/{clipId}/subshot", s.handleCreateSubshot)
	api.HandleFunc("POST /api/v1/clips/{clipId}/generate-frame", s.handleGenerateClipFrame)
	api.HandleFunc("POST /api/v1/clips/{clipId}/preflight", s.handleClipPreflight)
	api.HandleFunc("POST /api/v1/clips/{clipId}/ai-prompt", s.handleAIPromptClip)
	api.HandleFunc("POST /api/v1/clips/{clipId}/generate-video", s.handleGenerateClipVideo)
	api.HandleFunc("POST /api/v1/clips/{clipId}/takes/import", s.handleImportClipTake)
	api.HandleFunc("POST /api/v1/clips/{clipId}/takes/{takeId}/select", s.handleSelectClipTake)
	api.HandleFunc("POST /api/v1/clips/{clipId}/takes/{takeId}/reject", s.handleRejectClipTake)
	api.HandleFunc("POST /api/v1/clips/{clipId}/takes/{takeId}/cancel", s.handleCancelClipTake)
	api.HandleFunc("POST /api/v1/clips/{clipId}/takes/{takeId}/recheck", s.handleRecheckClipTake)
	api.HandleFunc("POST /api/v1/clips/{clipId}/generate-narration", s.handleGenerateClipNarration)
	api.HandleFunc("POST /api/v1/clips/{clipId}/asr-check", s.handleClipASRCheck)
	api.HandleFunc("POST /api/v1/clips/{clipId}/status", s.handleSetClipStatus)

	// Living Lessons / Pitfalls Knowledge Base
	api.HandleFunc("GET /api/v1/lessons", s.handleListLessons)
	api.HandleFunc("POST /api/v1/lessons", s.handleCreateLesson)
	api.HandleFunc("PATCH /api/v1/lessons/{lessonId}", s.handleUpdateLesson)
	api.HandleFunc("DELETE /api/v1/lessons/{lessonId}", s.handleDeleteLesson)

	// Reviews, Budgets, Tasks, Ledger & Audit
	api.HandleFunc("POST /api/v1/projects/{id}/reviews/decide", s.handleDecideReviews)
	api.HandleFunc("POST /api/v1/projects/{id}/budgets", s.handleCreateBudgetBatch)
	api.HandleFunc("PATCH /api/v1/budgets/{batchId}", s.handleUpdateBudgetBatch)
	api.HandleFunc("GET /api/v1/projects/{id}/tasks", s.handleListTasks)
	api.HandleFunc("POST /api/v1/tasks/{taskId}/reconcile", s.handleReconcileTask)
	api.HandleFunc("POST /api/v1/tasks/{taskId}/cancel", s.handleCancelTask)
	api.HandleFunc("GET /api/v1/projects/{id}/ledger", s.handleListLedger)
	api.HandleFunc("GET /api/v1/projects/{id}/audit", s.handleListAudit)

	// Media proxy, upload, music library & post-production assembly
	api.HandleFunc("POST /api/v1/media/upload", s.handleMediaUpload)
	api.HandleFunc("GET /api/v1/media/{mediaId}", s.handleMediaServe)
	api.HandleFunc("GET /api/v1/music", s.handleListMusic)
	api.HandleFunc("POST /api/v1/music", s.handleCreateMusic)
	api.HandleFunc("PATCH /api/v1/music/{musicId}", s.handleUpdateMusic)
	api.HandleFunc("DELETE /api/v1/music/{musicId}", s.handleDeleteMusic)
	api.HandleFunc("POST /api/v1/episodes/{epId}/assemble", s.handleAssembleEpisode)
	api.HandleFunc("POST /api/v1/episodes/{epId}/renders/import", s.handleImportEpisodeRender)
	api.HandleFunc("GET /api/v1/episodes/{epId}/export-bundle", s.handleExportEpisodeBundle)
	api.HandleFunc("GET /api/v1/projects/{id}/renders", s.handleListRenders)

	protectedAPI := s.Auth.Middleware(api)
	mux.Handle("/api/v1/", protectedAPI)

	if s.MCP != nil {
		mux.Handle("/mcp", s.Auth.Middleware(s.MCP))
		mux.Handle("/mcp/", s.Auth.Middleware(s.MCP))
	}

	// Optional static SPA bundle serving (when built into single container)
	if s.Cfg.StaticDistDir != "" {
		mux.Handle("/", s.spaHandler(s.Cfg.StaticDistDir))
	}

	return securityHeaders(mux)
}

func (s *Server) spaHandler(distDir string) http.Handler {
	absDist, _ := filepath.Abs(distDir)
	fs := http.FileServer(http.Dir(absDist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/mcp") {
			http.NotFound(w, r)
			return
		}
		clean := filepath.Clean(strings.TrimLeft(r.URL.Path, "/"))
		full := filepath.Join(absDist, clean)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(absDist, "index.html"))
	})
}

func (s *Server) handleProjectSSE(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	if _, err := uuid.Parse(projectID); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, unsub := s.Events.Subscribe(projectID)
	defer unsub()

	fmt.Fprintf(w, "event: connected\ndata: {\"projectId\":%q}\n\n", projectID)
	flusher.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			raw, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4*1024*1024))
	if err := dec.Decode(dst); err != nil {
		return errors.New("请求体 JSON 格式无效: " + err.Error())
	}
	return nil
}

func parseUUID(raw string) (uuid.UUID, error) {
	return uuid.Parse(strings.TrimSpace(raw))
}

func currentActor(r *http.Request) (string, string) {
	if s, ok := auth.SessionFromContext(r.Context()); ok {
		return s.UserID, s.ActorType
	}
	return "system", "system"
}

func (s *Server) logAudit(ctx context.Context, projectID uuid.UUID, r *http.Request, role, stage, eventType, targetCode, note string, meta map[string]any) {
	uid, atype := currentActor(r)
	raw, _ := json.Marshal(meta)
	if meta == nil {
		raw = []byte("{}")
	}
	_, _ = s.Pool.Exec(ctx, `
		INSERT INTO audit_events (project_id, actor_user_id, actor_type, role_name, stage, event_type, target_code, note, meta_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`, projectID, uid, atype, role, stage, eventType, targetCode, note, raw)
}
