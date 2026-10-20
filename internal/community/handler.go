package community

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Handler struct {
	svc    *Service
	tokens *authz.Manager
	// กันสแปมคอมเมนต์: 10 ครั้ง / นาที / ผู้ใช้
	commentLimiter *httpx.RateLimiter
}

func NewHandler(svc *Service, tokens *authz.Manager) *Handler {
	return &Handler{svc: svc, tokens: tokens, commentLimiter: httpx.NewRateLimiter(10, 60)}
}

func (h *Handler) Register(mux *http.ServeMux) {
	auth, optional := h.tokens.Required, h.tokens.Optional

	mux.Handle("GET /v1/series/{slug}/rating", optional(http.HandlerFunc(h.getRating)))
	mux.Handle("PUT /v1/series/{slug}/rating", auth(http.HandlerFunc(h.rate)))
	mux.Handle("DELETE /v1/series/{slug}/rating", auth(http.HandlerFunc(h.unrate)))

	mux.HandleFunc("GET /v1/series/{slug}/comments", h.listComments)
	mux.Handle("POST /v1/series/{slug}/comments", auth(http.HandlerFunc(h.addComment)))
	mux.Handle("DELETE /v1/comments/{id}", auth(http.HandlerFunc(h.deleteComment)))

	mod := h.tokens.RequireRole(authz.RoleMod)
	mux.Handle("GET /v1/admin/comments", mod(http.HandlerFunc(h.adminList)))
	mux.Handle("PATCH /v1/admin/comments/{id}", mod(http.HandlerFunc(h.adminModerate)))
}

func (h *Handler) getRating(w http.ResponseWriter, r *http.Request) {
	var userID string
	if id, ok := authz.FromContext(r.Context()); ok {
		userID = id.UserID
	}
	out, err := h.svc.Rating(r.Context(), r.PathValue("slug"), userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OK(w, out)
}

func (h *Handler) rate(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var req struct {
		Score int `json:"score"`
	}
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.Rate(r.Context(), userID, r.PathValue("slug"), req.Score)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, out)
}

func (h *Handler) unrate(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out, err := h.svc.Unrate(r.Context(), userID, r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, out)
}

func (h *Handler) listComments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	episode, err := parseEpisode(q.Get("episode"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	items, meta, err := h.svc.ListComments(r.Context(), ListQuery{
		Slug: r.PathValue("slug"), Episode: episode,
		Page: atoiOr(q.Get("page"), 1), Limit: atoiOr(q.Get("limit"), defaultPageSize),
	})
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OKList(w, items, meta)
}

func (h *Handler) addComment(w http.ResponseWriter, r *http.Request) {
	userID, err := authz.MustUserID(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !h.commentLimiter.Allow(userID) {
		httpx.JSON(w, http.StatusTooManyRequests, httpx.Envelope{
			Error: &httpx.ErrorBody{Code: "RATE_LIMITED", Message: "คอมเมนต์ถี่เกินไป รอสักครู่แล้วลองใหม่"},
		})
		return
	}
	var req struct {
		Body          string   `json:"body"`
		EpisodeNumber *float64 `json:"episodeNumber"`
		ParentID      string   `json:"parentId"`
	}
	if !decode(w, r, &req) {
		return
	}
	c, err := h.svc.AddComment(r.Context(), userID, NewComment{
		Slug: r.PathValue("slug"), Episode: req.EpisodeNumber, ParentID: req.ParentID, Body: req.Body,
	})
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, httpx.Envelope{Data: c})
}

func (h *Handler) deleteComment(w http.ResponseWriter, r *http.Request) {
	id, ok := authz.FromContext(r.Context())
	if !ok {
		httpx.Fail(w, httpx.ErrUnauthorized)
		return
	}
	if err := h.svc.DeleteComment(r.Context(), id.UserID, r.PathValue("id"), id.HasAtLeast(authz.RoleMod)); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]bool{"deleted": true})
}

func (h *Handler) adminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, meta, err := h.svc.ListForModeration(r.Context(), q.Get("status"),
		atoiOr(q.Get("page"), 1), atoiOr(q.Get("limit"), defaultPageSize))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	private(w)
	httpx.OKList(w, items, meta)
}

func (h *Handler) adminModerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := h.svc.Moderate(r.Context(), r.PathValue("id"), req.Status); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.OK(w, map[string]string{"status": req.Status})
}

func parseEpisode(raw string) (*float64, error) {
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%w: episode ต้องเป็นตัวเลข", httpx.ErrBadRequest)
	}
	return &n, nil
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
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
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}
