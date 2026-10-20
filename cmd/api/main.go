// Command api คือ HTTP server หลักของ ANIWAKU
//
// สถาปัตยกรรมตอนนี้เป็น modular monolith: binary เดียว แต่แยกโมดูลชัด
// (catalog / playback / identity / progress) วันที่โมดูลไหนโดนโหลดหนักจริง
// ค่อยตัดออกไปเป็น service แยกได้โดยไม่ต้องรื้อ
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/admin"
	"github.com/mpaman/aniwaku-backend/internal/billing"
	"github.com/mpaman/aniwaku-backend/internal/catalog"
	"github.com/mpaman/aniwaku-backend/internal/community"
	"github.com/mpaman/aniwaku-backend/internal/identity"
	"github.com/mpaman/aniwaku-backend/internal/ingest"
	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/config"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
	"github.com/mpaman/aniwaku-backend/internal/platform/postgres"
	"github.com/mpaman/aniwaku-backend/internal/platform/storage"
	"github.com/mpaman/aniwaku-backend/internal/playback"
	"github.com/mpaman/aniwaku-backend/internal/progress"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server หยุดทำงาน", "err", err)
		os.Exit(1)
	}
}

func run() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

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

	// dev เท่านั้น: upsert บัญชี admin จาก config ให้อัตโนมัติ (ไม่ต้อง register มือ)
	// ห้ามทำใน production เด็ดขาด — บัญชี admin ที่รหัสเดาได้ = ใครก็ยึดระบบได้
	if !cfg.IsProduction() {
		bootstrapDevAdmin(ctx, db,
			getEnv("DEV_ADMIN_EMAIL", "admin@aniwaku.local"),
			getEnv("DEV_ADMIN_PASSWORD", "admin12345"))
	}

	mux := http.NewServeMux()

	// health — ใช้โดย load balancer / Fly.io
	// แยก live กับ ready: live = process ยังอยู่, ready = ต่อ DB ได้จริง
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) {
		httpx.OK(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(pingCtx); err != nil {
			httpx.JSON(w, http.StatusServiceUnavailable, httpx.Envelope{
				Error: &httpx.ErrorBody{Code: "DB_UNAVAILABLE", Message: "ต่อฐานข้อมูลไม่ได้"},
			})
			return
		}
		httpx.OK(w, map[string]string{"status": "ready"})
	})

	// ── โมดูล ──
	cdnBase := os.Getenv("CDN_BASE_URL") // เช่น https://cdn.aniwaku.com
	if cdnBase == "" {
		slog.Warn("ไม่ได้ตั้ง CDN_BASE_URL — API จะคืน object key ดิบแทน URL ของรูป")
	}
	tokens := authz.NewManager(cfg.JWTSecret, cfg.AccessTokenTTL)

	catalog.NewHandler(catalog.NewService(catalog.NewRepo(db), cdnBase)).Register(mux)

	identity.NewHandler(
		identity.NewService(identity.NewRepo(db), tokens, cfg.RefreshTokenTTL),
		tokens,
	).Register(mux)

	community.NewHandler(community.NewService(community.NewRepo(db)), tokens).Register(mux)

	billingProvider, err := newBillingProvider(cfg.IsProduction())
	if err != nil {
		return err
	}
	billing.NewHandler(billing.NewService(billing.NewRepo(db), billingProvider, billing.Config{
		PublicKey:     os.Getenv("OMISE_PUBLIC_KEY"),
		WebhookSecret: os.Getenv("OMISE_WEBHOOK_SECRET"),
		ReturnURL:     getEnv("BILLING_RETURN_URL", "http://localhost:5199/billing/return"),
	}), tokens).Register(mux)

	progressSvc := progress.NewService(progress.NewRepo(db), cdnBase)
	progress.NewHandler(progressSvc, tokens).Register(mux)

	// signed URL ของวิดีโอใช้ secret แยกจาก JWT — คนละหน้าที่ และ edge proxy
	// ต้องรู้ secret ตัวนี้เพื่อตรวจลายเซ็น แต่ไม่ควรรู้ secret ที่ใช้เซ็น token ผู้ใช้
	videoSecret := []byte(os.Getenv("VIDEO_SIGNING_SECRET"))
	if len(videoSecret) == 0 {
		videoSecret = cfg.JWTSecret
		slog.Warn("ไม่ได้ตั้ง VIDEO_SIGNING_SECRET — ใช้ JWT_SECRET แทนไปก่อน (ห้ามทำแบบนี้ใน production)")
	}
	videoBase := os.Getenv("VIDEO_BASE_URL")
	if videoBase == "" {
		videoBase = cdnBase
	}
	if videoBase == "" {
		// signed URL จะออกมาเป็น path ล้วนซึ่ง player เล่นไม่ได้
		slog.Warn("ไม่ได้ตั้ง VIDEO_BASE_URL หรือ CDN_BASE_URL — signed URL จะไม่มีโดเมน")
	}

	// GDRIVE: เล่น mp4 จาก Drive ผ่าน proxy ของ API เอง — browser ต้องเข้าถึง API นี้ได้ตรงๆ
	// (LAN: ตั้ง STREAM_BASE_URL=http://<ip เครื่อง>:8080) · ลิงก์อายุ 6 ชม. เพราะ <video> ใช้ URL เดิม
	// ยิง Range ต่อไปเรื่อยๆ ตลอดเรื่อง ถ้าหมดกลางเรื่อง seek จะพัง
	streamSigner := playback.NewSigner(videoSecret,
		strings.TrimRight(getEnv("STREAM_BASE_URL", "http://localhost:8080"), "/")+"/v1/stream", 6*time.Hour)
	playback.NewGDriveProxy(streamSigner).Register(mux)

	playback.NewHandler(
		playback.NewService(
			playback.NewRepo(db),
			// 15 นาที: นานพอให้เริ่มดูและ seek ได้ สั้นพอที่ลิงก์หลุดแล้วไม่เสียหายมาก
			playback.NewSigner(videoSecret, videoBase, 15*time.Minute),
			progressSvc,
			// ว่าง = ใครล็อกอินก็ดูได้ · ใส่ "WATCH_HD" เมื่อเปิดระบบสมาชิกแบบเสียเงิน (Phase 4)
			os.Getenv("PLAYBACK_REQUIRED_FEATURE"),
		).WithStreamSigner(streamSigner),
		tokens,
	).Register(mux)

	// admin: นำเข้าวิดีโอผ่านเว็บ (upload → drop → ingest async)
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
	if !cfg.IsProduction() {
		if err := store.MakePublicRead(ctx); err != nil {
			return err
		}
	}
	dropDir := getEnv("INGEST_DROP_DIR", `D:\aniwaku-drop`)
	ingestSvc := ingest.NewService(db, store, dropDir)
	admin.NewHandler(ingestSvc, dropDir, tokens, db, cdnBase).Register(mux)

	handler := httpx.Chain(mux,
		httpx.Recover,
		httpx.Logging,
		httpx.CORS(cfg.AllowedOrigins),
	)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// graceful shutdown — ปล่อยให้ request ที่ค้างอยู่ทำงานจบก่อนปิด
	// สำคัญตอน deploy: ไม่งั้นผู้ใช้ที่กำลังโหลดหน้าอยู่จะเจอ connection reset
	errCh := make(chan error, 1)
	go func() {
		slog.Info("API เริ่มทำงาน", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case sig := <-stop:
		slog.Info("ได้รับสัญญาณให้ปิด", "signal", sig.String())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("ปิด server ไม่เรียบร้อย: %w", err)
	}
	slog.Info("ปิด server เรียบร้อย")
	return nil
}

// newBillingProvider — มี OMISE_SECRET_KEY = Omise จริง (test/live ตาม key) · ไม่มี = mock (dev เท่านั้น)
// production ห้ามตกไปใช้ mock: ใครกดซื้อก็ได้สิทธิ์ฟรีทันที
func newBillingProvider(isProd bool) (billing.Provider, error) {
	key := os.Getenv("OMISE_SECRET_KEY")
	if key != "" {
		if isProd && os.Getenv("OMISE_WEBHOOK_SECRET") == "" {
			slog.Warn("ไม่ได้ตั้ง OMISE_WEBHOOK_SECRET — webhook ไม่ถูกตรวจลายเซ็น (ยังดึง charge ยืนยันทุกครั้ง)")
		}
		return billing.NewOmise(key), nil
	}
	if isProd {
		return nil, errors.New("production ต้องตั้ง OMISE_SECRET_KEY")
	}
	slog.Warn("ไม่ได้ตั้ง OMISE_SECRET_KEY — ใช้ระบบจ่ายเงินจำลอง (mock) จ่ายผ่านทันทีไม่ตัดเงินจริง")
	return billing.NewMock(), nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// bootstrapDevAdmin สร้าง/อัปเดตบัญชี admin สำหรับ dev (idempotent)
// ล้มเหลวก็แค่ warn ไม่ทำให้ server ไม่ start
func bootstrapDevAdmin(ctx context.Context, db *pgxpool.Pool, email, password string) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		slog.Warn("hash รหัส dev admin ไม่สำเร็จ", "err", err)
		return
	}
	_, err = db.Exec(ctx, `
INSERT INTO users (email, password_hash, display_name, role, email_verified_at)
VALUES ($1, $2, 'Dev Admin', 'ADMIN', now())
ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, role = 'ADMIN', updated_at = now()`,
		email, string(hash))
	if err != nil {
		slog.Warn("สร้าง dev admin ไม่สำเร็จ", "err", err)
		return
	}
	slog.Info("dev admin พร้อมใช้ (dev เท่านั้น)", "email", email)
}
