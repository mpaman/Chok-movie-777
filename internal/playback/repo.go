package playback

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Repo struct {
	db *pgxpool.Pool
}

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

// Asset คือไฟล์วิดีโอหนึ่งชุดของตอนหนึ่ง (ซับ หรือ พากย์)
type Asset struct {
	ID          string
	EpisodeID   string
	Kind        string // SUB | DUB_TH | DUB_EN
	Provider    string // R2_HLS | CF_STREAM | MUX
	ManifestKey string
	DRMKeyID    string
	DurationSec int
	Renditions  []byte // jsonb ดิบ — service เป็นคน unmarshal
}

// ListReady คืนเฉพาะ asset ที่พร้อมเล่นของตอนนั้น
//
// กรอง `status = 'READY'` ตั้งแต่ใน SQL — ไฟล์ที่ยัง transcode ไม่เสร็จ
// หรือ transcode ล้ม ต้องไม่หลุดไปถึง player เด็ดขาด
func (r *Repo) ListReady(ctx context.Context, episodeID string) ([]Asset, error) {
	const sql = `
SELECT v.id::text, v.episode_id::text, v.kind, v.provider,
       COALESCE(v.manifest_key, ''), COALESCE(v.drm_key_id, ''),
       COALESCE(v.duration_sec, 0), COALESCE(v.renditions, '[]'::jsonb)
FROM video_assets v
JOIN episodes e ON e.id = v.episode_id
JOIN series s   ON s.id = e.series_id
WHERE v.episode_id = $1
  AND v.status = 'READY'
  AND e.published_at IS NOT NULL
  AND s.published_at IS NOT NULL
ORDER BY
  -- ซับมาก่อนพากย์เสมอ เพราะเป็นค่าเริ่มต้นที่คนดูอนิเมะคาดหวัง
  CASE v.kind WHEN 'SUB' THEN 0 WHEN 'DUB_TH' THEN 1 ELSE 2 END`

	rows, err := r.db.Query(ctx, sql, episodeID)
	if err != nil {
		return nil, fmt.Errorf("query video assets: %w", err)
	}
	defer rows.Close()

	out := []Asset{}
	for rows.Next() {
		var a Asset
		if err := rows.Scan(&a.ID, &a.EpisodeID, &a.Kind, &a.Provider,
			&a.ManifestKey, &a.DRMKeyID, &a.DurationSec, &a.Renditions); err != nil {
			return nil, fmt.Errorf("scan video asset: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Subtitle คือไฟล์คำบรรยายของ asset หนึ่ง
type Subtitle struct {
	Locale    string
	Label     string
	Format    string
	ObjectKey string
	IsDefault bool
}

func (r *Repo) ListSubtitles(ctx context.Context, assetID string) ([]Subtitle, error) {
	const sql = `
SELECT locale, label, format, object_key, is_default
FROM subtitles WHERE video_asset_id = $1
ORDER BY is_default DESC, label`

	rows, err := r.db.Query(ctx, sql, assetID)
	if err != nil {
		return nil, fmt.Errorf("query subtitles: %w", err)
	}
	defer rows.Close()

	out := []Subtitle{}
	for rows.Next() {
		var s Subtitle
		if err := rows.Scan(&s.Locale, &s.Label, &s.Format, &s.ObjectKey, &s.IsDefault); err != nil {
			return nil, fmt.Errorf("scan subtitle: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// EpisodeInfo ใช้ตรวจว่าตอนนี้มีอยู่จริงและเผยแพร่แล้ว ก่อนจะออก token ให้
type EpisodeInfo struct {
	ID         string
	SeriesSlug string
	Number     float64
	AgeRating  string
}

func (r *Repo) FindPublishedEpisode(ctx context.Context, episodeID string) (EpisodeInfo, error) {
	const sql = `
SELECT e.id::text, s.slug, e.number::float8, COALESCE(s.age_rating, '')
FROM episodes e JOIN series s ON s.id = e.series_id
WHERE e.id = $1 AND e.published_at IS NOT NULL AND s.published_at IS NOT NULL`

	var info EpisodeInfo
	err := r.db.QueryRow(ctx, sql, episodeID).Scan(
		&info.ID, &info.SeriesSlug, &info.Number, &info.AgeRating)
	if errors.Is(err, pgx.ErrNoRows) {
		return EpisodeInfo{}, httpx.ErrNotFound
	}
	if err != nil {
		return EpisodeInfo{}, fmt.Errorf("find episode: %w", err)
	}
	return info, nil
}

// HasEntitlement เช็คว่าผู้ใช้มีสิทธิ์ที่ระบุอยู่และยังไม่หมดอายุ
//
// ตารางนี้ถูกออกแบบให้เช็คด้วย query เดียว ไม่ต้อง join subscriptions+plans
// เพราะทุกครั้งที่กดเล่นวิดีโอต้องผ่านตรงนี้
func (r *Repo) HasEntitlement(ctx context.Context, userID, feature string) (bool, error) {
	const sql = `
SELECT EXISTS (
  SELECT 1 FROM entitlements
  WHERE user_id = $1 AND feature = $2
    AND (expires_at IS NULL OR expires_at > now()))`

	var ok bool
	if err := r.db.QueryRow(ctx, sql, userID, feature).Scan(&ok); err != nil {
		return false, fmt.Errorf("check entitlement: %w", err)
	}
	return ok, nil
}
