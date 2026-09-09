package catalog

import (
	"net/http"
	"strconv"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register ผูก route เข้ากับ ServeMux
// pattern แบบ "GET /path/{slug}" ใช้ได้ตั้งแต่ Go 1.22 — ไม่ต้องใช้ router library
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/series", h.list)
	mux.HandleFunc("GET /v1/series/{slug}", h.getBySlug)
	mux.HandleFunc("GET /v1/series/{slug}/episodes", h.listEpisodes)
	mux.HandleFunc("GET /v1/search", h.search)
	mux.HandleFunc("GET /v1/genres", h.listGenres)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params := ListParams{
		Sort:  q.Get("sort"),
		Genre: q.Get("genre"),
		Year:  atoiOr(q.Get("year"), 0),
		Page:  atoiOr(q.Get("page"), 1),
		Limit: atoiOr(q.Get("limit"), 24),
	}

	items, total, err := h.svc.List(r.Context(), params)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	params.Normalize()
	// หน้า catalog เปลี่ยนไม่บ่อย — ให้ CDN cache 60 วิ และ serve ของเก่าได้ระหว่าง revalidate
	w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	httpx.OKList(w, items, httpx.Meta{
		Page:    params.Page,
		Limit:   params.Limit,
		Total:   total,
		HasMore: params.Offset()+len(items) < total,
	})
}

func (h *Handler) getBySlug(w http.ResponseWriter, r *http.Request) {
	item, err := h.svc.GetBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300, stale-while-revalidate=600")
	httpx.OK(w, item)
}

func (h *Handler) listEpisodes(w http.ResponseWriter, r *http.Request) {
	eps, err := h.svc.ListEpisodes(r.Context(), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	httpx.OK(w, eps)
}

func (h *Handler) listGenres(w http.ResponseWriter, r *http.Request) {
	genres, err := h.svc.ListGenres(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// แนวเปลี่ยนน้อยมาก — cache ยาวได้
	w.Header().Set("Cache-Control", "public, max-age=3600, stale-while-revalidate=86400")
	httpx.OK(w, genres)
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	items, err := h.svc.Search(r.Context(), q, atoiOr(r.URL.Query().Get("limit"), 8))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// ผลค้นหาเปลี่ยนตามคำค้น — cache สั้นๆ พอกันการกดรัวเท่านั้น
	w.Header().Set("Cache-Control", "public, max-age=30")
	httpx.OK(w, items)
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
