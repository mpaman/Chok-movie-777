package billing

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Handler struct {
	svc    *Service
	tokens *authz.Manager
	// กันกดจ่ายรัวๆ (แต่ละครั้งสร้าง charge จริงที่ Omise)
	checkoutLimiter *httpx.RateLimiter
}

func NewHandler(svc *Service, tokens *authz.Manager) *Handler {
	return &Handler{svc: svc, tokens: tokens, checkoutLimiter: httpx.NewRateLimiter(5, 5*60)}
}

func (h *Handler) Register(mux *http.ServeMux) {
	auth := h.tokens.Required
	mux.HandleFunc("GET /v1/billing/config", h.config)
	mux.HandleFunc("GET /v1/billing/plans", h.plans)
	mux.Handle("POST /v1/billing/checkout", auth(http.HandlerFunc(h.checkout)))
	mux.Handle("GET /v1/billing/payments/{id}", auth(http.HandlerFunc(h.payment)))
	mux.Handle("GET /v1/me/billing", auth(http.HandlerFunc(h.me)))
	// webhook ไม่มี JWT — ความปลอดภัยมาจากลายเซ็น + ดึง charge จาก Omise เองทุกครั้ง
	mux.HandleFunc("POST /v1/billing/webhooks/omise", h.webhook)
}

func (h *Handler) config(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, h.svc.PublicConfig())
}

func (h *Handler) plans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.svc.Plans(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, plans)
}

func (h *Handler) checkout(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !h.checkoutLimiter.Allow(userID) {
		httpx.JSON(w, http.StatusTooManyRequests, httpx.Envelope{
			Error: &httpx.ErrorBody{Code: "RATE_LIMITED", Message: "ทำรายการถี่เกินไป รอสักครู่แล้วลองใหม่"},
		})
		return
	}
	var req struct {
		PlanCode  string `json:"planCode"`
		Method    string `json:"method"`
		CardToken string `json:"cardToken"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpx.Fail(w, httpx.ErrBadRequest)
		return
	}
	res, err := h.svc.Checkout(r.Context(), userID, req.PlanCode, req.Method, req.CardToken)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: res})
}

func (h *Handler) payment(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	p, err := h.svc.Payment(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, p)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out, err := h.svc.Me(r.Context(), userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, out)
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		httpx.Fail(w, httpx.ErrBadRequest)
		return
	}
	err = h.svc.HandleOmiseWebhook(r.Context(), body,
		r.Header.Get("Omise-Signature"), r.Header.Get("Omise-Signature-Timestamp"))
	switch {
	case errors.Is(err, ErrBadSignature):
		httpx.Fail(w, httpx.ErrUnauthorized)
	case errors.Is(err, httpx.ErrBadRequest):
		httpx.Fail(w, err)
	case err != nil:
		// 500 → Omise ส่งซ้ำภายหลัง (event ถูกบันทึกแล้ว แต่ processed_at มี error ให้ตรวจ)
		slog.Error("ประมวลผล webhook ไม่สำเร็จ", "err", err)
		httpx.Fail(w, err)
	default:
		httpx.OK(w, map[string]bool{"received": true})
	}
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }
