package identity

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

const maxDisplayNameRunes = 50

// ─────────────────────── Service ───────────────────────

func (s *Service) UpdateProfile(ctx context.Context, userID, displayName string) (PublicUser, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return PublicUser{}, fmt.Errorf("%w: ต้องระบุชื่อที่แสดง", httpx.ErrBadRequest)
	}
	if len([]rune(displayName)) > maxDisplayNameRunes {
		return PublicUser{}, fmt.Errorf("%w: ชื่อที่แสดงยาวเกิน %d ตัวอักษร", httpx.ErrBadRequest, maxDisplayNameRunes)
	}
	if err := s.repo.UpdateDisplayName(ctx, userID, displayName); err != nil {
		return PublicUser{}, err
	}
	return s.Me(ctx, userID)
}

// ChangePassword ตรวจรหัสเดิม → ตั้งรหัสใหม่ → เพิกถอนทุก session → ออกคู่ใหม่ให้เครื่องนี้
//
// เพิกถอนทุก session เพราะคนเปลี่ยนรหัสมักสงสัยว่าบัญชีโดนใช้ที่อื่น
// รหัสเดิมผิดตอบ 400 ไม่ใช่ 401 — 401 ทำให้ frontend ตีความว่าหลุดล็อกอิน
func (s *Service) ChangePassword(ctx context.Context, userID, current, next string, client ClientInfo) (TokenPair, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return TokenPair{}, err
	}
	if user.PasswordHash == "" ||
		bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(current)) != nil {
		return TokenPair{}, fmt.Errorf("%w: รหัสผ่านปัจจุบันไม่ถูกต้อง", httpx.ErrBadRequest)
	}
	if err := validateCredentials(user.Email, next); err != nil {
		return TokenPair{}, err
	}
	if current == next {
		return TokenPair{}, fmt.Errorf("%w: รหัสผ่านใหม่ต้องไม่ซ้ำกับรหัสเดิม", httpx.ErrBadRequest)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcryptCost)
	if err != nil {
		return TokenPair{}, fmt.Errorf("hash รหัสผ่านไม่สำเร็จ: %w", err)
	}
	if err := s.repo.UpdatePasswordAndRevoke(ctx, userID, string(hash)); err != nil {
		return TokenPair{}, err
	}
	return s.issuePair(ctx, user, client)
}

// ─────────────────────── Repo ───────────────────────

func (r *Repo) UpdateDisplayName(ctx context.Context, userID, name string) error {
	tag, err := r.db.Exec(ctx, `UPDATE users SET display_name = $2, updated_at = now() WHERE id = $1`, userID, name)
	if err != nil {
		return fmt.Errorf("แก้ชื่อที่แสดง: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

// UpdatePasswordAndRevoke ทำในทรานแซกชันเดียว — ถ้าเปลี่ยนรหัสสำเร็จแต่เพิกถอนไม่สำเร็จ
// session ของคนร้ายจะยังอยู่ ซึ่งแย่กว่าการล้มทั้งคู่
func (r *Repo) UpdatePasswordAndRevoke(ctx context.Context, userID, hash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op ถ้า commit แล้ว

	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, userID, hash); err != nil {
		return fmt.Errorf("เปลี่ยนรหัสผ่าน: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return fmt.Errorf("เพิกถอน session: %w", err)
	}
	return tx.Commit(ctx)
}

// ─────────────────────── Handler ───────────────────────

func (h *Handler) registerAccount(mux *http.ServeMux) {
	mux.Handle("PATCH /v1/me", h.tokens.Required(http.HandlerFunc(h.updateProfile)))
	mux.Handle("POST /v1/me/password", h.tokens.Required(http.HandlerFunc(h.changePassword)))
}

func (h *Handler) updateProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var req struct {
		DisplayName string `json:"displayName"`
	}
	if !decode(w, r, &req) {
		return
	}
	user, err := h.svc.UpdateProfile(r.Context(), userID, req.DisplayName)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OK(w, user)
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	// ใช้ limiter เดียวกับ login — เดารหัสเดิมผ่าน endpoint นี้ก็คือ brute force
	if !h.allow(w, r) {
		return
	}
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decode(w, r, &req) {
		return
	}
	pair, err := h.svc.ChangePassword(r.Context(), userID, req.CurrentPassword, req.NewPassword, clientInfo(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, pair)
}
