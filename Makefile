.PHONY: help deps up down migrate-up migrate-down migrate-status seed gen-seed run build test fmt vet check

DB_URL ?= postgres://aniwaku:aniwaku_dev@localhost:55432/aniwaku?sslmode=disable

help:
	@echo "deps          - ดึง dependency และ pin ลง go.sum"
	@echo "up            - เปิด Postgres + Redis (docker compose)"
	@echo "down          - ปิด Postgres + Redis"
	@echo "migrate-up    - รัน migration ทั้งหมด"
	@echo "migrate-down  - ถอย migration ล่าสุด 1 ขั้น"
	@echo "migrate-status- ดูสถานะ migration"
	@echo "seed          - โหลดข้อมูลตัวอย่าง 24 เรื่อง (dev เท่านั้น)"
	@echo "gen-seed      - regenerate dev_seed.sql จาก scripts/gen_seed.ts"
	@echo "run           - รัน API ที่ localhost:8080"
	@echo "check         - fmt + vet + build + test"

deps:
	go mod tidy
	go install github.com/pressly/goose/v3/cmd/goose@latest

up:
	docker compose up -d
	@echo "รอ Postgres พร้อม..."
	@docker compose exec -T postgres sh -c 'until pg_isready -U aniwaku; do sleep 1; done'

down:
	docker compose down

migrate-up:
	goose -dir db/migrations postgres "$(DB_URL)" up

migrate-down:
	goose -dir db/migrations postgres "$(DB_URL)" down

migrate-status:
	goose -dir db/migrations postgres "$(DB_URL)" status

# หมายเหตุ: seed ใช้ ON CONFLICT DO UPDATE จึงรันซ้ำได้โดยไม่พัง
seed:
	docker compose exec -T postgres psql -U aniwaku -d aniwaku -v ON_ERROR_STOP=1 < db/seeds/dev_seed.sql

# regenerate ไฟล์ seed จาก mock เดิมของ frontend (ต้องใช้ Node 22+ สำหรับ --experimental-strip-types)
gen-seed:
	node --experimental-strip-types scripts/gen_seed.ts > db/seeds/dev_seed.sql

run:
	go run ./cmd/api

build:
	go build -o bin/api ./cmd/api

# -race ต้องมี gcc (CGO) — Windows ที่ไม่มี toolchain ใช้ `make test` เฉยๆ
test:
	go test ./... -cover

test-race:
	CGO_ENABLED=1 go test ./... -race -cover

fmt:
	go fmt ./...

vet:
	go vet ./...

check: fmt vet build test
