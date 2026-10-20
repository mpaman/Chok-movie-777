package playback

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testDriveID = "1pDdI8_JVX_sl5q7KKdm1QNG8HQ560zQY"

// newTestProxy ต่อ proxy เข้ากับ Drive ปลอม แล้วคืน URL ที่เซ็นแล้วของไฟล์ทดสอบ
func newTestProxy(t *testing.T, upstream http.HandlerFunc) (*httptest.Server, string) {
	t.Helper()
	drive := httptest.NewServer(upstream)
	t.Cleanup(drive.Close)

	mux := http.NewServeMux()
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)

	signer := NewSigner([]byte("test-secret"), api.URL+"/v1/stream", time.Hour)
	proxy := NewGDriveProxy(signer)
	proxy.upstream = drive.URL + "/?id="
	proxy.Register(mux)

	signed, _ := signer.Sign(GDriveKeyPrefix+testDriveID, time.Now())
	return api, signed
}

func TestGDriveProxy_ForwardsRange(t *testing.T) {
	var gotRange string
	_, signed := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 10-13/100")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "moov")
	})

	req, _ := http.NewRequest(http.MethodGet, signed, nil)
	req.Header.Set("Range", "bytes=10-13")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", resp.StatusCode)
	}
	if gotRange != "bytes=10-13" {
		t.Errorf("Range ที่ส่งต่อ = %q", gotRange)
	}
	if resp.Header.Get("Content-Range") != "bytes 10-13/100" || string(body) != "moov" {
		t.Errorf("header/body ไม่ถูกส่งต่อ: %q %q", resp.Header.Get("Content-Range"), body)
	}
}

func TestGDriveProxy_RejectsBadSignature(t *testing.T) {
	_, signed := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("ไม่ควรยิงไป Drive เมื่อลายเซ็นผิด")
	})
	resp, err := http.Get(strings.Replace(signed, "sig=", "sig=x", 1))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

func TestGDriveProxy_RejectsHTMLFromDrive(t *testing.T) {
	_, signed := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html>quota exceeded</html>")
	})
	resp, err := http.Get(signed)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
}
