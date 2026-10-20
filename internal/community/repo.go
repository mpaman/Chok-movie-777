package community

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Repo struct{ db *pgxpool.Pool }

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

// เฉพาะเรื่องที่เผยแพร่แล้ว — draft ห้ามโดนให้คะแนน/คอมเมนต์ (กฎข้อ 5)
const publishedSeriesID = `SELECT id FROM series WHERE slug = $1 AND published_at IS NOT NULL`

// ─────────────────────── Rating ───────────────────────

func (r *Repo) RatingSummary(ctx context.Context, slug, userID string) (RatingSummary, error) {
	var out RatingSummary
	err := r.db.QueryRow(ctx, `
SELECT COALESCE(s.score, 0)::float8, s.score_count,
       (SELECT score FROM ratings WHERE series_id = s.id AND user_id = NULLIF($2, '')::uuid)
FROM series s WHERE s.slug = $1 AND s.published_at IS NOT NULL`, slug, userID).
		Scan(&out.Score, &out.ScoreCount, &out.MyScore)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	if err != nil {
		return out, fmt.Errorf("อ่านคะแนน: %w", err)
	}
	return out, nil
}

func (r *Repo) UpsertRating(ctx context.Context, userID, slug string, score int) error {
	return r.withSeries(ctx, slug, func(tx pgx.Tx, seriesID string) error {
		_, err := tx.Exec(ctx, `
INSERT INTO ratings (user_id, series_id, score) VALUES ($1, $2, $3)
ON CONFLICT (user_id, series_id) DO UPDATE SET score = EXCLUDED.score, created_at = now()`,
			userID, seriesID, score)
		return err
	})
}

func (r *Repo) DeleteRating(ctx context.Context, userID, slug string) error {
	return r.withSeries(ctx, slug, func(tx pgx.Tx, seriesID string) error {
		_, err := tx.Exec(ctx, `DELETE FROM ratings WHERE user_id = $1 AND series_id = $2`, userID, seriesID)
		return err
	})
}

// withSeries รัน fn แล้วคำนวณคะแนนรวมใหม่ในทรานแซกชันเดียว
// FOR UPDATE ที่แถว series ทำให้คนให้คะแนนพร้อมกันเข้าคิว — score_count ไม่เพี้ยน
func (r *Repo) withSeries(ctx context.Context, slug string, fn func(pgx.Tx, string) error) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op ถ้า commit แล้ว

	var seriesID string
	err = tx.QueryRow(ctx, publishedSeriesID+` FOR UPDATE`, slug).Scan(&seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("หาเรื่อง: %w", err)
	}
	if err := fn(tx, seriesID); err != nil {
		return fmt.Errorf("บันทึกคะแนน: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE series SET
  score       = (SELECT round(avg(score)::numeric, 1) FROM ratings WHERE series_id = $1),
  score_count = (SELECT count(*) FROM ratings WHERE series_id = $1),
  updated_at  = now()
WHERE id = $1`, seriesID); err != nil {
		return fmt.Errorf("คำนวณคะแนนรวม: %w", err)
	}
	return tx.Commit(ctx)
}

// ─────────────────────── Comments ───────────────────────

const commentCols = `
  c.id::text, c.body, c.user_id::text, u.display_name,
  e.number::float8, c.parent_id::text, c.status, c.created_at`

func scanComment(row pgx.Row) (Comment, error) {
	var c Comment
	err := row.Scan(&c.ID, &c.Body, &c.AuthorID, &c.AuthorName, &c.EpisodeNumber, &c.ParentID, &c.Status, &c.CreatedAt)
	return c, err
}

// ListComments คืนคอมเมนต์หลัก (ใหม่สุดก่อน) พร้อมคำตอบ (เก่าสุดก่อน) — ซ้อนชั้นเดียว
func (r *Repo) ListComments(ctx context.Context, q ListQuery) ([]Comment, int, error) {
	seriesID, episodeID, err := r.resolveTarget(ctx, r.db, q.Slug, q.Episode)
	if err != nil {
		return nil, 0, err
	}

	// episode_id IS NOT DISTINCT FROM: NULL = คอมเมนต์ระดับเรื่อง, มีค่า = เฉพาะตอนนั้น
	const where = `c.series_id = $1 AND c.episode_id IS NOT DISTINCT FROM $2::uuid
  AND c.parent_id IS NULL AND c.status = 'VISIBLE'`

	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM comments c WHERE `+where, seriesID, episodeID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("นับคอมเมนต์: %w", err)
	}

	rows, err := r.db.Query(ctx, `
SELECT `+commentCols+`
FROM comments c
JOIN users u ON u.id = c.user_id
LEFT JOIN episodes e ON e.id = c.episode_id
WHERE `+where+`
ORDER BY c.created_at DESC
LIMIT $3 OFFSET $4`, seriesID, episodeID, q.Limit, (q.Page-1)*q.Limit)
	if err != nil {
		return nil, 0, fmt.Errorf("อ่านคอมเมนต์: %w", err)
	}
	top, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Comment, error) { return scanComment(row) })
	if err != nil {
		return nil, 0, err
	}
	if len(top) == 0 {
		return []Comment{}, total, nil
	}

	ids := make([]string, len(top))
	index := make(map[string]int, len(top))
	for i := range top {
		top[i].Replies = []Comment{}
		ids[i] = top[i].ID
		index[top[i].ID] = i
	}
	rows, err = r.db.Query(ctx, `
SELECT `+commentCols+`
FROM comments c
JOIN users u ON u.id = c.user_id
LEFT JOIN episodes e ON e.id = c.episode_id
WHERE c.parent_id = ANY($1::uuid[]) AND c.status = 'VISIBLE'
ORDER BY c.created_at ASC`, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("อ่านคำตอบ: %w", err)
	}
	replies, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Comment, error) { return scanComment(row) })
	if err != nil {
		return nil, 0, err
	}
	for _, rep := range replies {
		if rep.ParentID == nil {
			continue
		}
		if i, ok := index[*rep.ParentID]; ok {
			rep.Replies = []Comment{}
			top[i].Replies = append(top[i].Replies, rep)
		}
	}
	return top, total, nil
}

func (r *Repo) InsertComment(ctx context.Context, userID string, in NewComment) (Comment, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Comment{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op ถ้า commit แล้ว

	seriesID, episodeID, err := r.resolveTarget(ctx, tx, in.Slug, in.Episode)
	if err != nil {
		return Comment{}, err
	}

	var parentID *string
	if in.ParentID != "" {
		// ตอบได้ชั้นเดียว: ถ้าตอบ "คำตอบ" ให้ผูกกับคอมเมนต์หลักของมันแทน
		// และต้องอยู่หน้าเดียวกัน (เรื่อง/ตอนเดียวกัน) กันยิง parent ข้ามหน้า
		var root string
		err := tx.QueryRow(ctx, `
SELECT COALESCE(parent_id, id)::text FROM comments
WHERE id = $1 AND series_id = $2 AND episode_id IS NOT DISTINCT FROM $3::uuid AND status = 'VISIBLE'`,
			in.ParentID, seriesID, episodeID).Scan(&root)
		if errors.Is(err, pgx.ErrNoRows) {
			return Comment{}, fmt.Errorf("%w: ไม่พบคอมเมนต์ที่จะตอบ", httpx.ErrNotFound)
		}
		if err != nil {
			return Comment{}, fmt.Errorf("หาคอมเมนต์ที่จะตอบ: %w", err)
		}
		parentID = &root
	}

	var id string
	if err := tx.QueryRow(ctx, `
INSERT INTO comments (user_id, series_id, episode_id, parent_id, body)
VALUES ($1, $2, $3::uuid, $4::uuid, $5) RETURNING id::text`,
		userID, seriesID, episodeID, parentID, in.Body).Scan(&id); err != nil {
		return Comment{}, fmt.Errorf("บันทึกคอมเมนต์: %w", err)
	}

	c, err := scanComment(tx.QueryRow(ctx, `
SELECT `+commentCols+`
FROM comments c JOIN users u ON u.id = c.user_id LEFT JOIN episodes e ON e.id = c.episode_id
WHERE c.id = $1`, id))
	if err != nil {
		return Comment{}, err
	}
	c.Replies = []Comment{}
	return c, tx.Commit(ctx)
}

// SetCommentStatus — ownerID ว่าง + canModerate = เปลี่ยนของใครก็ได้
// ไม่มีสิทธิ์ตอบ NotFound (ไม่บอกว่ามีคอมเมนต์นี้อยู่ กันไล่เดา id)
func (r *Repo) SetCommentStatus(ctx context.Context, commentID, status, ownerID string, canModerate bool) error {
	tag, err := r.db.Exec(ctx, `
UPDATE comments SET status = $2
WHERE id = $1 AND ($4 OR user_id = NULLIF($3, '')::uuid)`,
		commentID, status, ownerID, canModerate)
	if err != nil {
		return fmt.Errorf("เปลี่ยนสถานะคอมเมนต์: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

type AdminComment struct {
	Comment
	SeriesSlug  string `json:"seriesSlug"`
	SeriesTitle string `json:"seriesTitle"`
	AuthorEmail string `json:"authorEmail"`
}

func (r *Repo) ListForModeration(ctx context.Context, status string, page, limit int) ([]AdminComment, int, error) {
	const where = `($1 = '' OR c.status = $1)`
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM comments c WHERE `+where, status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("นับคอมเมนต์: %w", err)
	}
	rows, err := r.db.Query(ctx, `
SELECT `+commentCols+`, s.slug, COALESCE(st.title, s.slug), u.email
FROM comments c
JOIN users u ON u.id = c.user_id
JOIN series s ON s.id = c.series_id
LEFT JOIN series_translations st ON st.series_id = s.id AND st.locale = 'th'
LEFT JOIN episodes e ON e.id = c.episode_id
WHERE `+where+`
ORDER BY c.created_at DESC
LIMIT $2 OFFSET $3`, status, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, fmt.Errorf("อ่านคอมเมนต์: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (AdminComment, error) {
		var a AdminComment
		err := row.Scan(&a.ID, &a.Body, &a.AuthorID, &a.AuthorName, &a.EpisodeNumber, &a.ParentID,
			&a.Status, &a.CreatedAt, &a.SeriesSlug, &a.SeriesTitle, &a.AuthorEmail)
		a.Replies = []Comment{}
		return a, err
	})
	return items, total, err
}

// querier = pool หรือ tx — resolveTarget ใช้ได้ทั้งในและนอกทรานแซกชัน
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// resolveTarget แปลง slug (+ เลขตอน) เป็น id — ตอนต้องเผยแพร่แล้วด้วย
func (r *Repo) resolveTarget(ctx context.Context, q querier, slug string, episode *float64) (string, *string, error) {
	var seriesID string
	err := q.QueryRow(ctx, publishedSeriesID, slug).Scan(&seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, httpx.ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("หาเรื่อง: %w", err)
	}
	if episode == nil {
		return seriesID, nil, nil
	}
	var episodeID string
	err = q.QueryRow(ctx, `
SELECT id::text FROM episodes
WHERE series_id = $1 AND number = $2 AND published_at IS NOT NULL
ORDER BY season_id NULLS FIRST LIMIT 1`, seriesID, *episode).Scan(&episodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, fmt.Errorf("%w: ไม่พบตอนนี้", httpx.ErrNotFound)
	}
	if err != nil {
		return "", nil, fmt.Errorf("หาตอน: %w", err)
	}
	return seriesID, &episodeID, nil
}
