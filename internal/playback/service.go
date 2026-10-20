package playback

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

// Rendition คือความละเอียดหนึ่งชั้นใน ABR ladder
type Rendition struct {
	Height  int `json:"height"`
	Bitrate int `json:"bitrate"`
}

// SubtitleTrack คือแทร็กคำบรรยายที่ player จะโหลด
type SubtitleTrack struct {
	Locale    string `json:"locale"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	IsDefault bool   `json:"isDefault"`
}

// Source คือทางเลือกหนึ่งของการเล่น (ซับ / พากย์ไทย / พากย์อังกฤษ)
type Source struct {
	AssetID       string          `json:"assetId"`
	Kind          string          `json:"kind"`  // SUB | DUB_TH | DUB_EN
	Label         string          `json:"label"` // ข้อความที่แสดงบนปุ่ม
	Type          string          `json:"type"`  // hls | mp4 — player เลือกวิธีเล่นจากค่านี้
	ManifestURL   string          `json:"manifestUrl"`
	DRMLicenseURL string          `json:"drmLicenseUrl,omitempty"`
	DurationSec   int             `json:"durationSec"`
	Renditions    []Rendition     `json:"renditions"`
	Subtitles     []SubtitleTrack `json:"subtitles"`
}

// Ticket คือสิ่งที่ player ได้ไปเพื่อเริ่มเล่น
type Ticket struct {
	EpisodeID     string    `json:"episodeId"`
	Sources       []Source  `json:"sources"`
	ExpiresAt     time.Time `json:"expiresAt"`
	StartPosition int       `json:"startPosition"` // วินาทีที่ควรเล่นต่อ
}

// ProgressReader ให้ playback อ่านตำแหน่งที่ดูค้างไว้ได้
// ประกาศเป็น interface ตรงนี้เพื่อไม่ให้ playback ผูกกับแพ็กเกจ progress โดยตรง
type ProgressReader interface {
	PositionOf(ctx context.Context, userID, episodeID string) (int, error)
}

type Service struct {
	repo     *Repo
	signer   *Signer
	// เซ็น URL ของ proxy /v1/stream (GDRIVE) — base คนละตัวกับ CDN แต่ secret เดียวกัน
	streamSigner *Signer
	progress ProgressReader
	// feature ที่ต้องมีถึงจะดูได้ — ว่าง = เปิดให้ทุกคนที่ล็อกอิน
	requiredFeature string
}

func NewService(repo *Repo, signer *Signer, progress ProgressReader, requiredFeature string) *Service {
	return &Service{repo: repo, signer: signer, progress: progress, requiredFeature: requiredFeature}
}

// WithStreamSigner เปิดการเล่น asset provider=GDRIVE ผ่าน Go proxy
func (s *Service) WithStreamSigner(signer *Signer) *Service {
	s.streamSigner = signer
	return s
}

var kindLabel = map[string]string{
	"SUB":    "ซับไทย",
	"DUB_TH": "พากย์ไทย",
	"DUB_EN": "พากย์อังกฤษ",
}

/*
Ticket ออกใบอนุญาตเล่นให้ผู้ใช้หนึ่งคนกับตอนหนึ่งตอน

ลำดับการตรวจ (เรียงจากถูกไปแพง):
 1. ตอนนี้มีจริงและเผยแพร่แล้วหรือเปล่า
 2. ผู้ใช้มีสิทธิ์ดูไหม (ถ้าตั้ง requiredFeature ไว้)
 3. มีไฟล์ที่ transcode เสร็จแล้วไหม
 4. ค่อยเซ็น URL

ไม่รวมขั้นตอนไหนเข้าด้วยกัน เพราะแต่ละขั้นตอบผู้ใช้คนละข้อความ
*/
func (s *Service) Ticket(ctx context.Context, userID, episodeID string) (Ticket, error) {
	if strings.TrimSpace(episodeID) == "" {
		return Ticket{}, fmt.Errorf("%w: ต้องระบุ episodeId", httpx.ErrBadRequest)
	}

	if _, err := s.repo.FindPublishedEpisode(ctx, episodeID); err != nil {
		return Ticket{}, err
	}

	if s.requiredFeature != "" {
		ok, err := s.repo.HasEntitlement(ctx, userID, s.requiredFeature)
		if err != nil {
			return Ticket{}, err
		}
		if !ok {
			return Ticket{}, fmt.Errorf("%w: ต้องสมัครสมาชิกก่อนจึงจะดูได้", httpx.ErrForbidden)
		}
	}

	assets, err := s.repo.ListReady(ctx, episodeID)
	if err != nil {
		return Ticket{}, err
	}
	if len(assets) == 0 {
		// แยกจาก 404 ของ "ไม่มีตอนนี้" — ตอนมีอยู่จริงแต่ไฟล์ยังไม่พร้อม
		return Ticket{}, fmt.Errorf("%w: ตอนนี้ยังไม่มีไฟล์วิดีโอพร้อมเล่น", httpx.ErrNotFound)
	}

	now := time.Now()
	expiresAt := now.Add(s.signer.TTL())
	sources := make([]Source, 0, len(assets))

	for _, a := range assets {
		manifestURL, exp := s.resolve(a.ManifestKey, now)
		srcType := "hls"
		if a.Provider == "GDRIVE" {
			if s.streamSigner == nil {
				continue // ไม่ได้เปิด proxy — ข้าม source นี้ดีกว่าส่ง URL ที่เล่นไม่ได้
			}
			manifestURL, exp = s.streamSigner.Sign(a.ManifestKey, now)
			srcType = "mp4"
		}
		if exp.Before(expiresAt) {
			expiresAt = exp
		}

		subs, err := s.subtitlesOf(ctx, a.ID, now)
		if err != nil {
			return Ticket{}, err
		}

		src := Source{
			AssetID:     a.ID,
			Kind:        a.Kind,
			Label:       labelOf(a.Kind),
			Type:        srcType,
			ManifestURL: manifestURL,
			DurationSec: a.DurationSec,
			Renditions:  parseRenditions(a.Renditions),
			Subtitles:   subs,
		}
		if a.DRMKeyID != "" {
			// license endpoint ของเราเอง — player จะยิงมาขอ key ตอนเริ่มเล่น
			src.DRMLicenseURL = "/v1/playback/license"
		}
		sources = append(sources, src)
	}

	ticket := Ticket{EpisodeID: episodeID, Sources: sources, ExpiresAt: expiresAt}

	// เล่นต่อจากที่ค้างไว้ — ถ้าอ่านไม่ได้ก็เริ่มที่ 0 ไม่ต้องทำให้ทั้งคำขอล้ม
	if s.progress != nil {
		if pos, err := s.progress.PositionOf(ctx, userID, episodeID); err == nil {
			ticket.StartPosition = pos
		}
	}

	return ticket, nil
}

// resolve แปลง object key เป็น URL ที่เล่นได้
// ถ้าเก็บเป็น URL เต็มอยู่แล้ว (สตรีมทดสอบ/สาธารณะ) ใช้ตรงๆ ไม่ต้องเซ็น
func (s *Service) resolve(key string, now time.Time) (string, time.Time) {
	if key == "" {
		return "", now.Add(s.signer.TTL())
	}
	if IsAbsoluteURL(key) {
		return key, now.Add(s.signer.TTL())
	}
	return s.signer.Sign(key, now)
}

func (s *Service) subtitlesOf(ctx context.Context, assetID string, now time.Time) ([]SubtitleTrack, error) {
	rows, err := s.repo.ListSubtitles(ctx, assetID)
	if err != nil {
		return nil, err
	}

	out := make([]SubtitleTrack, 0, len(rows))
	for _, sub := range rows {
		url, _ := s.resolve(sub.ObjectKey, now)
		out = append(out, SubtitleTrack{
			Locale: sub.Locale, Label: sub.Label, URL: url, IsDefault: sub.IsDefault,
		})
	}
	return out, nil
}

func labelOf(kind string) string {
	if label, ok := kindLabel[kind]; ok {
		return label
	}
	return kind
}

// parseRenditions อ่าน jsonb — ข้อมูลเสียไม่ควรทำให้เล่นวิดีโอไม่ได้ จึงคืน slice ว่างแทน error
func parseRenditions(raw []byte) []Rendition {
	if len(raw) == 0 {
		return []Rendition{}
	}
	var out []Rendition
	if err := json.Unmarshal(raw, &out); err != nil {
		return []Rendition{}
	}
	return out
}
