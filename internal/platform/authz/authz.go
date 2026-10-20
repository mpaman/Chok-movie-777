// Package authz จัดการ access token (JWT) และ middleware ตรวจสิทธิ์
//
// โมเดลที่ใช้: access token อายุสั้น + refresh token อายุยาว
//   - access token  = JWT เซ็นด้วย HMAC เก็บใน memory ฝั่ง BFF ตรวจได้โดยไม่แตะ DB
//   - refresh token = สุ่มมั่ว เก็บ "hash" ในตาราง sessions จึงเพิกถอนได้ทันที
//
// เหตุผลที่ไม่เก็บ session ทั้งหมดใน DB: ทุก request จะต้อง query DB หนึ่งครั้ง
// เหตุผลที่ไม่ใช้ JWT อย่างเดียว: logout แล้วเพิกถอนไม่ได้ ต้องรอหมดอายุ
package authz

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Role string

const (
	RoleUser  Role = "USER"
	RoleMod   Role = "MOD"
	RoleAdmin Role = "ADMIN"
)

// Identity คือข้อมูลผู้ใช้ที่ถอดจาก token — ไม่ใช่ข้อมูลจาก DB
type Identity struct {
	UserID string
	Email  string
	Role   Role
}

type ctxKey struct{}

// Claims คือเนื้อใน JWT — ใส่เท่าที่จำเป็น เพราะใครก็ decode อ่านได้ (แค่ปลอมไม่ได้)
type Claims struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	jwt.RegisteredClaims
}

type Manager struct {
	secret []byte
	ttl    time.Duration
	issuer string
}

func NewManager(secret []byte, ttl time.Duration) *Manager {
	return &Manager{secret: secret, ttl: ttl, issuer: "aniwaku"}
}

func (m *Manager) TTL() time.Duration { return m.ttl }

// Issue สร้าง access token ให้ผู้ใช้หนึ่งคน
func (m *Manager) Issue(userID, email string, role Role) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(m.ttl)

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Email: email,
		Role:  string(role),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    m.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			NotBefore: jwt.NewNumericDate(now),
		},
	})

	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("เซ็น token ไม่สำเร็จ: %w", err)
	}
	return signed, expiresAt, nil
}

// Parse ตรวจลายเซ็นและวันหมดอายุ แล้วคืนตัวตนที่อยู่ใน token
func (m *Manager) Parse(tokenString string) (Identity, error) {
	claims := &Claims{}

	// ระบุ method ที่ยอมรับให้ชัด — ถ้าไม่ระบุจะเปิดช่อง "alg: none" attack
	_, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("signing method ไม่ถูกต้อง: %v", t.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithIssuer(m.issuer), jwt.WithValidMethods([]string{"HS256"}))

	if err != nil {
		return Identity{}, httpx.ErrUnauthorized
	}
	if claims.Subject == "" {
		return Identity{}, httpx.ErrUnauthorized
	}

	return Identity{
		UserID: claims.Subject,
		Email:  claims.Email,
		Role:   Role(claims.Role),
	}, nil
}

// ─────────────────────── Middleware ───────────────────────

// Required บล็อก request ที่ไม่มี token ที่ใช้ได้
func (m *Manager) Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := m.identityFrom(r)
		if err != nil {
			httpx.Fail(w, httpx.ErrUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, identity)))
	})
}

// Optional ใส่ตัวตนให้ถ้ามี token ที่ใช้ได้ แต่ไม่บล็อกถ้าไม่มี
// ใช้กับหน้าที่แสดงผลต่างกันระหว่างคนล็อกอินกับไม่ล็อกอิน
func (m *Manager) Optional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if identity, err := m.identityFrom(r); err == nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, identity))
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRole ใช้กับ endpoint ของ admin/mod
func (m *Manager) RequireRole(role Role) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return m.Required(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, ok := FromContext(r.Context())
			if !ok || !identity.hasAtLeast(role) {
				httpx.Fail(w, httpx.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}

func (m *Manager) identityFrom(r *http.Request) (Identity, error) {
	header := r.Header.Get("Authorization")
	token, found := strings.CutPrefix(header, "Bearer ")
	if !found || strings.TrimSpace(token) == "" {
		return Identity{}, httpx.ErrUnauthorized
	}
	return m.Parse(strings.TrimSpace(token))
}

// FromContext ดึงตัวตนที่ middleware ใส่ไว้ — handler ใช้ตัวนี้
func FromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(ctxKey{}).(Identity)
	return identity, ok
}

// MustUserID ใช้ใน handler ที่ผ่าน Required มาแล้วเท่านั้น
func MustUserID(ctx context.Context) (string, error) {
	identity, ok := FromContext(ctx)
	if !ok {
		return "", httpx.ErrUnauthorized
	}
	return identity.UserID, nil
}

// HasAtLeast ให้ handler เช็คสิทธิ์ระดับ role เอง (เช่น เจ้าของ "หรือ" MOD ลบคอมเมนต์ได้)
func (i Identity) HasAtLeast(required Role) bool { return i.hasAtLeast(required) }

func (i Identity) hasAtLeast(required Role) bool {
	rank := map[Role]int{RoleUser: 1, RoleMod: 2, RoleAdmin: 3}
	return rank[i.Role] >= rank[required]
}
