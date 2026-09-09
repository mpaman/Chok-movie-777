package progress

import (
	"encoding/json"
	"net/http"
	"strconv"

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

// Register — ทุก endpoint ในนี้ต้องล็อกอิน จึงห่อด้วย tokens.Required ทั้งหมด
func (h *Handler) Register(mux *http.ServeMux) {
	auth := h.tokens.Required

	mux.Handle("PUT /v1/me/progress", auth(http.HandlerFunc(h.saveProgress)))
	mux.Handle("GET /v1/me/progress/{episodeId}", auth(http.HandlerFunc(h.getProgress)))
	mux.Handle("GET /v1/me/continue-watching", auth(http.HandlerFunc(h.continueWatching)))

	mux.Handle("GET /v1/me/watchlist", auth(http.HandlerFunc(h.listWatchlist)))
	mux.Handle("POST /v1/me/watchlist", auth(http.HandlerFunc(h.addWatchlist)))
	mux.Handle("DELETE /v1/me/watchlist/{slug}", auth(http.HandlerFunc(h.removeWatchlist)))
	mux.Handle("GET /v1/me/watchlist/{slug}", auth(http.HandlerFunc(h.checkWatchlist)))
}

type saveProgressRequest struct {
	EpisodeID   string `json:"episodeId"`
	PositionSec int    `json:"positionSec"`
	DurationSec int    `json:"durationSec"`
}

type addWatchlistRequest struct {
	Slug   string `json:"slug"`
	Status string `json:"status"`
}

func (h *Handler) saveProgress(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	var req saveProgressRequest
	if !decode(w, r, &req) {
		return
	}

	if err := h.svc.SaveProgress(r.Context(), userID, req.EpisodeID, req.PositionSec, req.DurationSec); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]bool{"saved": true})
}

func (h *Handler) getProgress(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	p, err := h.svc.GetProgress(r.Context(), userID, r.PathValue("episodeId"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, p)
}

func (h *Handler) continueWatching(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	items, err := h.svc.ContinueWatching(r.Context(), userID, atoiOr(r.URL.Query().Get("limit"), 12))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, items)
}

func (h *Handler) listWatchlist(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	items, err := h.svc.ListWatchlist(r.Context(), userID, atoiOr(r.URL.Query().Get("limit"), 40))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, items)
}

func (h *Handler) addWatchlist(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	var req addWatchlistRequest
	if !decode(w, r, &req) {
		return
	}

	if err := h.svc.AddToWatchlist(r.Context(), userID, req.Slug, req.Status); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: map[string]bool{"added": true}})
}

func (h *Handler) removeWatchlist(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	if err := h.svc.RemoveFromWatchlist(r.Context(), userID, r.PathValue("slug")); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]bool{"removed": true})
}

func (h *Handler) checkWatchlist(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	inList, err := h.svc.IsInWatchlist(r.Context(), userID, r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, map[string]bool{"inWatchlist": inList})
}

// private กัน CDN/browser cache ข้อมูลส่วนตัวของผู้ใช้
func private(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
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

func atoiOr(s string, fallback int) int {
	if s == "" {
		return fallback
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}
