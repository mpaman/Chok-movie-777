package storage

import (
	"context"
	"testing"
)

// prefix ว่าง/มีแค่ "/" = ทั้ง bucket → ต้องปฏิเสธก่อนแตะ network
func TestRemovePrefixRejectsEmpty(t *testing.T) {
	c, err := New("localhost:1", "k", "s", "b", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "/", "//"} {
		if err := c.RemovePrefix(context.Background(), p); err == nil {
			t.Errorf("RemovePrefix(%q) ควร error", p)
		}
	}
}
