package identity

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Handler struct {
	svc    *Service
	tokens *authz.Manager
	// จำกัดจำนวนครั้งที่ยิง login/register จาก IP เดียวกัน
	limiter *httpx.RateLimiter
}

func NewHandler(svc *Service, tokens *authz.Manager) *Handler {
	return &Handler{
		svc:    svc,
		tokens: tokens,
		// 10 ครั้งต่อ 5 นาที — พอสำหรับคนพิมพ์รหัสผิดหลายรอบ แต่กัน brute force ได้
		limiter: httpx.NewRateLimiter(10, 5*60),
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/register", h.register)
	mux.HandleFunc("POST /v1/auth/login", h.login)
	mux.HandleFunc("POST /v1/auth/refresh", h.refresh)
	mux.HandleFunc("POST /v1/auth/logout", h.logout)

	// ต้องมี token ถึงจะเรียกได้
	mux.Handle("GET /v1/me", h.tokens.Required(http.HandlerFunc(h.me)))
	mux.Handle("POST /v1/auth/logout-all", h.tokens.Required(http.HandlerFunc(h.logoutAll)))

	h.registerAccount(mux)
}

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	var req registerRequest
	if !decode(w, r, &req) {
		return
	}

	pair, err := h.svc.Register(r.Context(), req.Email, req.Password, req.DisplayName, clientInfo(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: pair})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	var req loginRequest
	if !decode(w, r, &req) {
		return
	}

	pair, err := h.svc.Login(r.Context(), req.Email, req.Password, clientInfo(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, pair)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if !decode(w, r, &req) {
		return
	}

	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken, clientInfo(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, pair)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if !decode(w, r, &req) {
		return
	}
	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]bool{"success": true})
}

func (h *Handler) logoutAll(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := h.svc.LogoutAll(r.Context(), userID); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]bool{"success": true})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	user, err := h.svc.Me(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// ข้อมูลส่วนตัว — ห้ามให้ CDN หรือ browser cache
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OK(w, user)
}

// ─────────────────────── Helpers ───────────────────────

func (h *Handler) allow(w http.ResponseWriter, r *http.Request) bool {
	if h.limiter.Allow(clientIP(r)) {
		return true
	}
	httpx.JSON(w, http.StatusTooManyRequests, httpx.Envelope{
		Error: &httpx.ErrorBody{Code: "RATE_LIMITED", Message: "ลองใหม่อีกครั้งในอีกสักครู่"},
	})
	return false
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	// จำกัดขนาด body กัน request ที่ส่ง JSON ใหญ่มากมาถล่ม
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1MB
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		httpx.JSON(w, http.StatusBadRequest, httpx.Envelope{
			Error: &httpx.ErrorBody{Code: "BAD_REQUEST", Message: "รูปแบบข้อมูลไม่ถูกต้อง"},
		})
		return false
	}
	return true
}

func clientInfo(r *http.Request) ClientInfo {
	return ClientInfo{
		UserAgent: truncate(r.UserAgent(), 255),
		IP:        clientIP(r),
	}
}

// clientIP อ่านจาก X-Forwarded-For เพราะ production อยู่หลัง Cloudflare/Fly proxy
//
// ⚠️ header นี้ปลอมได้ถ้าไม่มี proxy ที่เชื่อถือได้อยู่ข้างหน้า
// ตอน deploy จริงต้องมั่นใจว่า proxy เขียนทับค่านี้เสมอ
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if ip := strings.TrimSpace(first); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
