package httpx

import (
	"sync"
	"time"
)

// RateLimiter จำกัดจำนวนครั้งต่อ key (ปกติคือ IP) ในช่วงเวลาที่กำหนด
//
// ⚠️ ข้อจำกัดที่ต้องรู้: เก็บ state ในหน่วยความจำของ process เดียว
// พอ scale เป็นหลาย instance แต่ละตัวจะนับแยกกัน โควตารวมจึงกลายเป็น N เท่า
// ตอนขึ้น multi-region ต้องย้ายไปนับที่ Redis (INCR + EXPIRE) แทน
//
// ตอนนี้ยังพอ เพราะเป้าหมายคือกัน brute force แบบหยาบๆ ไม่ใช่ควบคุมโควตาแม่นยำ
type RateLimiter struct {
	mu     sync.Mutex
	hits   map[string]*window
	limit  int
	window time.Duration
	lastGC time.Time
}

type window struct {
	count   int
	resetAt time.Time
}

// NewRateLimiter — limit ครั้ง ต่อ windowSeconds วินาที
func NewRateLimiter(limit int, windowSeconds int) *RateLimiter {
	return &RateLimiter{
		hits:   make(map[string]*window),
		limit:  limit,
		window: time.Duration(windowSeconds) * time.Second,
		lastGC: time.Now(),
	}
}

// Allow คืน true ถ้ายังไม่เกินโควตา และนับเพิ่มหนึ่งครั้ง
func (rl *RateLimiter) Allow(key string) bool {
	if key == "" {
		return true // ระบุตัวตนไม่ได้ ปล่อยผ่านดีกว่าบล็อกผู้ใช้จริง
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	rl.gcLocked(now)

	w, ok := rl.hits[key]
	if !ok || now.After(w.resetAt) {
		rl.hits[key] = &window{count: 1, resetAt: now.Add(rl.window)}
		return true
	}

	if w.count >= rl.limit {
		return false
	}
	w.count++
	return true
}

// gcLocked เก็บกวาด key ที่หมดอายุ ไม่ให้ map โตไม่จำกัด
// เรียกจากใน Allow ที่ถือ lock อยู่แล้ว จึงไม่ต้องมี goroutine แยก
func (rl *RateLimiter) gcLocked(now time.Time) {
	if now.Sub(rl.lastGC) < rl.window {
		return
	}
	for k, w := range rl.hits {
		if now.After(w.resetAt) {
			delete(rl.hits, k)
		}
	}
	rl.lastGC = now
}
