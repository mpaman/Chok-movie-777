package ingest

import (
	"context"
	"testing"
)

// episodeID ว่างจะกลายเป็น prefix "hls/" = ลบทุกตอน → ต้องปฏิเสธ
func TestPurgeEpisodeRejectsEmptyID(t *testing.T) {
	s := &Service{}
	if err := s.PurgeEpisode(context.Background(), ""); err == nil {
		t.Fatal("PurgeEpisode(\"\") ควร error")
	}
}
