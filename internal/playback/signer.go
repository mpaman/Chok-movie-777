package playback

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

/*
Signer สร้าง URL ที่มีลายเซ็นและวันหมดอายุติดมาด้วย

ทำไมต้องมี: ถ้าส่ง URL ของไฟล์ตรงๆ ให้ browser ใครก็ก๊อปลิงก์ไปแจกได้ตลอดชีพ
URL ที่เซ็นแล้วจะใช้ได้แค่ในกรอบเวลาสั้นๆ และแก้ path ไม่ได้ (ลายเซ็นจะไม่ตรง)

รูปแบบที่ใช้ตรงกับ Cloudflare/CloudFront signed URL แบบ custom policy:

	https://cdn.example.com/hls/xxx/master.m3u8?exp=1757400000&sig=<base64url>

ฝั่ง edge (Cloudflare Worker หรือ nginx) เป็นคนตรวจ — ไม่ใช่ Go API
Go แค่เป็นคนออกลายเซ็น

⚠️ ที่ยังไม่ได้ทำ: ผูกลายเซ็นกับตัวผู้ใช้/IP — ตอนนี้ใครได้ URL ไปในช่วง 15 นาทีก็ดูได้
ถ้าต้องกันการแชร์จริงจังต้องใส่ user id เข้าไปในลายเซ็นแล้วให้ edge ตรวจกับ cookie ด้วย
*/
type Signer struct {
	secret  []byte
	baseURL string
	ttl     time.Duration
}

func NewSigner(secret []byte, baseURL string, ttl time.Duration) *Signer {
	return &Signer{
		secret:  secret,
		baseURL: strings.TrimRight(baseURL, "/"),
		ttl:     ttl,
	}
}

func (s *Signer) TTL() time.Duration { return s.ttl }

// Sign คืน URL เต็มพร้อมลายเซ็นและเวลาหมดอายุ
func (s *Signer) Sign(objectKey string, now time.Time) (string, time.Time) {
	expiresAt := now.Add(s.ttl)
	key := strings.TrimLeft(objectKey, "/")

	// เซ็น "path + เวลาหมดอายุ" คู่กัน — ถ้าแก้อย่างใดอย่างหนึ่งลายเซ็นจะไม่ตรง
	signature := s.sign(key, expiresAt.Unix())

	return fmt.Sprintf("%s/%s?exp=%d&sig=%s",
		s.baseURL, key, expiresAt.Unix(), signature), expiresAt
}

// Verify ใช้ตรวจลายเซ็น — มีไว้ให้ edge proxy และเทสต์เรียกใช้
func (s *Signer) Verify(objectKey, expires, signature string, now time.Time) error {
	exp, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		return fmt.Errorf("ค่า exp ไม่ถูกต้อง")
	}
	if now.Unix() > exp {
		return fmt.Errorf("ลิงก์หมดอายุแล้ว")
	}

	expected := s.sign(strings.TrimLeft(objectKey, "/"), exp)
	// เทียบแบบ constant-time — กันการเดาลายเซ็นทีละไบต์จากเวลาที่ใช้ตอบ
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return fmt.Errorf("ลายเซ็นไม่ถูกต้อง")
	}
	return nil
}

func (s *Signer) sign(key string, expiresUnix int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%s\n%d", key, expiresUnix)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SignAbsolute ใช้กับ asset ที่เก็บเป็น URL เต็มอยู่แล้ว (ของทดสอบ/สตรีมสาธารณะ)
// คืนค่าเดิมโดยไม่เซ็น เพราะไม่ได้อยู่หลัง CDN ของเรา
func IsAbsoluteURL(key string) bool {
	u, err := url.Parse(key)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}
