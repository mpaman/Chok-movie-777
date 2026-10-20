package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mpaman/aniwaku-backend/internal/ingest"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

var (
	validStatus = map[string]bool{"AIRING": true, "FINISHED": true, "UPCOMING": true, "HIATUS": true}
	validType   = map[string]bool{"TV": true, "MOVIE": true, "OVA": true, "ONA": true, "SPECIAL": true}
)

// ensureEpisode สร้าง episode (และ season ถ้าระบุ) ให้ถ้ายังไม่มี — เรียกก่อน ingest
// เพื่อให้อัปโหลดตอนใหม่/เรื่องที่เพิ่งสร้างได้เลยโดยไม่ต้องไปสร้าง episode แยก
func (h *Handler) ensureEpisode(ctx context.Context, t ingest.Target) error {
	var seriesID string
	err := h.db.QueryRow(ctx, `SELECT id::text FROM series WHERE slug = $1`, t.SeriesSlug).Scan(&seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: ไม่พบเรื่อง %q — สร้างเรื่องก่อนแล้วค่อยอัปโหลด", httpx.ErrBadRequest, t.SeriesSlug)
	}
	if err != nil {
		return fmt.Errorf("หาเรื่อง: %w", err)
	}

	var seasonID *string
	if t.SeasonNumber != nil {
		var sid string
		e := h.db.QueryRow(ctx, `SELECT id::text FROM seasons WHERE series_id = $1 AND number = $2`,
			seriesID, *t.SeasonNumber).Scan(&sid)
		if errors.Is(e, pgx.ErrNoRows) {
			if e2 := h.db.QueryRow(ctx,
				`INSERT INTO seasons (series_id, number) VALUES ($1, $2) RETURNING id::text`,
				seriesID, *t.SeasonNumber).Scan(&sid); e2 != nil {
				return fmt.Errorf("สร้าง season: %w", e2)
			}
		} else if e != nil {
			return e
		}
		seasonID = &sid
	}

	title := fmt.Sprintf("ตอนที่ %g", t.EpisodeNumber)
	_, err = h.db.Exec(ctx, `
INSERT INTO episodes (series_id, season_id, number, title_th, published_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (series_id, season_id, number) DO NOTHING`,
		seriesID, seasonID, t.EpisodeNumber, title)
	if err != nil {
		return fmt.Errorf("สร้างตอน: %w", err)
	}
	return nil
}

// ───────────────────────── Series CRUD ─────────────────────────

type seriesRow struct {
	Slug         string `json:"slug"`
	TitleTh      string `json:"titleTh"`
	Status       string `json:"status"`
	Type         string `json:"type"`
	Published    bool   `json:"published"`
	EpisodeCount int    `json:"episodeCount"`
	PosterURL    string `json:"posterUrl"`
}

func (h *Handler) listSeries(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.Query(r.Context(), `
SELECT s.slug, COALESCE(t.title, ''), s.status, s.type, (s.published_at IS NOT NULL),
       (SELECT count(*) FROM episodes e WHERE e.series_id = s.id),
       COALESCE(s.poster_key, '')
FROM series s
LEFT JOIN series_translations t ON t.series_id = s.id AND t.locale = 'th'
ORDER BY s.updated_at DESC`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()

	out := []seriesRow{}
	for rows.Next() {
		var s seriesRow
		var posterKey string
		if err := rows.Scan(&s.Slug, &s.TitleTh, &s.Status, &s.Type, &s.Published, &s.EpisodeCount, &posterKey); err != nil {
			httpx.Fail(w, err)
			return
		}
		s.PosterURL = h.url(posterKey)
		out = append(out, s)
	}
	httpx.OK(w, out)
}

// ───────────────────────── Series detail + Episodes ─────────────────────────

type episodeRow struct {
	ID        string  `json:"id"`
	Number    float64 `json:"number"`
	TitleTh   string  `json:"titleTh"`
	Published bool    `json:"published"`
	HasVideo  bool    `json:"hasVideo"`
	ThumbURL  string  `json:"thumbUrl"`
}

type seriesDetail struct {
	Slug      string       `json:"slug"`
	TitleTh   string       `json:"titleTh"`
	TitleEn   string       `json:"titleEn"`
	Synopsis  string       `json:"synopsis"`
	Status    string       `json:"status"`
	Type      string       `json:"type"`
	Published bool         `json:"published"`
	PosterURL string       `json:"posterUrl"`
	Episodes  []episodeRow `json:"episodes"`
}

func (h *Handler) getSeriesDetail(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	ctx := r.Context()

	var d seriesDetail
	var seriesID, posterKey string
	err := h.db.QueryRow(ctx, `
SELECT s.id::text, s.slug, COALESCE(th.title,''), COALESCE(en.title,''), COALESCE(th.synopsis,''),
       s.status, s.type, (s.published_at IS NOT NULL), COALESCE(s.poster_key,'')
FROM series s
LEFT JOIN series_translations th ON th.series_id = s.id AND th.locale = 'th'
LEFT JOIN series_translations en ON en.series_id = s.id AND en.locale = 'en'
WHERE s.slug = $1`, slug).
		Scan(&seriesID, &d.Slug, &d.TitleTh, &d.TitleEn, &d.Synopsis, &d.Status, &d.Type, &d.Published, &posterKey)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	d.PosterURL = h.url(posterKey)

	rows, err := h.db.Query(ctx, `
SELECT e.id::text, e.number::float8, COALESCE(e.title_th,''), (e.published_at IS NOT NULL),
       EXISTS(SELECT 1 FROM video_assets v WHERE v.episode_id = e.id AND v.status='READY'),
       COALESCE(e.thumbnail_key,'')
FROM episodes e WHERE e.series_id = $1 ORDER BY e.number`, seriesID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()

	d.Episodes = []episodeRow{}
	for rows.Next() {
		var ep episodeRow
		var thumbKey string
		if err := rows.Scan(&ep.ID, &ep.Number, &ep.TitleTh, &ep.Published, &ep.HasVideo, &thumbKey); err != nil {
			httpx.Fail(w, err)
			return
		}
		ep.ThumbURL = h.url(thumbKey)
		d.Episodes = append(d.Episodes, ep)
	}
	httpx.OK(w, d)
}

type createEpisodeReq struct {
	Number  float64 `json:"number"`
	TitleTh string  `json:"titleTh"`
}

func (h *Handler) createEpisode(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var req createEpisodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: JSON ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}
	var seriesID string
	err := h.db.QueryRow(r.Context(), `SELECT id::text FROM series WHERE slug=$1`, slug).Scan(&seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	title := req.TitleTh
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("ตอนที่ %g", req.Number)
	}
	_, err = h.db.Exec(r.Context(), `
INSERT INTO episodes (series_id, number, title_th, published_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (series_id, season_id, number) DO NOTHING`, seriesID, req.Number, title)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: map[string]any{"number": req.Number}})
}

type updateEpisodeReq struct {
	TitleTh   *string `json:"titleTh"`
	Published *bool   `json:"published"`
}

func (h *Handler) updateEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req updateEpisodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: JSON ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}
	if req.TitleTh != nil {
		if _, err := h.db.Exec(r.Context(),
			`UPDATE episodes SET title_th=$1, updated_at=now() WHERE id=$2`, *req.TitleTh, id); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if req.Published != nil {
		if _, err := h.db.Exec(r.Context(), `
UPDATE episodes SET published_at = CASE WHEN $1 THEN COALESCE(published_at, now()) ELSE NULL END, updated_at=now()
WHERE id=$2`, *req.Published, id); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	httpx.OK(w, map[string]string{"id": id})
}

func (h *Handler) deleteEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tag, err := h.db.Exec(r.Context(), `DELETE FROM episodes WHERE id=$1`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	h.purgeEpisodes(r.Context(), []string{id})
	httpx.OK(w, map[string]string{"deleted": id})
}

// purgeEpisodes ลบไฟล์ใน storage ของตอนที่ถูกลบจาก DB แล้ว
//
// best-effort: DB คือ source of truth — ลบ object ไม่สำเร็จแค่เหลือ orphan
// (เปลืองที่แต่ไม่ทำให้เว็บพัง) จึง log ไว้แทนการ fail request
func (h *Handler) purgeEpisodes(ctx context.Context, ids []string) {
	for _, id := range ids {
		if err := h.ingest.PurgeEpisode(ctx, id); err != nil {
			slog.Warn("ลบไฟล์ของตอนใน storage ไม่สำเร็จ — เหลือ orphan", "episode", id, "err", err)
		}
	}
}

type createSeriesReq struct {
	Slug      string `json:"slug"`
	TitleTh   string `json:"titleTh"`
	TitleEn   string `json:"titleEn"`
	Synopsis  string `json:"synopsis"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	Published *bool  `json:"published"`
}

func (h *Handler) createSeries(w http.ResponseWriter, r *http.Request) {
	var req createSeriesReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: JSON ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}
	req.Slug = strings.TrimSpace(strings.ToLower(req.Slug))
	if req.Slug == "" || strings.TrimSpace(req.TitleTh) == "" {
		httpx.Fail(w, fmt.Errorf("%w: ต้องมี slug และ titleTh", httpx.ErrBadRequest))
		return
	}
	if req.Type == "" {
		req.Type = "TV"
	}
	if req.Status == "" {
		req.Status = "FINISHED"
	}
	if !validType[req.Type] || !validStatus[req.Status] {
		httpx.Fail(w, fmt.Errorf("%w: type/status ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}
	published := req.Published == nil || *req.Published // default = เผยแพร่เลย

	tx, err := h.db.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	var seriesID string
	err = tx.QueryRow(r.Context(), `
INSERT INTO series (slug, type, status, published_at)
VALUES ($1, $2, $3, CASE WHEN $4 THEN now() ELSE NULL END)
RETURNING id::text`, req.Slug, req.Type, req.Status, published).Scan(&seriesID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			httpx.Fail(w, fmt.Errorf("%w: slug %q ถูกใช้แล้ว", httpx.ErrBadRequest, req.Slug))
			return
		}
		httpx.Fail(w, err)
		return
	}

	if _, err := tx.Exec(r.Context(),
		`INSERT INTO series_translations (series_id, locale, title, synopsis) VALUES ($1, 'th', $2, $3)`,
		seriesID, req.TitleTh, nullIfEmpty(req.Synopsis)); err != nil {
		httpx.Fail(w, err)
		return
	}
	if strings.TrimSpace(req.TitleEn) != "" {
		if _, err := tx.Exec(r.Context(),
			`INSERT INTO series_translations (series_id, locale, title) VALUES ($1, 'en', $2)`,
			seriesID, req.TitleEn); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: map[string]string{"slug": req.Slug}})
}

type updateSeriesReq struct {
	TitleTh   *string `json:"titleTh"`
	TitleEn   *string `json:"titleEn"`
	Synopsis  *string `json:"synopsis"`
	Status    *string `json:"status"`
	Published *bool   `json:"published"`
}

func (h *Handler) updateSeries(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var req updateSeriesReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: JSON ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}

	var seriesID string
	err := h.db.QueryRow(r.Context(), `SELECT id::text FROM series WHERE slug = $1`, slug).Scan(&seriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	ctx := r.Context()
	// title/synopsis (th) — ดึงของเดิมมา merge เพื่อ upsert ทั้งแถว
	if req.TitleTh != nil || req.Synopsis != nil {
		var curTitle, curSyn string
		_ = h.db.QueryRow(ctx,
			`SELECT COALESCE(title,''), COALESCE(synopsis,'') FROM series_translations WHERE series_id=$1 AND locale='th'`,
			seriesID).Scan(&curTitle, &curSyn)
		if req.TitleTh != nil {
			curTitle = *req.TitleTh
		}
		if req.Synopsis != nil {
			curSyn = *req.Synopsis
		}
		if _, err := h.db.Exec(ctx, `
INSERT INTO series_translations (series_id, locale, title, synopsis) VALUES ($1, 'th', $2, $3)
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title, synopsis = EXCLUDED.synopsis`,
			seriesID, curTitle, nullIfEmpty(curSyn)); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if req.TitleEn != nil {
		if _, err := h.db.Exec(ctx, `
INSERT INTO series_translations (series_id, locale, title) VALUES ($1, 'en', $2)
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title`,
			seriesID, *req.TitleEn); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if req.Status != nil {
		if !validStatus[*req.Status] {
			httpx.Fail(w, fmt.Errorf("%w: status ไม่ถูกต้อง", httpx.ErrBadRequest))
			return
		}
		if _, err := h.db.Exec(ctx, `UPDATE series SET status=$1, updated_at=now() WHERE id=$2`, *req.Status, seriesID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if req.Published != nil {
		if _, err := h.db.Exec(ctx, `
UPDATE series SET published_at = CASE WHEN $1 THEN COALESCE(published_at, now()) ELSE NULL END, updated_at=now()
WHERE id=$2`, *req.Published, seriesID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	httpx.OK(w, map[string]string{"slug": slug})
}

func (h *Handler) deleteSeries(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// เก็บ id ตอนไว้ก่อน — หลังลบ series ตอนหายตาม ON DELETE CASCADE จะไม่รู้ว่าต้องลบไฟล์ไหน
	rows, err := h.db.Query(r.Context(),
		`SELECT e.id::text FROM episodes e JOIN series s ON s.id = e.series_id WHERE s.slug = $1`, slug)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	episodeIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	tag, err := h.db.Exec(r.Context(), `DELETE FROM series WHERE slug = $1`, slug)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	h.purgeEpisodes(r.Context(), episodeIDs)
	httpx.OK(w, map[string]string{"deleted": slug})
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
