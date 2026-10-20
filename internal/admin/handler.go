// Package admin ให้ผู้ดูแลนำเข้าวิดีโอผ่านเว็บ (upload → drop → ingest แบบ async)
//
// ทุก endpoint ถูกกั้นด้วย RequireRole(ADMIN) — ตัว middleware ตรวจ JWT + role
// การ transcode ใช้เวลานาน จึงทำใน goroutine แล้วให้ client poll สถานะที่ /v1/admin/jobs/{id}
package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpaman/aniwaku-backend/internal/ingest"
	"github.com/mpaman/aniwaku-backend/internal/platform/authz"
	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

type JobState string

const (
	StateProcessing JobState = "processing"
	StateReady      JobState = "ready"
	StateFailed     JobState = "failed"
)

type Job struct {
	ID            string    `json:"id"`
	State         JobState  `json:"state"`
	Message       string    `json:"message,omitempty"`
	SeriesSlug    string    `json:"seriesSlug"`
	EpisodeNumber float64   `json:"episodeNumber"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type Handler struct {
	ingest  *ingest.Service
	dropDir string
	tokens  *authz.Manager
	db      *pgxpool.Pool
	cdnBase string

	mu   sync.Mutex
	jobs map[string]*Job
}

func NewHandler(ing *ingest.Service, dropDir string, tokens *authz.Manager, db *pgxpool.Pool, cdnBase string) *Handler {
	return &Handler{
		ingest: ing, dropDir: dropDir, tokens: tokens, db: db,
		cdnBase: strings.TrimRight(cdnBase, "/"), jobs: map[string]*Job{},
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	admin := h.tokens.RequireRole(authz.RoleAdmin)
	mux.Handle("POST /v1/admin/ingest", admin(http.HandlerFunc(h.createIngest)))
	mux.Handle("GET /v1/admin/jobs", admin(http.HandlerFunc(h.listJobs)))
	mux.Handle("GET /v1/admin/jobs/{id}", admin(http.HandlerFunc(h.getJob)))

	// จัดการเรื่อง (series)
	mux.Handle("GET /v1/admin/series", admin(http.HandlerFunc(h.listSeries)))
	mux.Handle("POST /v1/admin/series", admin(http.HandlerFunc(h.createSeries)))
	mux.Handle("GET /v1/admin/series/{slug}", admin(http.HandlerFunc(h.getSeriesDetail)))
	mux.Handle("PATCH /v1/admin/series/{slug}", admin(http.HandlerFunc(h.updateSeries)))
	mux.Handle("DELETE /v1/admin/series/{slug}", admin(http.HandlerFunc(h.deleteSeries)))

	// จัดการตอน (episode)
	mux.Handle("POST /v1/admin/series/{slug}/episodes", admin(http.HandlerFunc(h.createEpisode)))
	mux.Handle("PATCH /v1/admin/episodes/{id}", admin(http.HandlerFunc(h.updateEpisode)))
	mux.Handle("DELETE /v1/admin/episodes/{id}", admin(http.HandlerFunc(h.deleteEpisode)))

	// ผู้ใช้ + สิทธิ์ + ภาพปกตอน GDRIVE
	h.registerUsers(mux)
}

// url ประกอบ object key เป็น URL เต็ม (เหมือน catalog.url) — http(s) ส่งผ่าน, ว่าง=คืน ""
func (h *Handler) url(key string) string {
	if key == "" {
		return ""
	}
	if strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		return key
	}
	if h.cdnBase == "" {
		return key
	}
	return h.cdnBase + "/" + strings.TrimLeft(key, "/")
}

var subtitleLabels = map[string]string{"th": "ไทย", "ja": "日本語", "en": "English"}

// createIngest รับ multipart: field seriesSlug/seasonNumber/episodeNumber/kind/audioLang
// + file "video" + file "sub_<locale>" (เช่น sub_th) — stream ลงดิสก์ ไม่โหลดทั้งก้อนเข้า RAM
func (h *Handler) createIngest(w http.ResponseWriter, r *http.Request) {
	// อัปวิดีโอใหญ่ (หลายร้อย MB) กินเวลาเกิน ReadTimeout/WriteTimeout ปกติของ server
	// → ขยาย deadline เฉพาะ request นี้ (ไม่กระทบ endpoint อื่น)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{}) // อ่าน body ไม่จำกัดเวลา
	_ = rc.SetWriteDeadline(time.Now().Add(30 * time.Minute))

	reader, err := r.MultipartReader()
	if err != nil {
		httpx.Fail(w, fmt.Errorf("%w: ต้องส่งเป็น multipart/form-data", httpx.ErrBadRequest))
		return
	}

	// สร้างโฟลเดอร์ job ด้วยชื่อ timestamp ก่อน (ไม่ขึ้นกับ field ที่ยังไม่ได้อ่าน)
	jobName := fmt.Sprintf("upload-%d", time.Now().UnixNano())
	jobDir := filepath.Join(h.dropDir, "inbox", jobName)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		httpx.Fail(w, err)
		return
	}

	fields := map[string]string{}
	var sourceRel, checksum string
	subs := []ingest.Subtitle{}

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			cleanup(jobDir)
			httpx.Fail(w, fmt.Errorf("%w: อ่าน multipart ไม่ได้: %v", httpx.ErrBadRequest, err))
			return
		}

		switch {
		case part.FormName() == "video":
			ext := strings.ToLower(filepath.Ext(part.FileName()))
			if ext == "" {
				ext = ".mp4"
			}
			sourceRel = "raw/source" + ext
			hasher := sha256.New()
			if _, err := streamToFile(part, filepath.Join(jobDir, sourceRel), hasher); err != nil {
				cleanup(jobDir)
				httpx.Fail(w, fmt.Errorf("บันทึกวิดีโอไม่สำเร็จ: %w", err))
				return
			}
			checksum = hex.EncodeToString(hasher.Sum(nil))

		case strings.HasPrefix(part.FormName(), "sub_"):
			locale := strings.TrimPrefix(part.FormName(), "sub_")
			rel := fmt.Sprintf("subs/%s.vtt", locale)
			if _, err := streamToFile(part, filepath.Join(jobDir, rel), nil); err != nil {
				cleanup(jobDir)
				httpx.Fail(w, fmt.Errorf("บันทึกซับ %s ไม่สำเร็จ: %w", locale, err))
				return
			}
			label := subtitleLabels[locale]
			if label == "" {
				label = strings.ToUpper(locale)
			}
			subs = append(subs, ingest.Subtitle{
				Locale: locale, Label: label, File: rel, Format: "vtt",
				IsDefault: locale == "th",
			})

		default:
			val, _ := io.ReadAll(io.LimitReader(part, 1<<20)) // field ปกติสั้น จำกัด 1MB กันปั่น
			fields[part.FormName()] = strings.TrimSpace(string(val))
		}
		_ = part.Close()
	}

	manifest, err := h.buildManifest(fields, sourceRel, checksum, subs)
	if err != nil {
		cleanup(jobDir)
		httpx.Fail(w, err)
		return
	}
	if len(subs) > 0 && !hasDefault(subs) {
		subs[0].IsDefault = true
		manifest.Assets[0].Subtitles = subs
	}

	// สร้าง episode (และ season) ถ้ายังไม่มี — ให้ upload ตอนใหม่/เรื่องใหม่ได้เลย
	if err := h.ensureEpisode(r.Context(), manifest.Target); err != nil {
		cleanup(jobDir)
		httpx.Fail(w, err)
		return
	}

	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(jobDir, "manifest.json"), raw, 0o644); err != nil {
		cleanup(jobDir)
		httpx.Fail(w, err)
		return
	}
	// ธง .ready เขียนท้ายสุด — ให้ ingest หยิบเฉพาะที่พร้อม
	_ = os.WriteFile(filepath.Join(jobDir, ".ready"), nil, 0o644)

	job := &Job{
		ID: jobName, State: StateProcessing,
		SeriesSlug: manifest.Target.SeriesSlug, EpisodeNumber: manifest.Target.EpisodeNumber,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	h.mu.Lock()
	h.jobs[jobName] = job
	h.mu.Unlock()

	// transcode ยาว — ทำเบื้องหลัง ใช้ context แยกจาก request (request จบก่อน)
	go h.runJob(jobDir, jobName)

	httpx.JSON(w, http.StatusAccepted, httpx.Envelope{Data: job})
}

func (h *Handler) runJob(jobDir, jobName string) {
	err := h.ingest.ProcessJobDir(context.Background(), jobDir, jobName)
	h.mu.Lock()
	defer h.mu.Unlock()
	job := h.jobs[jobName]
	if job == nil {
		return
	}
	job.UpdatedAt = time.Now()
	if err != nil {
		job.State = StateFailed
		job.Message = err.Error()
		slog.Error("admin ingest ล้มเหลว", "job", jobName, "err", err)
		return
	}
	job.State = StateReady
}

func (h *Handler) buildManifest(f map[string]string, sourceRel, checksum string, subs []ingest.Subtitle) (ingest.Manifest, error) {
	var m ingest.Manifest
	if f["seriesSlug"] == "" {
		return m, fmt.Errorf("%w: ต้องระบุ seriesSlug", httpx.ErrBadRequest)
	}
	epNum, err := strconv.ParseFloat(f["episodeNumber"], 64)
	if err != nil {
		return m, fmt.Errorf("%w: episodeNumber ต้องเป็นตัวเลข", httpx.ErrBadRequest)
	}
	if sourceRel == "" || checksum == "" {
		return m, fmt.Errorf("%w: ต้องแนบไฟล์วิดีโอ (field 'video')", httpx.ErrBadRequest)
	}
	kind := f["kind"]
	if kind == "" {
		kind = "SUB"
	}
	audioLang := f["audioLang"]
	if audioLang == "" {
		audioLang = "ja"
	}

	var season *int
	if s := f["seasonNumber"]; s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			season = &n
		}
	}

	m = ingest.Manifest{
		SchemaVersion: 1,
		Target:        ingest.Target{SeriesSlug: f["seriesSlug"], SeasonNumber: season, EpisodeNumber: epNum},
		Source:        ingest.Source{File: sourceRel, ChecksumSha256: checksum, AudioLang: audioLang},
		Assets:        []ingest.Asset{{Kind: kind, Subtitles: subs}},
	}
	return m, nil
}

func (h *Handler) listJobs(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Job, 0, len(h.jobs))
	for _, j := range h.jobs {
		out = append(out, j)
	}
	httpx.OK(w, out)
}

func (h *Handler) getJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.mu.Lock()
	job, ok := h.jobs[id]
	h.mu.Unlock()
	if !ok {
		httpx.Fail(w, httpx.ErrNotFound)
		return
	}
	httpx.OK(w, job)
}

// streamToFile คัดลอก part ลงไฟล์ทีละ chunk (ไม่โหลดทั้งไฟล์เข้า RAM)
// ถ้าส่ง hash มาด้วยจะคำนวณ checksum ไปพร้อมกัน
func streamToFile(r io.Reader, path string, hash io.Writer) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var dst io.Writer = f
	if hash != nil {
		dst = io.MultiWriter(f, hash)
	}
	return io.Copy(dst, r)
}

func hasDefault(subs []ingest.Subtitle) bool {
	for _, s := range subs {
		if s.IsDefault {
			return true
		}
	}
	return false
}

func cleanup(jobDir string) { _ = os.RemoveAll(jobDir) }
