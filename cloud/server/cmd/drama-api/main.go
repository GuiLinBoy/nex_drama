package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nex_drama/server/internal/auth"
	"nex_drama/server/internal/config"
	"nex_drama/server/internal/crypto"
	"nex_drama/server/internal/db"
	"nex_drama/server/internal/domain/media"
	"nex_drama/server/internal/events"
	"nex_drama/server/internal/httpapi"
	"nex_drama/server/internal/jobs"
	"nex_drama/server/internal/mcpserver"
	"nex_drama/server/internal/providers"
	"nex_drama/server/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("database connection failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		slog.Error("database migration failed", "err", err)
		os.Exit(1)
	}

	vault, err := crypto.NewVault(cfg.MasterKey)
	if err != nil {
		slog.Error("vault init failed", "err", err)
		os.Exit(1)
	}

	var store storage.Backend
	if cfg.StorageDriver == "oss" {
		store, err = storage.NewOSSBackend(storage.OSSConfig{
			Region:          cfg.OSSRegion,
			Endpoint:        cfg.OSSEndpoint,
			Bucket:          cfg.OSSBucket,
			Prefix:          cfg.OSSPrefix,
			AccessKeyID:     cfg.OSSAccessKeyID,
			AccessKeySecret: cfg.OSSAccessKeySecret,
		})
	} else {
		store, err = storage.NewLocalBackend(cfg.StorageLocalDir)
	}
	if err != nil {
		slog.Error("storage init failed", "err", err)
		os.Exit(1)
	}

	proc := &media.Processor{
		FFmpegBin:    cfg.FFmpegBin,
		FFprobeBin:   cfg.FFprobeBin,
		FontPath:     cfg.SubtitleFontPath,
		FontBoldPath: cfg.SubtitleFontBoldPath,
	}
	hub := events.NewHub(pool)
	go hub.RunListener(ctx)

	reg := providers.NewRegistry(pool, vault)
	// Optional single-process embedded worker when RUN_EMBEDDED_WORKER=true (handy in local dev)
	embedWorker := os.Getenv("RUN_EMBEDDED_WORKER") == "true"
	riverClient, err := jobs.NewRiverClient(jobs.Deps{
		Pool: pool, Storage: store, Providers: reg, Media: proc, Events: hub,
	}, embedWorker, cfg.WorkerMaxConcurrency)
	if err != nil {
		slog.Error("river client init failed", "err", err)
		os.Exit(1)
	}
	if embedWorker {
		if err := riverClient.Start(ctx); err != nil {
			slog.Error("embedded worker start failed", "err", err)
			os.Exit(1)
		}
		defer riverClient.Stop(context.Background())
	}

	authenticator := auth.NewAuthenticator(auth.Options{
		ServiceURL:          cfg.UserCenterURL,
		LoginURL:            cfg.UserCenterLoginURL,
		PublicOrigin:        cfg.PublicOrigin,
		RequireAdmin:        cfg.AuthRequireAdmin,
		DevAuthBypass:       cfg.DevAuthBypass,
		DevAdminUserID:      cfg.DevAdminUserID,
		DevAdminDisplayName: cfg.DevAdminDisplayName,
		MCPBearerToken:      cfg.MCPBearerToken,
	})

	apiSrv := &httpapi.Server{
		Cfg:       cfg,
		Pool:      pool,
		Auth:      authenticator,
		Vault:     vault,
		Storage:   store,
		Providers: reg,
		Media:     proc,
		Events:    hub,
		River:     riverClient,
		MCP:       mcpserver.NewHandler(pool),
	}

	httpSrv := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		slog.Info("nex-drama API listening", "addr", cfg.APIAddr, "storage", store.Driver(), "adminOnly", cfg.AuthRequireAdmin, "embeddedWorker", embedWorker)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	slog.Info("nex-drama API stopped")
}
