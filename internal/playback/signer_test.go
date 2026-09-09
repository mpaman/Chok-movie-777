package playback

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newTestSigner() *Signer {
	return NewSigner([]byte("test-secret-that-is-long-enough!"), "https://cdn.example.com", 15*time.Minute)
}

func TestSignerRoundTrip(t *testing.T) {
	s := newTestSigner()
	now := time.Unix(1_700_000_000, 0)

	signed, expiresAt := s.Sign("hls/ep1/master.m3u8", now)

	if want := now.Add(15 * time.Minute); !expiresAt.Equal(want) {
		t.Fatalf("เวลาหมดอายุ = %v ต้องการ %v", expiresAt, want)
	}

	u, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("URL ที่เซ็นแล้ว parse ไม่ผ่าน: %v", err)
	}
	if u.Path != "/hls/ep1/master.m3u8" {
		t.Errorf("path = %q ต้องการ /hls/ep1/master.m3u8", u.Path)
	}

	q := u.Query()
	if err := s.Verify("hls/ep1/master.m3u8", q.Get("exp"), q.Get("sig"), now); err != nil {
		t.Errorf("ลายเซ็นที่เพิ่งสร้างต้องผ่านการตรวจ แต่ได้: %v", err)
	}
}

// ถ้าแก้ path ได้โดยลายเซ็นยังผ่าน แปลว่าใครก็ดูไฟล์อื่นได้ด้วยลิงก์เดียว
func TestSignerRejectsTamperedPath(t *testing.T) {
	s := newTestSigner()
	now := time.Unix(1_700_000_000, 0)

	signed, _ := s.Sign("hls/ep1/master.m3u8", now)
	q, _ := url.Parse(signed)

	err := s.Verify("hls/ep999/master.m3u8", q.Query().Get("exp"), q.Query().Get("sig"), now)
	if err == nil {
		t.Fatal("เปลี่ยน path แล้วลายเซ็นยังผ่าน — ต้องไม่ผ่าน")
	}
}

func TestSignerRejectsExpired(t *testing.T) {
	s := newTestSigner()
	now := time.Unix(1_700_000_000, 0)

	signed, _ := s.Sign("hls/ep1/master.m3u8", now)
	q, _ := url.Parse(signed)

	later := now.Add(16 * time.Minute) // เลย TTL ไปแล้ว
	err := s.Verify("hls/ep1/master.m3u8", q.Query().Get("exp"), q.Query().Get("sig"), later)
	if err == nil {
		t.Fatal("ลิงก์หมดอายุแล้วต้องใช้ไม่ได้")
	}
	if !strings.Contains(err.Error(), "หมดอายุ") {
		t.Errorf("ข้อความควรบอกว่าหมดอายุ ได้: %v", err)
	}
}

// ยืดเวลาเองโดยแก้ exp ต้องไม่ได้ผล เพราะ exp ถูกเซ็นรวมไปด้วย
func TestSignerRejectsTamperedExpiry(t *testing.T) {
	s := newTestSigner()
	now := time.Unix(1_700_000_000, 0)

	signed, _ := s.Sign("hls/ep1/master.m3u8", now)
	sig := mustQuery(t, signed, "sig")

	farFuture := now.Add(100 * time.Hour).Unix()
	err := s.Verify("hls/ep1/master.m3u8", strconv.FormatInt(farFuture, 10), sig, now)
	if err == nil {
		t.Fatal("แก้ exp ให้ไกลออกไปแล้วยังผ่าน — ต้องไม่ผ่าน")
	}
}

func TestSignerDifferentSecretsProduceDifferentSignatures(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	a := NewSigner([]byte("secret-a-secret-a-secret-a-secre"), "https://cdn.example.com", time.Minute)
	b := NewSigner([]byte("secret-b-secret-b-secret-b-secre"), "https://cdn.example.com", time.Minute)

	signedA, _ := a.Sign("hls/ep1/master.m3u8", now)
	sigB := mustQuery(t, mustSign(b, now), "sig")

	if mustQuery(t, signedA, "sig") == sigB {
		t.Fatal("secret ต่างกันต้องได้ลายเซ็นต่างกัน")
	}
}

func TestIsAbsoluteURL(t *testing.T) {
	cases := map[string]bool{
		"https://stream.mux.com/a.m3u8": true,
		"http://localhost/a.m3u8":       true,
		"hls/ep1/master.m3u8":           false,
		"/hls/ep1/master.m3u8":          false,
		"":                              false,
	}
	for input, want := range cases {
		if got := IsAbsoluteURL(input); got != want {
			t.Errorf("IsAbsoluteURL(%q) = %v ต้องการ %v", input, got, want)
		}
	}
}

func mustSign(s *Signer, now time.Time) string {
	signed, _ := s.Sign("hls/ep1/master.m3u8", now)
	return signed
}

func mustQuery(t *testing.T, rawURL, key string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse URL ไม่ผ่าน: %v", err)
	}
	return u.Query().Get(key)
}
