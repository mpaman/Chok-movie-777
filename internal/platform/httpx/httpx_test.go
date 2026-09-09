package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFailMapsErrorsToStatus(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"not found", ErrNotFound, http.StatusNotFound, "NOT_FOUND"},
		{"unauthorized", ErrUnauthorized, http.StatusUnauthorized, "UNAUTHORIZED"},
		{"forbidden", ErrForbidden, http.StatusForbidden, "FORBIDDEN"},
		{"bad request", ErrBadRequest, http.StatusBadRequest, "BAD_REQUEST"},
		{"conflict", ErrConflict, http.StatusConflict, "CONFLICT"},
		{"error ที่ไม่รู้จัก", fmt.Errorf("บางอย่างพัง"), http.StatusInternalServerError, "INTERNAL"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Fail(rec, tc.err)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d ต้องการ %d", rec.Code, tc.wantStatus)
			}

			var body Envelope
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("response ไม่ใช่ JSON ที่อ่านได้: %v", err)
			}
			if body.Error == nil || body.Error.Code != tc.wantCode {
				t.Errorf("error code = %+v ต้องการ %s", body.Error, tc.wantCode)
			}
			if body.Data != nil {
				t.Error("ตอน error ต้องไม่มี data")
			}
		})
	}
}

// error ภายในต้องไม่หลุดออกไปให้ผู้ใช้เห็น
func TestFailHidesInternalErrorDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	Fail(rec, fmt.Errorf("connection to 10.0.0.5:5432 failed: password=hunter2"))

	if body := rec.Body.String(); strings.Contains(body, "hunter2") || strings.Contains(body, "10.0.0.5") {
		t.Errorf("รายละเอียดภายในหลุดออกไปใน response: %s", body)
	}
}

// error ที่ wrap ข้อความไว้ ต้องส่งข้อความนั้นถึงผู้ใช้ (เช่น "รหัสผ่านสั้นเกินไป")
func TestFailPassesThroughUserMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	Fail(rec, fmt.Errorf("%w: รหัสผ่านต้องยาวอย่างน้อย 8 ตัวอักษร", ErrBadRequest))

	var body Envelope
	_ = json.NewDecoder(rec.Body).Decode(&body)

	if body.Error == nil || body.Error.Message != "รหัสผ่านต้องยาวอย่างน้อย 8 ตัวอักษร" {
		t.Errorf("ข้อความที่ service เขียนไว้ต้องถึงผู้ใช้ ได้: %+v", body.Error)
	}
}

func TestOKListIncludesMeta(t *testing.T) {
	rec := httptest.NewRecorder()
	OKList(rec, []string{"a", "b"}, Meta{Page: 2, Limit: 10, Total: 25, HasMore: true})

	var body Envelope
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode ไม่ผ่าน: %v", err)
	}
	if body.Meta == nil || body.Meta.Total != 25 || !body.Meta.HasMore {
		t.Errorf("meta ไม่ถูกต้อง: %+v", body.Meta)
	}
}

func TestChainAppliesMiddlewareInOrder(t *testing.T) {
	var order []string

	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}

	final := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	})

	Chain(final, mw("first"), mw("second")).ServeHTTP(
		httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	want := []string{"first", "second", "handler"}
	for i := range want {
		if i >= len(order) || order[i] != want[i] {
			t.Fatalf("ลำดับ middleware = %v ต้องการ %v (ตัวแรกในลิสต์ต้องอยู่นอกสุด)", order, want)
		}
	}
}

func TestRecoverCatchesPanic(t *testing.T) {
	handler := Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("บางอย่างพังกลางทาง")
	}))

	rec := httptest.NewRecorder()
	// ถ้า Recover ไม่ทำงาน เทสต์นี้จะ panic ทั้ง process
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d ต้องการ 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "บางอย่างพังกลางทาง") {
		t.Error("ข้อความ panic ต้องไม่หลุดออกไปให้ผู้ใช้เห็น")
	}
}

func TestCORSOnlyAllowsListedOrigins(t *testing.T) {
	handler := CORS([]string{"https://aniwaku.com"})(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	for _, tc := range []struct{ origin, want string }{
		{"https://aniwaku.com", "https://aniwaku.com"},
		{"https://evil.example.com", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
			t.Errorf("origin %q → allow-origin %q ต้องการ %q", tc.origin, got, tc.want)
		}
	}
}
