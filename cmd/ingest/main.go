// Command ingest อ่าน drop job แล้วแปลงเป็น HLS อัปขึ้น storage + บันทึกลง DB
//
// รันเป็นเครื่องมือแยกจาก API server (แตะ ffmpeg + S3 + DB โดยตรง)
// ใช้: .\run.ps1 ingest   หรือ   go run ./cmd/ingest
//
// อ่านค่าจาก .env เดียวกับ API server + เพิ่มกลุ่ม STORAGE_* / INGEST_DROP_DIR
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/mpaman/aniwaku-backend/internal/ingest"
	"github.com/mpaman/aniwaku-backend/internal/platform/config"
	"github.com/mpaman/aniwaku-backend/internal/platform/postgres"
	"github.com/mpaman/aniwaku-backend/internal/platform/storage"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("ingest ล้มเหลว", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// โหลด .env + ได้ DATABASE_URL (ใช้ loader เดียวกับ API server)
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx := context.Background()
	db, err := postgres.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	store, err := storage.New(
		getEnv("STORAGE_ENDPOINT", "localhost:59000"),
		getEnv("STORAGE_ACCESS_KEY", "aniwaku"),
		getEnv("STORAGE_SECRET_KEY", "aniwaku_dev_minio"),
		getEnv("STORAGE_BUCKET", "aniwaku-media"),
		os.Getenv("STORAGE_USE_SSL") == "true",
	)
	if err != nil {
		return err
	}
	if err := store.EnsureBucket(ctx); err != nil {
		return err
	}
	// dev: เปิด public-read ให้ signed URL (MinIO เมิน ?exp&sig) เล่นได้
	// prod (R2 + edge) ไม่ต้องเรียก — edge เป็นคนคุมสิทธิ์
	if !cfg.IsProduction() {
		if err := store.MakePublicRead(ctx); err != nil {
			return err
		}
	}

	dropDir := getEnv("INGEST_DROP_DIR", `D:\aniwaku-drop`)
	slog.Info("เริ่ม ingest", "dropDir", dropDir)
	return ingest.NewService(db, store, dropDir).Run(ctx)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
