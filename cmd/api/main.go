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
	"syscall"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/catalog"
	"github.com/mpaman/aniwaku-backend/internal/identity"
	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/config"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
	"github.com/mpaman/aniwaku-backend/internal/platform/postgres"
	"github.com/mpaman/aniwaku-backend/internal/playback"
	"github.com/mpaman/aniwaku-backend/internal/progress"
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

	playback.NewHandler(
		playback.NewService(
			playback.NewRepo(db),
			// 15 นาที: นานพอให้เริ่มดูและ seek ได้ สั้นพอที่ลิงก์หลุดแล้วไม่เสียหายมาก
			playback.NewSigner(videoSecret, videoBase, 15*time.Minute),
			progressSvc,
			// ว่าง = ใครล็อกอินก็ดูได้ · ใส่ "WATCH_HD" เมื่อเปิดระบบสมาชิกแบบเสียเงิน (Phase 4)
			os.Getenv("PLAYBACK_REQUIRED_FEATURE"),
		),
		tokens,
	).Register(mux)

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
