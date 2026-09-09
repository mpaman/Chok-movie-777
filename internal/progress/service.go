package progress

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

// Progress คือความคืบหน้าของตอนหนึ่ง
type Progress struct {
	EpisodeID   string `json:"episodeId"`
	PositionSec int    `json:"positionSec"`
	DurationSec int    `json:"durationSec"`
	Completed   bool   `json:"completed"`
}

// ContinueItem คือรายการในแถว "ดูต่อ"
type ContinueItem struct {
	Slug          string    `json:"slug"`
	Title         string    `json:"title"`
	PosterURL     string    `json:"posterUrl"`
	EpisodeID     string    `json:"episodeId"`
	EpisodeNumber float64   `json:"episodeNumber"`
	PositionSec   int       `json:"positionSec"`
	DurationSec   int       `json:"durationSec"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// PercentWatched ใช้วาดแถบความคืบหน้าบนการ์ด
func (c ContinueItem) PercentWatched() float64 {
	if c.DurationSec <= 0 {
		return 0
	}
	return float64(c.PositionSec) / float64(c.DurationSec) * 100
}

type WatchlistItem struct {
	Slug       string    `json:"slug"`
	Title      string    `json:"title"`
	TitleEn    string    `json:"titleEn"`
	PosterURL  string    `json:"posterUrl"`
	Score      float64   `json:"score"`
	Status     string    `json:"status"` // สถานะของอนิเมะ (AIRING/FINISHED)
	LatestEp   int       `json:"latestEp"`
	ListStatus string    `json:"listStatus"` // สถานะในลิสต์ของผู้ใช้ (PLAN/WATCHING/...)
	AddedAt    time.Time `json:"addedAt"`
}

type Service struct {
	repo    *Repo
	cdnBase string
}

func NewService(repo *Repo, cdnBase string) *Service {
	return &Service{repo: repo, cdnBase: strings.TrimRight(cdnBase, "/")}
}

func (s *Service) url(key string) string {
	if key == "" {
		return ""
	}
	if strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		return key
	}
	if s.cdnBase == "" {
		return key
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}

// ─────────────────────── Progress ───────────────────────

// SaveProgress ตรวจค่าก่อนบันทึก — ค่าที่ผิดปกติมาจาก client ที่บั๊กหรือคนแกล้งยิง
func (s *Service) SaveProgress(ctx context.Context, userID, episodeID string, positionSec, durationSec int) error {
	if strings.TrimSpace(episodeID) == "" {
		return fmt.Errorf("%w: ต้องระบุ episodeId", httpx.ErrBadRequest)
	}
	if durationSec <= 0 {
		return fmt.Errorf("%w: durationSec ต้องมากกว่า 0", httpx.ErrBadRequest)
	}
	if positionSec < 0 {
		return fmt.Errorf("%w: positionSec ต้องไม่ติดลบ", httpx.ErrBadRequest)
	}
	// ตำแหน่งเกินความยาวคลิปเป็นไปไม่ได้ — ตัดลงมาแทนที่จะปฏิเสธทั้งคำขอ
	if positionSec > durationSec {
		positionSec = durationSec
	}
	// 24 ชั่วโมงต่อหนึ่งตอนคือค่าที่เป็นไปไม่ได้สำหรับอนิเมะ
	if durationSec > 24*60*60 {
		return fmt.Errorf("%w: durationSec ผิดปกติ", httpx.ErrBadRequest)
	}

	return s.repo.Save(ctx, userID, episodeID, positionSec, durationSec)
}

func (s *Service) GetProgress(ctx context.Context, userID, episodeID string) (Progress, error) {
	return s.repo.Get(ctx, userID, episodeID)
}

func (s *Service) ContinueWatching(ctx context.Context, userID string, limit int) ([]ContinueItem, error) {
	if limit < 1 || limit > 30 {
		limit = 12
	}
	items, err := s.repo.ContinueWatching(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].PosterURL = s.url(items[i].PosterURL)
	}
	return items, nil
}

// ─────────────────────── Watchlist ───────────────────────

var validListStatus = map[string]bool{
	"PLAN": true, "WATCHING": true, "COMPLETED": true, "DROPPED": true,
}

func (s *Service) AddToWatchlist(ctx context.Context, userID, slug, status string) error {
	if strings.TrimSpace(slug) == "" {
		return fmt.Errorf("%w: ต้องระบุ slug", httpx.ErrBadRequest)
	}
	if status == "" {
		status = "PLAN"
	}
	if !validListStatus[status] {
		return fmt.Errorf("%w: status ต้องเป็น PLAN, WATCHING, COMPLETED หรือ DROPPED", httpx.ErrBadRequest)
	}
	return s.repo.AddToWatchlist(ctx, userID, slug, status)
}

func (s *Service) RemoveFromWatchlist(ctx context.Context, userID, slug string) error {
	return s.repo.RemoveFromWatchlist(ctx, userID, slug)
}

func (s *Service) ListWatchlist(ctx context.Context, userID string, limit int) ([]WatchlistItem, error) {
	if limit < 1 || limit > 100 {
		limit = 40
	}
	items, err := s.repo.ListWatchlist(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].PosterURL = s.url(items[i].PosterURL)
	}
	return items, nil
}

func (s *Service) IsInWatchlist(ctx context.Context, userID, slug string) (bool, error) {
	return s.repo.IsInWatchlist(ctx, userID, slug)
}
