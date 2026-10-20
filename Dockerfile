# ANIWAKU Go API — build สำหรับ Cloud Run (หรือ container host อื่น)
#
# build:  docker build -t aniwaku-api .
# run:    docker run -p 8080:8080 --env-file .env aniwaku-api
#
# deps ทั้งหมดเป็น pure Go (pgx/jwt/x-crypto) → ปิด CGO ได้ = static binary
# → base image เป็น distroless static ได้ (เล็ก + ผิวสัมผัสโจมตีน้อย ไม่มี shell)

# ── build stage ──
FROM golang:1.27 AS build
WORKDIR /src

# cache layer ของ dependency: copy go.mod/go.sum ก่อน แล้ว download
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# static binary: ปิด CGO, strip symbol (-w -s) ให้ไฟล์เล็ก
# build เฉพาะ cmd/api (ไม่รวม cmd/ingest ซึ่งต้องมี ffmpeg — รันแยกตอน ingest)
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-w -s" -o /out/api ./cmd/api

# ── runtime stage ──
# distroless static + nonroot — ไม่มี shell/package manager
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/api /app/api

# Cloud Run ส่ง PORT=8080 มาให้ทาง env (config.go อ่าน PORT อยู่แล้ว, default 8080)
EXPOSE 8080
ENTRYPOINT ["/app/api"]
