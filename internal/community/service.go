// Package community ดูแลสิ่งที่ผู้ใช้สร้างเอง — ให้คะแนนเรื่อง (rating) และคอมเมนต์
//
// คะแนนรวมของเรื่อง (series.score/score_count) คำนวณใหม่ทุกครั้งที่มีคนให้/ลบคะแนน
// ในทรานแซกชันเดียวกัน — catalog อ่านคอลัมน์นั้นตรงๆ ไม่ต้อง AVG ทุกครั้งที่เปิดหน้า
package community

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

const (
	minScore = 1
	maxScore = 10

	maxCommentRunes = 2000
	defaultPageSize = 20
	maxPageSize     = 50
)

type RatingSummary struct {
	Score      float64 `json:"score"`
	ScoreCount int     `json:"scoreCount"`
	MyScore    *int    `json:"myScore"` // nil = ยังไม่ให้คะแนน / ไม่ได้ล็อกอิน
}

type Comment struct {
	ID            string    `json:"id"`
	Body          string    `json:"body"`
	AuthorID      string    `json:"authorId"`
	AuthorName    string    `json:"authorName"`
	EpisodeNumber *float64  `json:"episodeNumber"`
	ParentID      *string   `json:"parentId"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
	Replies       []Comment `json:"replies"`
}

type ListQuery struct {
	Slug    string
	Episode *float64 // nil = คอมเมนต์ระดับเรื่อง
	Page    int
	Limit   int
}

type NewComment struct {
	Slug     string
	Episode  *float64
	ParentID string
	Body     string
}

type Service struct{ repo *Repo }

func NewService(repo *Repo) *Service { return &Service{repo: repo} }

// ─────────────────────── Rating ───────────────────────

func (s *Service) Rating(ctx context.Context, slug, userID string) (RatingSummary, error) {
	return s.repo.RatingSummary(ctx, slug, userID)
}

func (s *Service) Rate(ctx context.Context, userID, slug string, score int) (RatingSummary, error) {
	if score < minScore || score > maxScore {
		return RatingSummary{}, fmt.Errorf("%w: คะแนนต้องอยู่ระหว่าง %d-%d", httpx.ErrBadRequest, minScore, maxScore)
	}
	if err := s.repo.UpsertRating(ctx, userID, slug, score); err != nil {
		return RatingSummary{}, err
	}
	return s.repo.RatingSummary(ctx, slug, userID)
}

func (s *Service) Unrate(ctx context.Context, userID, slug string) (RatingSummary, error) {
	if err := s.repo.DeleteRating(ctx, userID, slug); err != nil {
		return RatingSummary{}, err
	}
	return s.repo.RatingSummary(ctx, slug, userID)
}

// ─────────────────────── Comments ───────────────────────

func (s *Service) ListComments(ctx context.Context, q ListQuery) ([]Comment, httpx.Meta, error) {
	q.Page, q.Limit = normalizePage(q.Page, q.Limit)
	items, total, err := s.repo.ListComments(ctx, q)
	if err != nil {
		return nil, httpx.Meta{}, err
	}
	meta := httpx.Meta{Page: q.Page, Limit: q.Limit, Total: total, HasMore: q.Page*q.Limit < total}
	return items, meta, nil
}

func (s *Service) AddComment(ctx context.Context, userID string, in NewComment) (Comment, error) {
	body, err := cleanBody(in.Body)
	if err != nil {
		return Comment{}, err
	}
	in.Body = body
	return s.repo.InsertComment(ctx, userID, in)
}

// DeleteComment — เจ้าของลบของตัวเองได้ · MOD/ADMIN ลบของใครก็ได้ (canModerate)
// soft delete (status=DELETED) เพื่อเก็บไว้ตรวจย้อนหลังกรณีมีรายงาน
func (s *Service) DeleteComment(ctx context.Context, userID, commentID string, canModerate bool) error {
	return s.repo.SetCommentStatus(ctx, commentID, "DELETED", userID, canModerate)
}

// Moderate ซ่อน/เลิกซ่อนคอมเมนต์ (MOD ขึ้นไป — handler เป็นคนกั้นสิทธิ์)
func (s *Service) Moderate(ctx context.Context, commentID, status string) error {
	if status != "VISIBLE" && status != "HIDDEN" {
		return fmt.Errorf("%w: status ต้องเป็น VISIBLE หรือ HIDDEN", httpx.ErrBadRequest)
	}
	return s.repo.SetCommentStatus(ctx, commentID, status, "", true)
}

func (s *Service) ListForModeration(ctx context.Context, status string, page, limit int) ([]AdminComment, httpx.Meta, error) {
	if status != "" && status != "VISIBLE" && status != "HIDDEN" && status != "DELETED" {
		return nil, httpx.Meta{}, fmt.Errorf("%w: status ไม่ถูกต้อง", httpx.ErrBadRequest)
	}
	page, limit = normalizePage(page, limit)
	items, total, err := s.repo.ListForModeration(ctx, status, page, limit)
	if err != nil {
		return nil, httpx.Meta{}, err
	}
	return items, httpx.Meta{Page: page, Limit: limit, Total: total, HasMore: page*limit < total}, nil
}

// cleanBody ตัดช่องว่างหัวท้าย + จำกัดความยาวเป็นจำนวนตัวอักษร (ไม่ใช่ byte — ภาษาไทย 3 byte/ตัว)
// ไม่ escape HTML ที่นี่: เก็บข้อความดิบ แล้วให้ React escape ตอนแสดง (ไม่มี dangerouslySetInnerHTML)
func cleanBody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", fmt.Errorf("%w: พิมพ์ข้อความก่อนส่ง", httpx.ErrBadRequest)
	}
	if !utf8.ValidString(body) {
		return "", fmt.Errorf("%w: ข้อความมีตัวอักษรที่ไม่รองรับ", httpx.ErrBadRequest)
	}
	if n := utf8.RuneCountInString(body); n > maxCommentRunes {
		return "", fmt.Errorf("%w: ข้อความยาวเกิน %d ตัวอักษร", httpx.ErrBadRequest, maxCommentRunes)
	}
	return body, nil
}

func normalizePage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxPageSize {
		limit = defaultPageSize
	}
	return page, limit
}
