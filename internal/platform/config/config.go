// Package config อ่านค่าตั้งต้นจาก environment variable
//
// หลักการ: fail fast — ถ้าค่าที่จำเป็นหายไป ให้ตายตั้งแต่ตอน start
// ไม่ใช่ตอนมี request เข้ามาแล้วค่อย panic กลางทาง
package config

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env             string        // dev | staging | production
	Port            int           // พอร์ตที่ API ฟัง
	DatabaseURL     string        // postgres://...
	AllowedOrigins  []string      // origin ของ frontend ที่ยิงเข้ามาได้
	ShutdownTimeout time.Duration // เวลารอให้ request ที่ค้างอยู่จบก่อนปิด

	JWTSecret       []byte        // กุญแจเซ็น access token
	AccessTokenTTL  time.Duration // อายุสั้นเพราะเพิกถอนกลางคันไม่ได้
	RefreshTokenTTL time.Duration // อายุยาว แต่เพิกถอนได้ผ่านตาราง sessions
}

// loadDotEnv อ่านไฟล์ .env ถ้ามี — สำหรับ dev เท่านั้น
// ค่าที่ตั้งไว้ใน environment จริงชนะเสมอ (ไม่ทับของที่มีอยู่)
// เขียนเองแทนใช้ library เพราะต้องการแค่ 20 บรรทัดนี้
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return // ไม่มี .env ถือว่าปกติ (production ใช้ env จริง)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}

// Load อ่าน config จาก env และ validate ค่าที่ขาดไม่ได้
func Load() (Config, error) {
	loadDotEnv(".env")

	cfg := Config{
		Env:             getEnv("APP_ENV", "dev"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		ShutdownTimeout: 15 * time.Second,
	}

	port, err := strconv.Atoi(getEnv("PORT", "8080"))
	if err != nil {
		return Config{}, fmt.Errorf("PORT ต้องเป็นตัวเลข: %w", err)
	}
	cfg.Port = port

	origins := getEnv("ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:5173")
	for _, o := range strings.Split(origins, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, trimmed)
		}
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("ต้องตั้ง DATABASE_URL (ดูตัวอย่างใน .env.example)")
	}

	// access token อายุ 15 นาที เพราะเมื่อออกไปแล้วเพิกถอนไม่ได้จนกว่าจะหมดอายุ
	// ถ้าตั้งยาวกว่านี้ token ที่หลุดจะใช้ได้นานเกินไป
	cfg.AccessTokenTTL = 15 * time.Minute
	// refresh token อายุ 30 วัน แต่เก็บ hash ใน DB จึงเพิกถอนได้ทันทีเมื่อ logout
	cfg.RefreshTokenTTL = 30 * 24 * time.Hour

	secret := os.Getenv("JWT_SECRET")
	switch {
	case secret != "":
		cfg.JWTSecret = []byte(secret)
	case cfg.IsProduction():
		// production ห้าม fallback เด็ดขาด — ถ้า secret เดาได้ ใครก็ปลอม token เป็น admin ได้
		return Config{}, fmt.Errorf("ต้องตั้ง JWT_SECRET ใน production")
	default:
		// dev เท่านั้น: สุ่มใหม่ทุกครั้งที่ start (restart แล้ว token เดิมใช้ไม่ได้ ซึ่งถูกต้อง)
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return Config{}, fmt.Errorf("สุ่ม JWT secret ไม่สำเร็จ: %w", err)
		}
		cfg.JWTSecret = buf
	}

	if len(cfg.JWTSecret) < 32 {
		return Config{}, fmt.Errorf("JWT_SECRET ต้องยาวอย่างน้อย 32 ตัวอักษร (ตอนนี้ %d)", len(cfg.JWTSecret))
	}

	return cfg, nil
}

// IsProduction ใช้ตัดสินใจเรื่องที่ต่างกันระหว่าง dev/prod เช่นรายละเอียดของ error ที่ส่งออก
func (c Config) IsProduction() bool { return c.Env == "production" }

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
