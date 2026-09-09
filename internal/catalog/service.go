package catalog

import (
	"context"
	"strings"
)

// Service ห่อ repo แล้วเติมสิ่งที่เป็น business logic
// ตอนนี้หน้าที่หลักคือแปลง object key เป็น URL เต็มของ CDN
//
// เหตุผลที่แปลงที่ชั้นนี้ ไม่ใช่ใน DB หรือ frontend:
//   - DB เก็บ key ล้วน จึงย้าย CDN ได้โดยไม่ต้อง UPDATE ทั้งตาราง
//   - frontend ไม่ต้องรู้เรื่อง bucket/CDN เลย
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
	// dev seed เก็บ URL เต็มของรูป placeholder ไว้ — ถ้าเป็น URL อยู่แล้วไม่ต้องเติมอะไร
	if strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		return key
	}
	// ยังไม่ตั้ง CDN_BASE_URL → คืน key ดิบ ไม่แต่งให้ดูเหมือน URL
	// (ถ้าคืน "/posters/x.jpg" frontend จะเข้าใจผิดว่าเป็น path ที่โหลดได้จริง)
	if s.cdnBase == "" {
		return key
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}

func (s *Service) List(ctx context.Context, p ListParams) ([]Series, int, error) {
	p.Normalize()
	items, total, err := s.repo.List(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].PosterURL = s.url(items[i].PosterURL)
		items[i].BannerURL = s.url(items[i].BannerURL)
	}
	return items, total, nil
}

func (s *Service) GetBySlug(ctx context.Context, slug string) (Series, error) {
	item, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return Series{}, err
	}
	item.PosterURL = s.url(item.PosterURL)
	item.BannerURL = s.url(item.BannerURL)
	return item, nil
}

func (s *Service) ListEpisodes(ctx context.Context, slug string) ([]Episode, error) {
	eps, err := s.repo.ListEpisodes(ctx, slug)
	if err != nil {
		return nil, err
	}
	for i := range eps {
		eps[i].ThumbURL = s.url(eps[i].ThumbURL)
	}
	return eps, nil
}

// Search — คำค้นสั้นกว่า 2 ตัวอักษรไม่ต้องยิง DB (ผลลัพธ์กว้างเกินจนไม่มีประโยชน์)
func (s *Service) Search(ctx context.Context, q string, limit int) ([]Series, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 {
		return []Series{}, nil
	}
	if limit < 1 || limit > 20 {
		limit = 8
	}

	items, err := s.repo.Search(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].PosterURL = s.url(items[i].PosterURL)
		items[i].BannerURL = s.url(items[i].BannerURL)
	}
	return items, nil
}

func (s *Service) ListGenres(ctx context.Context) ([]Genre, error) {
	return s.repo.ListGenres(ctx)
}
