package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/storage"
)

// cleanupTimeout เวลาสูงสุดที่ให้เก็บกวาด object ของ job ที่ล้ม
const cleanupTimeout = 2 * time.Minute

type Service struct {
	db      *pgxpool.Pool
	store   *storage.Client
	dropDir string
}

func NewService(db *pgxpool.Pool, store *storage.Client, dropDir string) *Service {
	return &Service{db: db, store: store, dropDir: dropDir}
}

// Run สแกน inbox/ แล้ว process ทุก job ที่พร้อม (มีธง .ready)
// คืนจำนวนที่สำเร็จ/ข้าม/ล้มเหลว
func (s *Service) Run(ctx context.Context) error {
	inbox := filepath.Join(s.dropDir, "inbox")
	entries, err := os.ReadDir(inbox)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Info("ไม่มีโฟลเดอร์ inbox — ไม่มีอะไรให้ ingest", "path", inbox)
			return nil
		}
		return fmt.Errorf("อ่าน inbox ไม่ได้: %w", err)
	}

	var ok, skip, fail int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		jobDir := filepath.Join(inbox, e.Name())
		if _, err := os.Stat(filepath.Join(jobDir, ".ready")); err != nil {
			slog.Warn("ข้าม job ที่ยังไม่มีธง .ready (อาจก๊อปไฟล์ยังไม่เสร็จ)", "job", e.Name())
			continue
		}

		skipped, err := s.processJob(ctx, jobDir, e.Name())
		switch {
		case err != nil:
			fail++
			slog.Error("ingest job ล้มเหลว", "job", e.Name(), "err", err)
			s.moveJob(jobDir, "failed", e.Name(), err)
		case skipped:
			skip++
			slog.Info("ข้าม job (มีไฟล์ READY checksum เดิมอยู่แล้ว)", "job", e.Name())
			s.moveJob(jobDir, "done", e.Name(), nil)
		default:
			ok++
			slog.Info("ingest job สำเร็จ", "job", e.Name())
			s.moveJob(jobDir, "done", e.Name(), nil)
		}
	}
	slog.Info("ingest เสร็จ", "success", ok, "skipped", skip, "failed", fail)
	if fail > 0 {
		return fmt.Errorf("มี job ล้มเหลว %d รายการ (ดู failed/)", fail)
	}
	return nil
}

// ProcessJobDir process 1 job ที่ระบุ (ใช้โดย admin API — ไม่สแกนทั้ง inbox)
// ย้าย job ไป done/failed ให้เหมือน Run และคืน error ถ้าล้มเหลว
func (s *Service) ProcessJobDir(ctx context.Context, jobDir, name string) error {
	skipped, err := s.processJob(ctx, jobDir, name)
	if err != nil {
		s.moveJob(jobDir, "failed", name, err)
		return err
	}
	if skipped {
		slog.Info("ingest job ถูกข้าม (checksum เดิม READY แล้ว)", "job", name)
	}
	s.moveJob(jobDir, "done", name, nil)
	return nil
}

// processJob คืน (skipped, error) — skipped=true เมื่อ checksum ซ้ำและ READY อยู่แล้ว
func (s *Service) processJob(ctx context.Context, jobDir, name string) (bool, error) {
	m, err := LoadManifest(jobDir)
	if err != nil {
		return false, err
	}

	episodeID, err := s.resolveEpisode(ctx, m.Target)
	if err != nil {
		return false, err
	}
	asset := m.Assets[0] // schema รองรับหลาย asset แต่ MVP ทำทีละ SUB/พากย์
	srcPath := filepath.Join(jobDir, m.Source.File)

	info, err := Probe(ctx, srcPath)
	if err != nil {
		return false, err
	}

	// ภาพปก: ดึงเฟรมจากวิดีโอ → อัป thumbs/{ep}/poster.jpg
	// ทำก่อน dup-check เพื่อให้ได้ภาพปกแม้จะข้าม transcode (ราคาถูก)
	thumbKey, err := s.uploadThumbnail(ctx, srcPath, episodeID, info.DurationSec)
	if err != nil {
		return false, err
	}

	// idempotency: ไฟล์เดิม (checksum เดียวกัน) ที่ READY แล้ว ไม่ต้อง transcode ซ้ำ
	// แต่ยัง set thumbnail ให้ (เผื่อยังไม่มี/อยากรีเฟรช)
	dup, err := s.hasReadyDuplicate(ctx, episodeID, asset.Kind, m.Source.ChecksumSha256)
	if err != nil {
		return false, err
	}
	if dup {
		// video เดิม (checksum ตรง) แต่ผู้ใช้อาจแก้ซับ/ภาพปกใหม่ →
		// รีเฟรช thumbnail + ซับ (อัปทับ key เดิมที่ DB ชี้อยู่แล้ว) โดยไม่ต้อง transcode ซ้ำ
		if err := s.setThumbnail(ctx, episodeID, thumbKey); err != nil {
			return false, err
		}
		for _, sub := range asset.Subtitles {
			key := fmt.Sprintf("subs/%s/%s/%s.vtt", episodeID, asset.Kind, sub.Locale)
			if err := s.store.UploadFile(ctx, key, filepath.Join(jobDir, sub.File)); err != nil {
				return false, err
			}
		}
		return true, nil
	}

	// transcode ลง temp dir แล้วค่อยอัป — กันไฟล์ครึ่ง ๆ ขึ้น storage
	outDir, err := os.MkdirTemp("", "aniwaku-hls-*")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(outDir)

	slog.Info("เริ่ม transcode HLS", "job", name, "sourceHeight", info.Height, "durationSec", info.DurationSec)
	renditions, err := TranscodeHLS(ctx, srcPath, outDir, info.Height)
	if err != nil {
		return false, err
	}

	// object key ใช้ episode_id + kind (ไม่ใช้ slug — เปลี่ยน slug ไม่กระทบไฟล์)
	hlsPrefix := fmt.Sprintf("hls/%s/%s", episodeID, asset.Kind)
	manifestKey := hlsPrefix + "/master.m3u8"
	subsPrefix := fmt.Sprintf("subs/%s/%s", episodeID, asset.Kind)

	// ถ้าล้มหลังเริ่มอัป → เก็บกวาดไฟล์ครึ่ง ๆ (เฉพาะกรณีไม่มี asset เดิมใช้ prefix นี้อยู่)
	committed := false
	defer func() {
		if !committed {
			s.cleanupFailedUpload(episodeID, manifestKey, hlsPrefix, subsPrefix)
		}
	}()

	slog.Info("อัป HLS ขึ้น storage", "job", name, "prefix", hlsPrefix)
	if err := s.store.UploadDir(ctx, hlsPrefix, outDir); err != nil {
		return false, err
	}

	// อัปซับแต่ละภาษา + จำ object key ไว้เขียน DB
	type subUpload struct {
		Subtitle
		objectKey string
	}
	var subs []subUpload
	for _, sub := range asset.Subtitles {
		key := fmt.Sprintf("subs/%s/%s/%s.vtt", episodeID, asset.Kind, sub.Locale)
		if err := s.store.UploadFile(ctx, key, filepath.Join(jobDir, sub.File)); err != nil {
			return false, err
		}
		subs = append(subs, subUpload{Subtitle: sub, objectKey: key})
	}

	// ── DB: แทนที่ asset เดิมของ (episode, kind) ด้วยของใหม่ ในทรานแซกชันเดียว ──
	renditionsJSON, err := json.Marshal(renditions)
	if err != nil {
		return false, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op ถ้า commit แล้ว

	// ลบ asset เดิมของ (episode, kind) — subtitles ถูกลบตาม ON DELETE CASCADE
	if _, err := tx.Exec(ctx,
		`DELETE FROM video_assets WHERE episode_id = $1 AND kind = $2`,
		episodeID, asset.Kind); err != nil {
		return false, fmt.Errorf("ลบ asset เดิม: %w", err)
	}

	var assetID string
	err = tx.QueryRow(ctx, `
INSERT INTO video_assets
  (episode_id, kind, status, provider, manifest_key, duration_sec, renditions, source_checksum)
VALUES ($1, $2, 'READY', 'R2_HLS', $3, $4, $5, $6)
RETURNING id::text`,
		episodeID, asset.Kind, manifestKey, info.DurationSec, renditionsJSON, m.Source.ChecksumSha256).
		Scan(&assetID)
	if err != nil {
		return false, fmt.Errorf("insert video_assets: %w", err)
	}

	for _, sub := range subs {
		if _, err := tx.Exec(ctx, `
INSERT INTO subtitles (video_asset_id, locale, label, format, object_key, is_default)
VALUES ($1, $2, $3, 'vtt', $4, $5)`,
			assetID, sub.Locale, sub.Label, sub.objectKey, sub.IsDefault); err != nil {
			return false, fmt.Errorf("insert subtitle %s: %w", sub.Locale, err)
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE episodes SET thumbnail_key = $1, updated_at = now() WHERE id = $2`,
		thumbKey, episodeID); err != nil {
		return false, fmt.Errorf("update thumbnail: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	committed = true
	return false, nil
}

// cleanupFailedUpload ลบ object ที่อัปค้างจาก job ที่ล้ม
//
// re-ingest ตอนเดิมเขียนทับ prefix เดียวกับ asset ที่ READY อยู่ —
// ถ้า DB ยังชี้ manifest นี้ ห้ามลบ ไม่งั้นตอนที่เล่นได้อยู่จะพังตาม
// ใช้ context ใหม่เพราะ ctx ของ job อาจถูก cancel ไปแล้ว (สาเหตุที่ล้ม)
func (s *Service) cleanupFailedUpload(episodeID, manifestKey string, prefixes ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()

	var inUse bool
	if err := s.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM video_assets WHERE manifest_key = $1)`,
		manifestKey).Scan(&inUse); err != nil {
		slog.Warn("เช็ค asset ก่อนเก็บกวาดไม่สำเร็จ — ข้ามการลบ", "episode", episodeID, "err", err)
		return
	}
	if inUse {
		slog.Warn("ingest ล้มแต่ asset เดิมยังใช้ prefix นี้ — ไม่ลบ (อาจมี segment ปนกัน ควร ingest ใหม่)", "episode", episodeID)
		return
	}
	for _, p := range prefixes {
		if err := s.store.RemovePrefix(ctx, p); err != nil {
			slog.Warn("เก็บกวาด object ไม่สำเร็จ", "prefix", p, "err", err)
		}
	}
}

// PurgeEpisode ลบ object ทั้งหมดของตอน (HLS, ซับ, ภาพปก) — เรียกหลังลบตอนออกจาก DB แล้ว
//
// ตอน GDRIVE ไม่มี object ใน storage → list ว่าง ไม่มีอะไรเกิดขึ้น
func (s *Service) PurgeEpisode(ctx context.Context, episodeID string) error {
	if episodeID == "" {
		return fmt.Errorf("ปฏิเสธการลบ: episodeID ว่าง")
	}
	var errs []error
	for _, root := range []string{"hls", "subs", "thumbs"} {
		if err := s.store.RemovePrefix(ctx, root+"/"+episodeID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// uploadThumbnail ดึงเฟรมจากวิดีโอเป็นภาพปก → อัป thumbs/{ep}/poster.jpg → คืน object key
func (s *Service) uploadThumbnail(ctx context.Context, srcPath, episodeID string, durationSec int) (string, error) {
	tmp, err := os.MkdirTemp("", "aniwaku-thumb-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	local := filepath.Join(tmp, "poster.jpg")
	if err := ExtractThumbnail(ctx, srcPath, durationSec, local); err != nil {
		return "", err
	}
	key := fmt.Sprintf("thumbs/%s/poster.jpg", episodeID)
	if err := s.store.UploadFile(ctx, key, local); err != nil {
		return "", err
	}
	return key, nil
}

// setThumbnail อัปเดต episodes.thumbnail_key (ใช้บน dup-skip path)
// ThumbnailFromURL ดึงภาพปกจากวิดีโอที่อยู่บน URL (เช่น Google Drive) โดยไม่ต้องโหลดทั้งไฟล์
// ffmpeg seek ด้วย HTTP Range — ได้ผลเมื่อ mp4 เป็น faststart (moov อยู่ต้นไฟล์)
func (s *Service) ThumbnailFromURL(ctx context.Context, episodeID, videoURL string, durationSec int) (string, error) {
	key, err := s.uploadThumbnail(ctx, videoURL, episodeID, durationSec)
	if err != nil {
		return "", err
	}
	if err := s.setThumbnail(ctx, episodeID, key); err != nil {
		return "", err
	}
	return key, nil
}

func (s *Service) setThumbnail(ctx context.Context, episodeID, key string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE episodes SET thumbnail_key = $1, updated_at = now() WHERE id = $2`,
		key, episodeID)
	if err != nil {
		return fmt.Errorf("set thumbnail: %w", err)
	}
	return nil
}

// resolveEpisode หา episode_id จาก slug + season + number
func (s *Service) resolveEpisode(ctx context.Context, t Target) (string, error) {
	const sql = `
SELECT e.id::text
FROM episodes e
JOIN series s ON s.id = e.series_id
LEFT JOIN seasons se ON se.id = e.season_id
WHERE s.slug = $1
  AND e.number = $2
  AND ( ($3::int IS NULL AND e.season_id IS NULL) OR se.number = $3 )`

	var id string
	err := s.db.QueryRow(ctx, sql, t.SeriesSlug, t.EpisodeNumber, t.SeasonNumber).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("ไม่พบตอน: series=%q season=%v episode=%v (ยังไม่มีใน DB?)",
			t.SeriesSlug, t.SeasonNumber, t.EpisodeNumber)
	}
	if err != nil {
		return "", fmt.Errorf("resolve episode: %w", err)
	}
	return id, nil
}

func (s *Service) hasReadyDuplicate(ctx context.Context, episodeID, kind, checksum string) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `
SELECT EXISTS(
  SELECT 1 FROM video_assets
  WHERE episode_id = $1 AND kind = $2 AND source_checksum = $3 AND status = 'READY')`,
		episodeID, kind, checksum).Scan(&exists)
	return exists, err
}

// moveJob ย้ายโฟลเดอร์ job จาก inbox ไป done/ หรือ failed/ (เขียน error.log ถ้าล้มเหลว)
func (s *Service) moveJob(jobDir, bucket, name string, cause error) {
	destParent := filepath.Join(s.dropDir, bucket)
	if err := os.MkdirAll(destParent, 0o755); err != nil {
		slog.Error("สร้างโฟลเดอร์ปลายทางไม่ได้", "bucket", bucket, "err", err)
		return
	}
	if cause != nil {
		_ = os.WriteFile(filepath.Join(jobDir, "error.log"),
			[]byte(time.Now().Format(time.RFC3339)+"\n"+cause.Error()+"\n"), 0o644)
	}
	dest := filepath.Join(destParent, name)
	_ = os.RemoveAll(dest) // เผื่อชื่อซ้ำจากรอบก่อน
	if err := os.Rename(jobDir, dest); err != nil {
		slog.Error("ย้าย job ไม่สำเร็จ", "job", name, "bucket", bucket, "err", err)
	}
}
