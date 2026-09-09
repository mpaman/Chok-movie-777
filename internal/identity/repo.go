package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Repo struct {
	db *pgxpool.Pool
}

func NewRepo(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

// User คือแถวใน users — PasswordHash ไม่มี json tag เพราะห้ามหลุดออก API เด็ดขาด
type User struct {
	ID           string
	Email        string
	PasswordHash string
	DisplayName  string
	AvatarKey    string
	Locale       string
	Role         string
	CreatedAt    time.Time
}

// ErrEmailTaken แยกจาก error อื่นเพื่อให้ handler ตอบ 409 ได้ถูก
var ErrEmailTaken = errors.New("email ถูกใช้แล้ว")

func (r *Repo) CreateUser(ctx context.Context, email, passwordHash, displayName string) (User, error) {
	const sql = `
INSERT INTO users (email, password_hash, display_name)
VALUES ($1, $2, $3)
RETURNING id::text, email::text, COALESCE(password_hash,''), display_name,
          COALESCE(avatar_key,''), locale, role, created_at`

	var u User
	err := r.db.QueryRow(ctx, sql, email, passwordHash, displayName).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.AvatarKey, &u.Locale, &u.Role, &u.CreatedAt)

	// 23505 = unique_violation — ดักเฉพาะ constraint ของ email
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("สร้างผู้ใช้ไม่สำเร็จ: %w", err)
	}
	return u, nil
}

const selectUser = `
SELECT id::text, email::text, COALESCE(password_hash,''), display_name,
       COALESCE(avatar_key,''), locale, role, created_at
FROM users `

func (r *Repo) FindByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := r.db.QueryRow(ctx, selectUser+`WHERE email = $1`, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.AvatarKey, &u.Locale, &u.Role, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, httpx.ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("ค้นหาผู้ใช้ด้วย email: %w", err)
	}
	return u, nil
}

func (r *Repo) FindByID(ctx context.Context, id string) (User, error) {
	var u User
	err := r.db.QueryRow(ctx, selectUser+`WHERE id = $1`, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.DisplayName, &u.AvatarKey, &u.Locale, &u.Role, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, httpx.ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("ค้นหาผู้ใช้ด้วย id: %w", err)
	}
	return u, nil
}

// ─────────────────────── Sessions (refresh token) ───────────────────────

// CreateSession เก็บเฉพาะ hash ของ refresh token
// ถ้า DB หลุด คนที่ได้ไปจะเอา token กลับคืนไม่ได้
func (r *Repo) CreateSession(ctx context.Context, userID, tokenHash, userAgent, ipHash string, expiresAt time.Time) (string, error) {
	const sql = `
INSERT INTO sessions (user_id, refresh_token_hash, user_agent, ip_hash, expires_at)
VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), $5)
RETURNING id::text`

	var id string
	if err := r.db.QueryRow(ctx, sql, userID, tokenHash, userAgent, ipHash, expiresAt).Scan(&id); err != nil {
		return "", fmt.Errorf("สร้าง session ไม่สำเร็จ: %w", err)
	}
	return id, nil
}

type Session struct {
	ID        string
	UserID    string
	ExpiresAt time.Time
}

// FindActiveSession หา session ที่ยังไม่หมดอายุและยังไม่ถูกเพิกถอน
func (r *Repo) FindActiveSession(ctx context.Context, tokenHash string) (Session, error) {
	const sql = `
SELECT id::text, user_id::text, expires_at
FROM sessions
WHERE refresh_token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now()`

	var s Session
	err := r.db.QueryRow(ctx, sql, tokenHash).Scan(&s.ID, &s.UserID, &s.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, httpx.ErrUnauthorized
	}
	if err != nil {
		return Session{}, fmt.Errorf("ค้นหา session: %w", err)
	}
	return s, nil
}

// RotateSession เพิกถอนอันเก่าและออกอันใหม่ในทรานแซกชันเดียว
//
// การหมุน token ทุกครั้งที่ refresh คือสิ่งที่ทำให้ตรวจจับ token ที่ถูกขโมยได้:
// ถ้ามีคนเอา refresh token เก่าไปใช้ซ้ำ มันจะถูกเพิกถอนไปแล้วจึงใช้ไม่ได้
func (r *Repo) RotateSession(ctx context.Context, oldSessionID, userID, newHash, userAgent, ipHash string, expiresAt time.Time) (string, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("เริ่ม transaction ไม่สำเร็จ: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`,
		oldSessionID); err != nil {
		return "", fmt.Errorf("เพิกถอน session เก่าไม่สำเร็จ: %w", err)
	}

	var newID string
	if err := tx.QueryRow(ctx,
		`INSERT INTO sessions (user_id, refresh_token_hash, user_agent, ip_hash, expires_at)
		 VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), $5) RETURNING id::text`,
		userID, newHash, userAgent, ipHash, expiresAt).Scan(&newID); err != nil {
		return "", fmt.Errorf("สร้าง session ใหม่ไม่สำเร็จ: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit ไม่สำเร็จ: %w", err)
	}
	return newID, nil
}

func (r *Repo) RevokeSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE refresh_token_hash = $1 AND revoked_at IS NULL`,
		tokenHash)
	if err != nil {
		return fmt.Errorf("เพิกถอน session ไม่สำเร็จ: %w", err)
	}
	return nil
}

// RevokeAllSessions ใช้ตอน "ออกจากระบบทุกอุปกรณ์" หรือเมื่อเปลี่ยนรหัสผ่าน
func (r *Repo) RevokeAllSessions(ctx context.Context, userID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`,
		userID)
	if err != nil {
		return fmt.Errorf("เพิกถอน session ทั้งหมดไม่สำเร็จ: %w", err)
	}
	return nil
}
