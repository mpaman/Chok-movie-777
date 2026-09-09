// Package postgres จัดการ connection pool
//
// ใช้ pgxpool ไม่ใช่ database/sql เพราะ:
//   - รองรับ type ของ Postgres ตรงๆ (uuid, jsonb, numeric) โดยไม่ต้องแปลงเอง
//   - prepared statement cache ในตัว
//   - เร็วกว่าเพราะไม่ผ่าน interface ของ database/sql
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// New สร้าง pool และ ping หนึ่งครั้งเพื่อยืนยันว่าต่อ DB ได้จริงตั้งแต่ตอน start
func New(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL ไม่ถูกต้อง: %w", err)
	}

	// ค่าเริ่มต้นสำหรับ instance เดียว — ปรับตาม max_connections ของ Postgres
	// กฎคร่าวๆ: MaxConns * จำนวน instance ต้องน้อยกว่า max_connections ของ DB
	cfg.MaxConns = 20
	cfg.MinConns = 2
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 30 * time.Minute
	cfg.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("สร้าง connection pool ไม่สำเร็จ: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ต่อ database ไม่ได้: %w", err)
	}

	return pool, nil
}
