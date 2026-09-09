package authz

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

var testSecret = []byte("test-secret-that-is-long-enough!")

func TestIssueAndParse(t *testing.T) {
	m := NewManager(testSecret, 15*time.Minute)

	token, expiresAt, err := m.Issue("user-1", "a@example.com", RoleUser)
	if err != nil {
		t.Fatalf("ออก token ไม่สำเร็จ: %v", err)
	}
	if time.Until(expiresAt) > 15*time.Minute+time.Second {
		t.Errorf("อายุ token ยาวเกินที่ตั้งไว้: %v", expiresAt)
	}

	identity, err := m.Parse(token)
	if err != nil {
		t.Fatalf("token ที่เพิ่งออกต้อง parse ผ่าน: %v", err)
	}
	if identity.UserID != "user-1" || identity.Email != "a@example.com" || identity.Role != RoleUser {
		t.Errorf("ข้อมูลใน token ไม่ตรง: %+v", identity)
	}
}

func TestParseRejectsWrongSecret(t *testing.T) {
	issuer := NewManager(testSecret, time.Minute)
	token, _, _ := issuer.Issue("user-1", "a@example.com", RoleUser)

	attacker := NewManager([]byte("another-secret-also-long-enough!"), time.Minute)
	if _, err := attacker.Parse(token); err == nil {
		t.Fatal("token ที่เซ็นด้วย secret อื่นต้องใช้ไม่ได้")
	}
}

func TestParseRejectsExpired(t *testing.T) {
	m := NewManager(testSecret, -time.Minute) // ออกมาแล้วหมดอายุทันที
	token, _, _ := m.Issue("user-1", "a@example.com", RoleUser)

	if _, err := m.Parse(token); err == nil {
		t.Fatal("token ที่หมดอายุแล้วต้องใช้ไม่ได้")
	}
}

// alg=none คือช่องโหว่คลาสสิกของ JWT — ถ้าหลุดเข้ามาได้ ใครก็ปลอมเป็น admin ได้
func TestParseRejectsAlgNone(t *testing.T) {
	m := NewManager(testSecret, time.Minute)

	unsigned := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		Email: "attacker@example.com",
		Role:  string(RoleAdmin),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "attacker",
			Issuer:    "aniwaku",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	token, err := unsigned.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("สร้าง token ทดสอบไม่สำเร็จ: %v", err)
	}

	if _, err := m.Parse(token); err == nil {
		t.Fatal("token ที่ใช้ alg=none ต้องถูกปฏิเสธ")
	}
}

func TestParseRejectsWrongIssuer(t *testing.T) {
	m := NewManager(testSecret, time.Minute)

	foreign := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			Issuer:    "someone-else",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	token, _ := foreign.SignedString(testSecret)

	if _, err := m.Parse(token); err == nil {
		t.Fatal("token จาก issuer อื่นต้องใช้ไม่ได้")
	}
}

func TestParseReturnsUnauthorized(t *testing.T) {
	m := NewManager(testSecret, time.Minute)
	_, err := m.Parse("ไม่ใช่ token")
	if !errors.Is(err, httpx.ErrUnauthorized) {
		t.Fatalf("ต้องคืน ErrUnauthorized เพื่อให้ handler ตอบ 401 ได้ถูก ได้: %v", err)
	}
}

func TestRequiredMiddleware(t *testing.T) {
	m := NewManager(testSecret, time.Minute)
	token, _, _ := m.Issue("user-1", "a@example.com", RoleUser)

	var seenUserID string
	handler := m.Required(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := MustUserID(r.Context())
		seenUserID = id
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{"มี token ถูกต้อง", "Bearer " + token, http.StatusOK},
		{"ไม่มี header", "", http.StatusUnauthorized},
		{"ไม่มีคำว่า Bearer", token, http.StatusUnauthorized},
		{"Bearer แต่ว่างเปล่า", "Bearer ", http.StatusUnauthorized},
		{"token มั่ว", "Bearer abc.def.ghi", http.StatusUnauthorized},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d ต้องการ %d", rec.Code, tc.wantStatus)
			}
		})
	}

	if seenUserID != "user-1" {
		t.Errorf("handler ต้องอ่าน user id ได้จาก context ได้ %q", seenUserID)
	}
}

func TestOptionalMiddlewareAllowsAnonymous(t *testing.T) {
	m := NewManager(testSecret, time.Minute)

	var hadIdentity bool
	handler := m.Optional(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hadIdentity = FromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/v1/series", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Optional ต้องไม่บล็อกคนที่ยังไม่ล็อกอิน ได้ status %d", rec.Code)
	}
	if hadIdentity {
		t.Error("ไม่มี token แต่กลับมี identity ใน context")
	}
}

func TestRequireRole(t *testing.T) {
	m := NewManager(testSecret, time.Minute)
	userToken, _, _ := m.Issue("u1", "u@example.com", RoleUser)
	adminToken, _, _ := m.Issue("a1", "a@example.com", RoleAdmin)

	handler := m.RequireRole(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{"USER เข้าหน้า admin ไม่ได้", userToken, http.StatusForbidden},
		{"ADMIN เข้าได้", adminToken, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/admin", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d ต้องการ %d", rec.Code, tc.want)
			}
		})
	}
}
