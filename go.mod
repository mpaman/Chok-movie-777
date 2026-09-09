module github.com/mpaman/aniwaku-backend

go 1.26.0

// ตั้งใจให้ dependency น้อยที่สุด:
//   - routing ใช้ net/http ServeMux ของ stdlib (Go 1.22+ รองรับ "GET /v1/series/{slug}" แล้ว)
//   - logging ใช้ log/slog ของ stdlib
//   - config อ่านจาก env ตรงๆ ไม่ต้องมี viper/koanf
// เหลือ dependency จริงแค่ driver ของ Postgres
//
// รัน `make deps` เพื่อดึงและ pin เวอร์ชันจริงลง go.sum
require github.com/jackc/pgx/v5 v5.7.2

require (
	github.com/golang-jwt/jwt/v5 v5.3.1
	golang.org/x/crypto v0.57.0
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	golang.org/x/sync v0.23.0 // indirect
	golang.org/x/text v0.42.0 // indirect
)
