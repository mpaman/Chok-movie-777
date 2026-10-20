package playback

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

/*
GDriveProxy สตรีม mp4 จาก Google Drive ผ่าน Go โดยไม่เก็บลงดิสก์

ทำไมไม่ให้ <video> ดึง Drive ตรงๆ:
  - ไฟล์ > 100MB Drive จะคั่นหน้า "สแกนไวรัสไม่ได้" (HTML) แทนวิดีโอ
  - ต้องมี signed URL แบบเดียวกับ HLS — ไม่งั้นใครรู้ file id ก็ใช้ proxy เราดูได้

Range ส่งต่อไปตรงๆ (Drive ตอบ 206 ได้โดยไม่ต้องมี API key สำหรับไฟล์ "anyone with link")
→ seek ได้ปกติ เบราว์เซอร์ขอเฉพาะช่วงที่ต้องการ
*/
type GDriveProxy struct {
	signer   *Signer
	client   *http.Client
	upstream string // prefix URL ดาวน์โหลดของ Drive — test สลับเป็น httptest server
}

// Drive file id: ตัวอักษร ตัวเลข - _ เท่านั้น — กันยัด path/query แปลกๆ เข้า URL ปลายทาง
var driveIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,}$`)

const (
	GDriveKeyPrefix = "gdrive/"
	driveDownload   = "https://drive.usercontent.google.com/download?export=download&confirm=t&id="
)

// GDriveDownloadURL คืน URL ดาวน์โหลดตรงของ Drive — ใช้ฝั่ง server เท่านั้น (เช่น ffmpeg ดึงภาพปก)
// ห้ามส่งให้ browser: ข้าม signed URL ไป
func GDriveDownloadURL(fileID string) (string, error) {
	if !driveIDPattern.MatchString(fileID) {
		return "", fmt.Errorf("drive file id ไม่ถูกต้อง: %q", fileID)
	}
	return driveDownload + fileID, nil
}

func NewGDriveProxy(signer *Signer) *GDriveProxy {
	// ไม่ตั้ง Timeout รวม — สตรีมยาวเป็นชั่วโมงได้ · ยกเลิกตาม context ของคำขอแทน
	return &GDriveProxy{signer: signer, client: &http.Client{}, upstream: driveDownload}
}

func (p *GDriveProxy) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/stream/gdrive/{fileId}", p.stream)
}

func (p *GDriveProxy) stream(w http.ResponseWriter, r *http.Request) {
	fileID := r.PathValue("fileId")
	if !driveIDPattern.MatchString(fileID) {
		httpx.Fail(w, fmt.Errorf("%w: file id ไม่ถูกต้อง", httpx.ErrBadRequest))
		return
	}
	q := r.URL.Query()
	if err := p.signer.Verify(GDriveKeyPrefix+fileID, q.Get("exp"), q.Get("sig"), time.Now()); err != nil {
		httpx.Fail(w, fmt.Errorf("%w: %s", httpx.ErrForbidden, err.Error()))
		return
	}

	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, p.upstream+fileID, nil)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		upReq.Header.Set("Range", rng)
	}

	resp, err := p.client.Do(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			return // ผู้ใช้ปิด/seek ไปที่อื่นแล้ว ไม่ต้อง log
		}
		slog.Warn("gdrive: ต่อ Drive ไม่ได้", "fileId", fileID, "err", err)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Drive ตอบ HTML เมื่อโดน quota / ไฟล์ไม่ได้แชร์ — อย่าส่ง HTML ไปให้ <video>
	if resp.StatusCode >= 400 || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		slog.Warn("gdrive: Drive ไม่ส่งวิดีโอ", "fileId", fileID, "status", resp.StatusCode,
			"contentType", resp.Header.Get("Content-Type"))
		http.Error(w, "Drive ไม่ส่งไฟล์ (ติด quota หรือไม่ได้แชร์แบบ anyone with link)", http.StatusBadGateway)
		return
	}

	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	// <video crossOrigin="anonymous"> ต้องมี ACAO — ถ้า CORS middleware ไม่ได้ตั้ง (origin นอกลิสต์ เช่น LAN) ให้เปิดกว้าง
	if w.Header().Get("Access-Control-Allow-Origin") == "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}
	w.Header().Set("Cache-Control", "private, no-store")

	// server ตั้ง WriteTimeout 60s ไว้ทั้งระบบ — สตรีมยาวกว่านั้น ต้องปลด deadline เฉพาะคำขอนี้
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body) // error ตรงนี้ส่วนใหญ่คือผู้ใช้ seek/ปิดแท็บ — ปกติ
}
