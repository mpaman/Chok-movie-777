package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
	"github.com/mpaman/aniwaku-backend/internal/playback"
)

// feature ที่ admin ให้ได้ — ต้องตรงกับที่ playback/แพ็กใช้ (ห้ามพิมพ์อะไรก็ได้ลง DB)
var grantableFeatures = map[string]bool{"WATCH_HD": true, "WATCH_4K": true, "NO_ADS": true, "DOWNLOAD": true}

var validRoles = map[string]bool{"USER": true, "MOD": true, "ADMIN": true}

type adminUser struct {
	ID               string        `json:"id"`
	Email            string        `json:"email"`
	DisplayName      string        `json:"displayName"`
	Role             string        `json:"role"`
	CreatedAt        time.Time     `json:"createdAt"`
	SubscriptionEnd  *time.Time    `json:"subscriptionEnd"`
	Entitlements     []entitlement `json:"entitlements"`
	CommentCount     int           `json:"commentCount"`
	SuccessfulPayAmt int           `json:"paidCents"`
}

type entitlement struct {
	Feature   string     `json:"feature"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Source    string     `json:"source"`
}

func (h *Handler) registerUsers(mux *http.ServeMux) {
	admin := h.tokens.RequireRole(authz.RoleAdmin)
	mux.Handle("GET /v1/admin/users", admin(http.HandlerFunc(h.listUsers)))
	mux.Handle("PATCH /v1/admin/users/{id}", admin(http.HandlerFunc(h.updateUserRole)))
	mux.Handle("POST /v1/admin/users/{id}/entitlements", admin(http.HandlerFunc(h.grantEntitlement)))
	mux.Handle("DELETE /v1/admin/users/{id}/entitlements/{feature}", admin(http.HandlerFunc(h.revokeEntitlement)))
	mux.Handle("POST /v1/admin/episodes/{id}/thumbnail", admin(http.HandlerFunc(h.gdriveThumbnail)))
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const limit = 30
	// ค้นด้วย email/ชื่อ — escape % _ กันผู้ใช้พิมพ์ wildcard เอง
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"

	var total int
	if err := h.db.QueryRow(r.Context(),
		`SELECT count(*) FROM users WHERE email::text ILIKE $1 OR display_name ILIKE $1`, like).Scan(&total); err != nil {
		httpx.Fail(w, err)
		return
	}

	rows, err := h.db.Query(r.Context(), `
SELECT u.id::text, u.email::text, u.display_name, u.role, u.created_at,
       s.current_period_end,
       COALESCE((SELECT json_agg(json_build_object('feature', e.feature, 'expiresAt', e.expires_at, 'source', e.source)
                          ORDER BY e.feature)
                 FROM entitlements e WHERE e.user_id = u.id AND (e.expires_at IS NULL OR e.expires_at > now())), '[]'),
       (SELECT count(*) FROM comments c WHERE c.user_id = u.id),
       COALESCE((SELECT sum(amount_cents) FROM payments p WHERE p.user_id = u.id AND p.status = 'SUCCESSFUL'), 0)
FROM users u
LEFT JOIN subscriptions s ON s.user_id = u.id
WHERE u.email::text ILIKE $1 OR u.display_name ILIKE $1
ORDER BY u.created_at DESC
LIMIT $2 OFFSET $3`, like, limit, (page-1)*limit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	users, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adminUser, error) {
		var u adminUser
		err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.CreatedAt,
			&u.SubscriptionEnd, &u.Entitlements, &u.CommentCount, &u.SuccessfulPayAmt)
		return u, err
	})
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OKList(w, users, httpx.Meta{Page: page, Limit: limit, Total: total, HasMore: page*limit < total})
}

func (h *Handler) updateUserRole(w http.ResponseWriter, r *http.Request) {
	me, _ := authz.FromContext(r.Context())
	id := r.PathValue("id")
	var req struct {
		Role string `json:"role"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validRoles[req.Role] {
		httpx.Fail(w, fmt.Errorf("%w: role ต้องเป็น USER, MOD หรือ ADMIN", httpx.ErrBadRequest))
		return
	}
	// กันล็อกตัวเองออกจากหลังบ้าน (ไม่มี admin เหลือ = ต้องแก้ DB มือ)
	if id == me.UserID && req.Role != "ADMIN" {
		httpx.Fail(w, fmt.Errorf("%w: ลดสิทธิ์ตัวเองไม่ได้", httpx.ErrBadRequest))
		return
	}
	tag, err := h.db.Exec(r.Context(), `UPDATE users SET role = $2, updated_at = now() WHERE id = $1`, id, req.Role)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	// JWT ที่ออกไปแล้วยังถือ role เดิมจนหมดอายุ (15 นาที) — เพิกถอน refresh ให้ต้องล็อกอินใหม่
	if _, err := h.db.Exec(r.Context(),
		`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]string{"role": req.Role})
}

func (h *Handler) grantEntitlement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Feature string `json:"feature"`
		Days    int    `json:"days"` // 0 = ถาวร
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !grantableFeatures[req.Feature] {
		httpx.Fail(w, fmt.Errorf("%w: feature ไม่รู้จัก", httpx.ErrBadRequest))
		return
	}
	if req.Days < 0 || req.Days > 3650 {
		httpx.Fail(w, fmt.Errorf("%w: จำนวนวันต้องอยู่ระหว่าง 0-3650", httpx.ErrBadRequest))
		return
	}
	var expires *time.Time
	if req.Days > 0 {
		t := time.Now().Add(time.Duration(req.Days) * 24 * time.Hour)
		expires = &t
	}
	_, err := h.db.Exec(r.Context(), `
INSERT INTO entitlements (user_id, feature, expires_at, source) VALUES ($1, $2, $3, 'MANUAL')
ON CONFLICT (user_id, feature) DO UPDATE SET expires_at = EXCLUDED.expires_at, source = 'MANUAL'`,
		r.PathValue("id"), req.Feature, expires)
	if err != nil {
		httpx.Fail(w, mapFK(err))
		return
	}
	httpx.OK(w, map[string]any{"feature": req.Feature, "expiresAt": expires})
}

func (h *Handler) revokeEntitlement(w http.ResponseWriter, r *http.Request) {
	tag, err := h.db.Exec(r.Context(), `DELETE FROM entitlements WHERE user_id = $1 AND feature = $2`,
		r.PathValue("id"), r.PathValue("feature"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	httpx.OK(w, map[string]bool{"revoked": true})
}

// gdriveThumbnail สร้างภาพปกให้ตอนที่เล่นจาก Google Drive (ไม่ผ่าน ingest จึงไม่มีภาพปก)
func (h *Handler) gdriveThumbnail(w http.ResponseWriter, r *http.Request) {
	episodeID := r.PathValue("id")
	var key string
	var duration int
	err := h.db.QueryRow(r.Context(), `
SELECT manifest_key, COALESCE(duration_sec, 0) FROM video_assets
WHERE episode_id = $1 AND provider = 'GDRIVE' ORDER BY kind LIMIT 1`, episodeID).Scan(&key, &duration)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, fmt.Errorf("%w: ตอนนี้ไม่ได้เล่นจาก Google Drive", httpx.ErrNotFound))
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	url, err := playback.GDriveDownloadURL(strings.TrimPrefix(key, playback.GDriveKeyPrefix))
	if err != nil {
		httpx.Fail(w, fmt.Errorf("%w: %s", httpx.ErrBadRequest, err.Error()))
		return
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: เครื่อง server ยังไม่ได้ติดตั้ง ffmpeg", httpx.ErrBadRequest))
		return
	}
	// ffmpeg ดึงผ่านเน็ต — ให้เวลาพอแต่ไม่ค้างไม่รู้จบ
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	thumbKey, err := h.ingest.ThumbnailFromURL(ctx, episodeID, url, duration)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]string{"thumbnailUrl": h.url(thumbKey)})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: รูปแบบข้อมูลไม่ถูกต้อง", httpx.ErrBadRequest))
		return false
	}
	return true
}

// mapFK แปลง foreign key violation (user id ไม่มีอยู่จริง) / uuid ผิดรูป เป็น 404
func mapFK(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "22P02") {
		return httpx.ErrNotFound
	}
	return err
}
