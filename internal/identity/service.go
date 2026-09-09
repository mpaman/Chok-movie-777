package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

// bcryptCost 12 — ช้าพอที่จะกัน brute force (ราว 250ms/ครั้งบนเครื่องปัจจุบัน)
// แต่ยังไม่ช้าจนผู้ใช้รู้สึกตอน login
const bcryptCost = 12

// dummyHash ใช้เผา CPU เท่ากับการเช็ครหัสผ่านจริงเมื่อไม่พบ email
// กัน timing attack ที่ใช้เวลาตอบมาเดาว่า email ไหนมีอยู่ในระบบ
//
// สร้างตอน init แทนการ hardcode เพราะ hash ที่ก๊อปมาอาจ parse ไม่ผ่าน
// ซึ่งจะทำให้ CompareHashAndPassword คืน error ทันทีโดยไม่เผา CPU — เสียจุดประสงค์
var dummyHash []byte

func init() {
	h, err := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcryptCost)
	if err != nil {
		panic("สร้าง dummy hash ไม่สำเร็จ: " + err.Error())
	}
	dummyHash = h
}

type Service struct {
	repo       *Repo
	tokens     *authz.Manager
	refreshTTL time.Duration
}

func NewService(repo *Repo, tokens *authz.Manager, refreshTTL time.Duration) *Service {
	return &Service{repo: repo, tokens: tokens, refreshTTL: refreshTTL}
}

// TokenPair คือสิ่งที่ส่งกลับหลัง login/register/refresh
type TokenPair struct {
	AccessToken     string     `json:"accessToken"`
	AccessExpiresAt time.Time  `json:"accessExpiresAt"`
	RefreshToken    string     `json:"refreshToken"`
	User            PublicUser `json:"user"`
}

// PublicUser คือข้อมูลผู้ใช้ที่ปลอดภัยพอจะส่งออก — ไม่มี password hash
type PublicUser struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl"`
	Locale      string `json:"locale"`
	Role        string `json:"role"`
}

func toPublic(u User) PublicUser {
	return PublicUser{
		ID: u.ID, Email: u.Email, DisplayName: u.DisplayName,
		AvatarURL: u.AvatarKey, Locale: u.Locale, Role: u.Role,
	}
}

// ClientInfo ใช้บันทึกว่า session ถูกสร้างจากที่ไหน
type ClientInfo struct {
	UserAgent string
	IP        string
}

// ─────────────────────── Register ───────────────────────

func (s *Service) Register(ctx context.Context, email, password, displayName string, client ClientInfo) (TokenPair, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	displayName = strings.TrimSpace(displayName)

	if err := validateCredentials(email, password); err != nil {
		return TokenPair{}, err
	}
	if displayName == "" {
		// ถ้าไม่ตั้งชื่อ ใช้ส่วนหน้าของ email แทน
		displayName, _, _ = strings.Cut(email, "@")
	}
	if len([]rune(displayName)) > 50 {
		return TokenPair{}, fmt.Errorf("%w: ชื่อที่แสดงยาวเกิน 50 ตัวอักษร", httpx.ErrBadRequest)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return TokenPair{}, fmt.Errorf("hash รหัสผ่านไม่สำเร็จ: %w", err)
	}

	user, err := s.repo.CreateUser(ctx, email, string(hash), displayName)
	if err != nil {
		if errors.Is(err, ErrEmailTaken) {
			return TokenPair{}, fmt.Errorf("%w: อีเมลนี้ถูกใช้แล้ว", httpx.ErrConflict)
		}
		return TokenPair{}, err
	}

	return s.issuePair(ctx, user, client)
}

// ─────────────────────── Login ───────────────────────

func (s *Service) Login(ctx context.Context, email, password string, client ClientInfo) (TokenPair, error) {
	email = strings.TrimSpace(strings.ToLower(email))

	user, err := s.repo.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			// เผา CPU เท่ากับกรณีเจอ user เพื่อให้เวลาตอบใกล้เคียงกัน
			_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
			return TokenPair{}, httpx.ErrUnauthorized
		}
		return TokenPair{}, err
	}

	// ผู้ใช้ที่สมัครผ่าน OAuth อย่างเดียวจะไม่มี password hash
	if user.PasswordHash == "" {
		return TokenPair{}, httpx.ErrUnauthorized
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		// ไม่บอกว่า "รหัสผ่านผิด" หรือ "ไม่มีอีเมลนี้" — บอกรวมๆ ว่าเข้าไม่ได้
		return TokenPair{}, httpx.ErrUnauthorized
	}

	return s.issuePair(ctx, user, client)
}

// ─────────────────────── Refresh ───────────────────────

// Refresh ตรวจ refresh token แล้วออกคู่ใหม่พร้อมหมุน token เดิมทิ้ง
func (s *Service) Refresh(ctx context.Context, refreshToken string, client ClientInfo) (TokenPair, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return TokenPair{}, httpx.ErrUnauthorized
	}

	session, err := s.repo.FindActiveSession(ctx, hashToken(refreshToken))
	if err != nil {
		return TokenPair{}, err
	}

	user, err := s.repo.FindByID(ctx, session.UserID)
	if err != nil {
		return TokenPair{}, httpx.ErrUnauthorized
	}

	newRefresh, newHash, err := generateRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}

	if _, err := s.repo.RotateSession(ctx, session.ID, user.ID, newHash,
		client.UserAgent, hashToken(client.IP), time.Now().Add(s.refreshTTL)); err != nil {
		return TokenPair{}, err
	}

	access, expiresAt, err := s.tokens.Issue(user.ID, user.Email, authz.Role(user.Role))
	if err != nil {
		return TokenPair{}, err
	}

	return TokenPair{
		AccessToken: access, AccessExpiresAt: expiresAt,
		RefreshToken: newRefresh, User: toPublic(user),
	}, nil
}

func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if strings.TrimSpace(refreshToken) == "" {
		return nil // ไม่มี token ก็ถือว่าออกจากระบบแล้ว
	}
	return s.repo.RevokeSession(ctx, hashToken(refreshToken))
}

func (s *Service) LogoutAll(ctx context.Context, userID string) error {
	return s.repo.RevokeAllSessions(ctx, userID)
}

func (s *Service) Me(ctx context.Context, userID string) (PublicUser, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return PublicUser{}, err
	}
	return toPublic(user), nil
}

// ─────────────────────── Helpers ───────────────────────

func (s *Service) issuePair(ctx context.Context, user User, client ClientInfo) (TokenPair, error) {
	refresh, refreshHash, err := generateRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}

	if _, err := s.repo.CreateSession(ctx, user.ID, refreshHash,
		client.UserAgent, hashToken(client.IP), time.Now().Add(s.refreshTTL)); err != nil {
		return TokenPair{}, err
	}

	access, expiresAt, err := s.tokens.Issue(user.ID, user.Email, authz.Role(user.Role))
	if err != nil {
		return TokenPair{}, err
	}

	return TokenPair{
		AccessToken: access, AccessExpiresAt: expiresAt,
		RefreshToken: refresh, User: toPublic(user),
	}, nil
}

// generateRefreshToken คืน (token ดิบสำหรับส่งให้ client, hash สำหรับเก็บใน DB)
func generateRefreshToken() (token, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("สุ่ม refresh token ไม่สำเร็จ: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(buf)
	return token, hashToken(token), nil
}

// hashToken ใช้ SHA-256 ไม่ใช่ bcrypt เพราะ token สุ่มมาแล้ว 256 บิต
// ไม่มีอะไรให้ brute force และต้องหาใน DB ด้วยค่า hash ตรงๆ
func hashToken(v string) string {
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

func validateCredentials(email, password string) error {
	if _, err := mail.ParseAddress(email); err != nil {
		return fmt.Errorf("%w: รูปแบบอีเมลไม่ถูกต้อง", httpx.ErrBadRequest)
	}
	// bcrypt ตัดที่ 72 ไบต์ ถ้ายาวกว่านั้นส่วนเกินจะถูกละเลยเงียบๆ จึงปฏิเสธไปเลย
	if len(password) > 72 {
		return fmt.Errorf("%w: รหัสผ่านยาวเกิน 72 ตัวอักษร", httpx.ErrBadRequest)
	}
	if len([]rune(password)) < 8 {
		return fmt.Errorf("%w: รหัสผ่านต้องยาวอย่างน้อย 8 ตัวอักษร", httpx.ErrBadRequest)
	}
	return nil
}
