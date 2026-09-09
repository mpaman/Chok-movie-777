package progress

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Repo struct {
	db *pgxpool.Pool
}

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

// Save บันทึกตำแหน่งที่ดูค้างไว้
//
// ใช้ UPSERT เพราะ client ยิงมาทุก 15 วินาทีระหว่างดู
// ถ้าใช้ SELECT-then-INSERT/UPDATE จะเกิด race เมื่อเปิดสองแท็บพร้อมกัน
func (r *Repo) Save(ctx context.Context, userID, episodeID string, positionSec, durationSec int) error {
	const sql = `
INSERT INTO watch_progress (user_id, episode_id, position_sec, duration_sec, completed_at, updated_at)
VALUES ($1, $2, $3, $4,
        -- ดูถึง 90% ถือว่าจบตอน (ที่เหลือมักเป็น ending + preview)
        CASE WHEN $3::int >= ($4::int * 0.9) THEN now() ELSE NULL END,
        now())
ON CONFLICT (user_id, episode_id) DO UPDATE SET
  position_sec = EXCLUDED.position_sec,
  duration_sec = EXCLUDED.duration_sec,
  -- ครั้งแรกที่ดูจบให้จำไว้ ดูซ้ำแล้วถอยหลังไม่ลบสถานะ "ดูจบแล้ว"
  completed_at = COALESCE(watch_progress.completed_at, EXCLUDED.completed_at),
  updated_at   = now()`

	_, err := r.db.Exec(ctx, sql, userID, episodeID, positionSec, durationSec)

	// 23503 = foreign_key_violation — episode_id ที่ส่งมาไม่มีอยู่จริง
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return httpx.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("บันทึก watch progress ไม่สำเร็จ: %w", err)
	}
	return nil
}

func (r *Repo) Get(ctx context.Context, userID, episodeID string) (Progress, error) {
	const sql = `
SELECT episode_id::text, position_sec, duration_sec, (completed_at IS NOT NULL)
FROM watch_progress WHERE user_id = $1 AND episode_id = $2`

	var p Progress
	err := r.db.QueryRow(ctx, sql, userID, episodeID).Scan(
		&p.EpisodeID, &p.PositionSec, &p.DurationSec, &p.Completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Progress{}, httpx.ErrNotFound
	}
	if err != nil {
		return Progress{}, fmt.Errorf("อ่าน watch progress: %w", err)
	}
	return p, nil
}

// ContinueWatching คืนรายการ "ดูต่อ" — ตอนล่าสุดที่ค้างไว้ของแต่ละเรื่อง
//
// DISTINCT ON (series) เลือกแถวแรกของแต่ละเรื่องตามลำดับที่ ORDER BY กำหนด
// เป็นวิธีของ Postgres ที่เร็วกว่าการใช้ window function สำหรับเคสนี้
func (r *Repo) ContinueWatching(ctx context.Context, userID string, limit int) ([]ContinueItem, error) {
	const sql = `
SELECT DISTINCT ON (s.id)
  s.slug,
  COALESCE(th.title, en.title, '')          AS title,
  COALESCE(s.poster_key, '')                AS poster_key,
  e.id::text                                AS episode_id,
  e.number::float8                          AS episode_number,
  wp.position_sec,
  wp.duration_sec,
  wp.updated_at
FROM watch_progress wp
JOIN episodes e  ON e.id = wp.episode_id
JOIN series s    ON s.id = e.series_id
LEFT JOIN series_translations th ON th.series_id = s.id AND th.locale = 'th'
LEFT JOIN series_translations en ON en.series_id = s.id AND en.locale = 'en'
WHERE wp.user_id = $1
  AND wp.completed_at IS NULL     -- ดูจบแล้วไม่ต้องเอามาแสดงใน "ดูต่อ"
  AND s.published_at IS NOT NULL
ORDER BY s.id, wp.updated_at DESC
LIMIT $2`

	rows, err := r.db.Query(ctx, sql, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("query continue watching: %w", err)
	}
	defer rows.Close()

	out := []ContinueItem{}
	for rows.Next() {
		var it ContinueItem
		if err := rows.Scan(&it.Slug, &it.Title, &it.PosterURL, &it.EpisodeID,
			&it.EpisodeNumber, &it.PositionSec, &it.DurationSec, &it.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan continue watching: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ─────────────────────── Watchlist ───────────────────────

func (r *Repo) AddToWatchlist(ctx context.Context, userID, seriesSlug, status string) error {
	const sql = `
INSERT INTO watchlist (user_id, series_id, status)
SELECT $1, s.id, $3 FROM series s WHERE s.slug = $2 AND s.published_at IS NOT NULL
ON CONFLICT (user_id, series_id) DO UPDATE SET status = EXCLUDED.status`

	tag, err := r.db.Exec(ctx, sql, userID, seriesSlug, status)
	if err != nil {
		return fmt.Errorf("เพิ่มลง watchlist ไม่สำเร็จ: %w", err)
	}
	// ไม่มีแถวถูกเขียน = ไม่พบ slug นั้น (SELECT ข้างในไม่คืนแถว)
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

func (r *Repo) RemoveFromWatchlist(ctx context.Context, userID, seriesSlug string) error {
	const sql = `
DELETE FROM watchlist
WHERE user_id = $1 AND series_id = (SELECT id FROM series WHERE slug = $2)`

	if _, err := r.db.Exec(ctx, sql, userID, seriesSlug); err != nil {
		return fmt.Errorf("ลบออกจาก watchlist ไม่สำเร็จ: %w", err)
	}
	return nil
}

func (r *Repo) ListWatchlist(ctx context.Context, userID string, limit int) ([]WatchlistItem, error) {
	const sql = `
SELECT
  s.slug,
  COALESCE(th.title, en.title, '')  AS title,
  COALESCE(en.title, '')            AS title_en,
  COALESCE(s.poster_key, '')        AS poster_key,
  COALESCE(s.score, 0)::float8      AS score,
  s.status,
  COALESCE((
    SELECT MAX(e.number)::int FROM episodes e
    WHERE e.series_id = s.id AND e.published_at IS NOT NULL
  ), 0)                             AS latest_ep,
  w.status                          AS list_status,
  w.added_at
FROM watchlist w
JOIN series s ON s.id = w.series_id
LEFT JOIN series_translations th ON th.series_id = s.id AND th.locale = 'th'
LEFT JOIN series_translations en ON en.series_id = s.id AND en.locale = 'en'
WHERE w.user_id = $1 AND s.published_at IS NOT NULL
ORDER BY w.added_at DESC
LIMIT $2`

	rows, err := r.db.Query(ctx, sql, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("query watchlist: %w", err)
	}
	defer rows.Close()

	out := []WatchlistItem{}
	for rows.Next() {
		var it WatchlistItem
		if err := rows.Scan(&it.Slug, &it.Title, &it.TitleEn, &it.PosterURL, &it.Score,
			&it.Status, &it.LatestEp, &it.ListStatus, &it.AddedAt); err != nil {
			return nil, fmt.Errorf("scan watchlist: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// IsInWatchlist ใช้ตอนโหลดหน้า detail เพื่อรู้ว่าจะแสดงปุ่มเป็น "บันทึกแล้ว" หรือไม่
func (r *Repo) IsInWatchlist(ctx context.Context, userID, seriesSlug string) (bool, error) {
	const sql = `
SELECT EXISTS (
  SELECT 1 FROM watchlist w JOIN series s ON s.id = w.series_id
  WHERE w.user_id = $1 AND s.slug = $2)`

	var exists bool
	if err := r.db.QueryRow(ctx, sql, userID, seriesSlug).Scan(&exists); err != nil {
		return false, fmt.Errorf("เช็ค watchlist: %w", err)
	}
	return exists, nil
}
