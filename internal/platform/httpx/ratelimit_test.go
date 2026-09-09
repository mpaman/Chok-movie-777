package httpx

import (
	"sync"
	"testing"
)

func TestRateLimiterAllowsUpToLimit(t *testing.T) {
	rl := NewRateLimiter(3, 60)

	for i := 1; i <= 3; i++ {
		if !rl.Allow("1.2.3.4") {
			t.Fatalf("ครั้งที่ %d ต้องผ่าน (โควตา 3)", i)
		}
	}
	if rl.Allow("1.2.3.4") {
		t.Error("ครั้งที่ 4 ต้องถูกบล็อก")
	}
}

func TestRateLimiterIsolatesKeys(t *testing.T) {
	rl := NewRateLimiter(1, 60)

	if !rl.Allow("1.1.1.1") {
		t.Fatal("IP แรกต้องผ่าน")
	}
	if !rl.Allow("2.2.2.2") {
		t.Error("โควตาต้องแยกตาม IP — IP ที่สองต้องไม่โดนโควตาของ IP แรก")
	}
	if rl.Allow("1.1.1.1") {
		t.Error("IP แรกใช้โควตาหมดแล้วต้องถูกบล็อก")
	}
}

// key ว่าง = ระบุตัวตนไม่ได้ ปล่อยผ่านดีกว่าบล็อกผู้ใช้จริงทั้งหมด
func TestRateLimiterAllowsEmptyKey(t *testing.T) {
	rl := NewRateLimiter(1, 60)
	for i := 0; i < 5; i++ {
		if !rl.Allow("") {
			t.Fatal("key ว่างต้องปล่อยผ่านเสมอ")
		}
	}
}

// ตัวนี้ถูกเรียกจากหลาย goroutine พร้อมกันจริงตอนมี request เข้ามาถี่ๆ
func TestRateLimiterConcurrentAccess(t *testing.T) {
	rl := NewRateLimiter(100, 60)

	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0

	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rl.Allow("same-key") {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if allowed != 100 {
		t.Errorf("ยิงพร้อมกัน 200 ครั้งบนโควตา 100 ต้องผ่าน 100 พอดี ได้ %d", allowed)
	}
}
