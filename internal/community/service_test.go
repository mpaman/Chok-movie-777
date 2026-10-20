package community

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mpaman/aniwaku-backend/internal/platform/httpx"
)

func TestCleanBody(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"ตัดช่องว่างหัวท้าย", "  สนุกมาก  ", "สนุกมาก", false},
		{"ว่าง", "   ", "", true},
		{"ไทยครบ 2000 ตัวผ่าน (นับตัวอักษรไม่ใช่ byte)", strings.Repeat("ก", maxCommentRunes), strings.Repeat("ก", maxCommentRunes), false},
		{"เกิน 2000 ตัว", strings.Repeat("a", maxCommentRunes+1), "", true},
		{"utf8 เสีย", string([]byte{0xff, 0xfe}), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := cleanBody(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, httpx.ErrBadRequest) {
				t.Fatalf("ควรเป็น ErrBadRequest ได้ %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}

// ค่าคะแนนนอกช่วงต้องโดนปฏิเสธก่อนแตะ DB (repo nil — ถ้าหลุดไปถึง repo จะ panic)
func TestRateRejectsOutOfRange(t *testing.T) {
	s := NewService(nil)
	for _, score := range []int{0, -1, 11} {
		if _, err := s.Rate(context.Background(), "u", "slug", score); !errors.Is(err, httpx.ErrBadRequest) {
			t.Errorf("score %d: ควร ErrBadRequest ได้ %v", score, err)
		}
	}
}

func TestModerateRejectsUnknownStatus(t *testing.T) {
	s := NewService(nil)
	if err := s.Moderate(context.Background(), "id", "DELETED"); !errors.Is(err, httpx.ErrBadRequest) {
		t.Fatalf("ควร ErrBadRequest ได้ %v", err)
	}
}

func TestNormalizePage(t *testing.T) {
	if p, l := normalizePage(0, 0); p != 1 || l != defaultPageSize {
		t.Fatalf("got %d,%d", p, l)
	}
	if _, l := normalizePage(2, maxPageSize+1); l != defaultPageSize {
		t.Fatalf("limit เกินควรกลับเป็นค่า default ได้ %d", l)
	}
}
