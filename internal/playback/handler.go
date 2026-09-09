package playback

import (
	"net/http"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Handler struct {
	svc    *Service
	tokens *authz.Manager
}

func NewHandler(svc *Service, tokens *authz.Manager) *Handler {
	return &Handler{svc: svc, tokens: tokens}
}

func (h *Handler) Register(mux *http.ServeMux) {
	// ต้องล็อกอินเสมอ — การเล่นวิดีโอผูกกับสิทธิ์ของผู้ใช้และตำแหน่งที่ดูค้างไว้
	mux.Handle("POST /v1/playback/{episodeId}/token",
		h.tokens.Required(http.HandlerFunc(h.issueTicket)))
}

func (h *Handler) issueTicket(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	ticket, err := h.svc.Ticket(r.Context(), userID, r.PathValue("episodeId"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	// URL ในนี้มีอายุสั้นและผูกกับผู้ใช้ — ห้าม cache ที่ CDN หรือ browser เด็ดขาด
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OK(w, ticket)
}
