package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"nex_drama/server/internal/config"
	"nex_drama/server/internal/crypto"
	"nex_drama/server/internal/db"
	"nex_drama/server/internal/domain/media"
	"nex_drama/server/internal/events"
	"nex_drama/server/internal/jobs"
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
	reg := providers.NewRegistry(pool, vault)

	worker, err := jobs.NewRiverClient(jobs.Deps{
		Pool: pool, Storage: store, Providers: reg, Media: proc, Events: hub,
	}, true, cfg.WorkerMaxConcurrency)
	if err != nil {
		slog.Error("river worker init failed", "err", err)
		os.Exit(1)
	}

	if err := worker.Start(ctx); err != nil {
		slog.Error("river worker start failed", "err", err)
		os.Exit(1)
	}
	slog.Info("nex-drama worker running", "concurrency", cfg.WorkerMaxConcurrency, "storage", store.Driver())

	<-ctx.Done()
	_ = worker.Stop(context.Background())
	slog.Info("nex-drama worker stopped")
}
