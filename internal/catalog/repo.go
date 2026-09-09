package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

// Repo อ่านข้อมูล catalog จาก Postgres
//
// เขียน SQL ตรงๆ ไม่ใช้ ORM โดยตั้งใจ — query ของหน้า catalog มี JOIN หลายชั้น
// ซึ่ง ORM มักสร้าง N+1 ให้โดยไม่รู้ตัว ที่นี่เห็น query ทุกตัวที่วิ่งจริง
type Repo struct {
	db *pgxpool.Pool
}

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

// selectSeries เป็นชิ้นส่วน SQL ที่ใช้ร่วมกันระหว่าง list และ get
// cast numeric -> float8 ตรงนี้ เพื่อ scan เข้า float64 ของ Go ได้ตรงๆ
const selectSeries = `
SELECT
  s.id::text,
  s.slug,
  COALESCE(th.title, en.title, '')                              AS title,
  COALESCE(en.title, th.title, '')                              AS title_en,
  COALESCE(s.season_year, 0)                                    AS year,
  s.status,
  COALESCE(s.score, 0)::float8                                  AS score,
  s.score_count,
  COALESCE(s.total_episodes, 0)                                 AS episodes,
  COALESCE((
    SELECT MAX(e.number)::int FROM episodes e
    WHERE e.series_id = s.id AND e.published_at IS NOT NULL
  ), 0)                                                         AS latest_ep,
  COALESCE((
    SELECT array_agg(g.name_th ORDER BY g.name_th)
    FROM series_genres sg JOIN genres g ON g.id = sg.genre_id
    WHERE sg.series_id = s.id
  ), '{}')                                                      AS genres,
  COALESCE(th.synopsis, en.synopsis, '')                        AS synopsis,
  COALESCE(st.name, '')                                         AS studio,
  s.air_day,
  COALESCE(to_char(s.air_time_utc, 'HH24:MI'), '')              AS air_time,
  COALESCE(s.poster_key, '')                                    AS poster_key,
  COALESCE(s.banner_key, '')                                    AS banner_key,
  to_char(s.updated_at, 'YYYY-MM-DD')                           AS updated_at
FROM series s
LEFT JOIN series_translations th ON th.series_id = s.id AND th.locale = 'th'
LEFT JOIN series_translations en ON en.series_id = s.id AND en.locale = 'en'
LEFT JOIN studios st             ON st.id = s.studio_id
`

func scanSeries(row pgx.Row) (Series, error) {
	var s Series
	var posterKey, bannerKey string
	err := row.Scan(
		&s.ID, &s.Slug, &s.Title, &s.TitleEn, &s.Year, &s.Status, &s.Score, &s.ScoreCount,
		&s.Episodes, &s.LatestEp, &s.Genres, &s.Synopsis, &s.Studio,
		&s.AirDay, &s.AirTime, &posterKey, &bannerKey, &s.UpdatedAt,
	)
	if err != nil {
		return Series{}, err
	}
	// เก็บ key ดิบไว้ก่อน — service layer จะเติม CDN base ให้เป็น URL เต็ม
	s.PosterURL = posterKey
	s.BannerURL = bannerKey
	return s, nil
}

// List คืนรายการซีรีส์ที่เผยแพร่แล้ว พร้อมจำนวนทั้งหมดสำหรับ pagination
func (r *Repo) List(ctx context.Context, p ListParams) ([]Series, int, error) {
	// ORDER BY เลือกจาก whitelist ไม่ต่อ string จาก input โดยตรง (กัน SQL injection)
	orderBy := map[string]string{
		"latest":  "s.published_at DESC NULLS LAST",
		"popular": "s.popularity DESC",
		"score":   "s.score DESC NULLS LAST",
		"airing":  "s.air_day ASC NULLS LAST, s.air_time_utc ASC",
		// เรียงตามชื่อไทย — ใช้ collation ของ locale ไทยเพื่อให้ ก-ฮ เรียงถูก
		"title": "COALESCE(th.title, en.title) COLLATE \"th-TH-x-icu\" ASC",
	}[p.Sort]

	where := `WHERE s.published_at IS NOT NULL`
	args := []any{}

	if p.Genre != "" {
		args = append(args, p.Genre)
		where += fmt.Sprintf(` AND EXISTS (
			SELECT 1 FROM series_genres sg JOIN genres g ON g.id = sg.genre_id
			WHERE sg.series_id = s.id AND g.slug = $%d)`, len(args))
	}
	if p.Year > 0 {
		args = append(args, p.Year)
		where += fmt.Sprintf(` AND s.season_year = $%d`, len(args))
	}
	if p.Sort == "airing" {
		where += ` AND s.status = 'AIRING'`
	}

	var total int
	countSQL := `SELECT count(*) FROM series s ` + where
	if err := r.db.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("นับจำนวน series ไม่สำเร็จ: %w", err)
	}

	args = append(args, p.Limit, p.Offset())
	listSQL := fmt.Sprintf("%s %s ORDER BY %s LIMIT $%d OFFSET $%d",
		selectSeries, where, orderBy, len(args)-1, len(args))

	rows, err := r.db.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query series ไม่สำเร็จ: %w", err)
	}
	defer rows.Close()

	out := make([]Series, 0, p.Limit)
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan series ไม่สำเร็จ: %w", err)
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

// GetBySlug — slug คือคีย์ที่ URL ใช้ ไม่ใช่ id
func (r *Repo) GetBySlug(ctx context.Context, slug string) (Series, error) {
	sql := selectSeries + ` WHERE s.slug = $1 AND s.published_at IS NOT NULL`
	s, err := scanSeries(r.db.QueryRow(ctx, sql, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		return Series{}, httpx.ErrNotFound
	}
	if err != nil {
		return Series{}, fmt.Errorf("query series by slug: %w", err)
	}
	return s, nil
}

// ListEpisodes คืนตอนทั้งหมดของซีรีส์ เรียงตามหมายเลขตอน
func (r *Repo) ListEpisodes(ctx context.Context, seriesSlug string) ([]Episode, error) {
	const sql = `
SELECT
  e.id::text,
  e.number::float8,
  COALESCE(e.title_th, '')                        AS title_th,
  COALESCE(e.title_en, '')                        AS title_en,
  COALESCE(e.duration_sec, 0)                     AS duration_sec,
  COALESCE(e.thumbnail_key, '')                   AS thumb_key,
  to_char(e.air_date, 'YYYY-MM-DD')               AS air_date,
  EXISTS (
    SELECT 1 FROM video_assets v
    WHERE v.episode_id = e.id AND v.status = 'READY'
  )                                               AS has_video
FROM episodes e
JOIN series s ON s.id = e.series_id
WHERE s.slug = $1
  AND s.published_at IS NOT NULL
  AND e.published_at IS NOT NULL
ORDER BY e.number ASC`

	rows, err := r.db.Query(ctx, sql, seriesSlug)
	if err != nil {
		return nil, fmt.Errorf("query episodes: %w", err)
	}
	defer rows.Close()

	out := []Episode{}
	for rows.Next() {
		var e Episode
		if err := rows.Scan(&e.ID, &e.Number, &e.TitleTh, &e.TitleEn,
			&e.DurationSec, &e.ThumbURL, &e.AirDate, &e.HasVideo); err != nil {
			return nil, fmt.Errorf("scan episode: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Search ค้นหาจากชื่อเรื่อง (ไทย/อังกฤษ)
//
// ใช้ pg_trgm ไม่ใช่ tsvector เพราะภาษาไทยไม่มีเว้นวรรคระหว่างคำ
// ตัวตัดคำในตัว Postgres จึงแยกคำไทยไม่ได้เลย
// similarity() ให้คะแนนความคล้าย ทำให้พิมพ์ผิดนิดหน่อยก็ยังเจอ
func (r *Repo) Search(ctx context.Context, q string, limit int) ([]Series, error) {
	sql := selectSeries + `
WHERE s.published_at IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM series_translations t
    WHERE t.series_id = s.id
      AND (t.title ILIKE '%' || $1 || '%' OR t.title % $1)
  )
ORDER BY (
  SELECT MAX(similarity(t.title, $1)) FROM series_translations t WHERE t.series_id = s.id
) DESC
LIMIT $2`

	rows, err := r.db.Query(ctx, sql, q, limit)
	if err != nil {
		return nil, fmt.Errorf("search series: %w", err)
	}
	defer rows.Close()

	out := []Series{}
	for rows.Next() {
		item, err := scanSeries(rows)
		if err != nil {
			return nil, fmt.Errorf("scan search result: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListGenres คืนแนวทั้งหมดที่มีซีรีส์เผยแพร่แล้วอย่างน้อย 1 เรื่อง
// (กันหน้า browse แสดงแนวที่กดแล้วว่างเปล่า ซึ่งเป็น thin content ในสายตา Google)
func (r *Repo) ListGenres(ctx context.Context) ([]Genre, error) {
	const sql = `
SELECT g.slug, g.name_th, g.name_en
FROM genres g
WHERE EXISTS (
  SELECT 1 FROM series_genres sg JOIN series s ON s.id = sg.series_id
  WHERE sg.genre_id = g.id AND s.published_at IS NOT NULL
)
ORDER BY g.name_th`

	rows, err := r.db.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("query genres: %w", err)
	}
	defer rows.Close()

	out := []Genre{}
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.Slug, &g.NameTh, &g.NameEn); err != nil {
			return nil, fmt.Errorf("scan genre: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
