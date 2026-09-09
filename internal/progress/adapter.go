package progress

import (
	"context"
	"errors"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

// PositionOf ทำให้ Service ใช้เป็น playback.ProgressReader ได้
// (playback ประกาศ interface ไว้ฝั่งตัวเอง จึงไม่มี import วนกลับมาหา progress)
//
// ยังไม่เคยดูตอนนี้ = เริ่มที่ 0 ไม่ใช่ error
func (s *Service) PositionOf(ctx context.Context, userID, episodeID string) (int, error) {
	p, err := s.repo.Get(ctx, userID, episodeID)
	if errors.Is(err, httpx.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// ดูจบแล้วให้เริ่มใหม่ตั้งแต่ต้น แทนที่จะกระโดดไปท้ายเรื่องทันที
	if p.Completed {
		return 0, nil
	}
	return p.PositionSec, nil
}
