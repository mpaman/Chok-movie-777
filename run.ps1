# สคริปต์รันงานประจำสำหรับ Windows — ทำหน้าที่แทน Makefile
# (เครื่อง dev ไม่มี make ติดตั้ง จึงใช้ไฟล์นี้เป็นทางหลัก)
#
# ใช้: .\run.ps1 <คำสั่ง>
# เช่น: .\run.ps1 up ; .\run.ps1 migrate-up ; .\run.ps1 seed ; .\run.ps1 run

param(
    [Parameter(Position = 0)]
    [ValidateSet('help', 'deps', 'up', 'down', 'migrate-up', 'migrate-down', 'migrate-status',
                 'seed', 'gen-seed', 'run', 'build', 'test', 'test-race', 'fmt', 'vet', 'check',
                 'ingest')]
    [string]$Task = 'help'
)

# ต้องเป็น Continue ไม่ใช่ Stop เพราะ goose/go/docker เขียน log ปกติลง stderr
# ซึ่ง PowerShell 5.1 จะตีเป็น error ทั้งที่คำสั่งสำเร็จ (NativeCommandError)
$ErrorActionPreference = 'Continue'
Set-Location $PSScriptRoot

# บังคับ console output เป็น UTF-8 ไม่งั้นข้อความไทยที่ script/go/python พิมพ์ออกมา
# กลายเป็น ??? (codepage เริ่มต้นของ console เป็น OEM 437/874 ไม่ใช่ UTF-8)
try {
    [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
    $OutputEncoding = [System.Text.Encoding]::UTF8
    $env:PYTHONUTF8 = '1'   # ให้ python (goose/scripts) พิมพ์ไทยเป็น UTF-8 ด้วย
} catch {}

# Postgres ใน compose ใช้ host port 55432 เพราะเครื่อง dev อาจมี PostgreSQL ติดตั้งไว้แล้วที่ 5432
$DbUrl = 'postgres://aniwaku:aniwaku_dev@localhost:55432/aniwaku?sslmode=disable'

# Go กับ goose อาจยังไม่อยู่ใน PATH ของเซสชันนี้ (หลังติดตั้งใหม่ต้องเปิด terminal ใหม่)
$goBin = 'C:\Program Files\Go\bin'
$userGoBin = Join-Path $env:USERPROFILE 'go\bin'
foreach ($p in @($goBin, $userGoBin)) {
    if ((Test-Path $p) -and ($env:PATH -notlike "*$p*")) { $env:PATH = "$p;$env:PATH" }
}

function Invoke-Psql([string]$file) {
    # ก๊อปไฟล์เข้า container แล้ว psql -f — ไม่ส่งผ่าน stdin pipe ของ PowerShell
    # (pipe จะ re-encode ตาม console codepage ทำให้ภาษาไทยกลายเป็น ??? ตอน seed)
    # docker cp ก๊อปเป็น bytes ตรงๆ ไฟล์เป็น UTF-8 อยู่แล้ว psql อ่านถูกต้อง
    $name = Split-Path $file -Leaf
    docker compose cp $file "postgres:/tmp/$name"
    docker compose exec -T postgres psql -U aniwaku -d aniwaku -v ON_ERROR_STOP=1 -f "/tmp/$name"
}

switch ($Task) {
    'help' {
        @'
คำสั่งที่ใช้ได้:
  deps           ดึง dependency + ติดตั้ง goose
  up             เปิด Postgres (55432) + Redis (56379)
  down           ปิด container
  migrate-up     รัน migration ทั้งหมด
  migrate-down   ถอย migration ล่าสุด 1 ขั้น
  migrate-status ดูสถานะ migration
  seed           โหลดข้อมูลตัวอย่าง 24 เรื่อง (dev เท่านั้น)
  gen-seed       regenerate dev_seed.sql จาก scripts/gen_seed.ts
  run            รัน API ที่ :8080
  ingest         อ่าน drop job -> transcode HLS -> อัป MinIO -> บันทึก DB (ต้องมี ffmpeg)
  build          build เป็น bin/api.exe
  test           รัน test พร้อม coverage (-race ต้องมี gcc → ใช้ test-race บน CI)
  check          fmt + vet + build + test
'@
    }
    'deps' {
        go mod tidy
        go install github.com/pressly/goose/v3/cmd/goose@latest
    }
    'up' {
        docker compose up -d
        Write-Host 'รอ Postgres พร้อม...'
        for ($i = 0; $i -lt 30; $i++) {
            docker compose exec -T postgres pg_isready -U aniwaku 2>$null | Out-Null
            if ($LASTEXITCODE -eq 0) { Write-Host 'Postgres พร้อมแล้ว'; break }
            Start-Sleep -Seconds 1
        }
    }
    'down'           { docker compose down }
    'migrate-up'     { goose -dir db/migrations postgres $DbUrl up }
    'migrate-down'   { goose -dir db/migrations postgres $DbUrl down }
    'migrate-status' { goose -dir db/migrations postgres $DbUrl status }
    'seed'           { Invoke-Psql 'db/seeds/dev_seed.sql' }
    'gen-seed'       { node --experimental-strip-types scripts/gen_seed.ts | Out-File -FilePath 'db/seeds/dev_seed.sql' -Encoding utf8 }
    'run'            { go run ./cmd/api }
    'ingest'         { go run ./cmd/ingest }
    'build'          { go build -o bin/api.exe ./cmd/api }
    'test'           { go test ./... -cover }
    # -race ต้องมี gcc (CGO) — เครื่อง dev นี้ไม่มี ใช้บน CI ที่ติดตั้ง toolchain ไว้
    'test-race'      { $env:CGO_ENABLED = '1'; go test ./... -race -cover }
    'fmt'            { go fmt ./... }
    'vet'            { go vet ./... }
    'check' {
        go fmt ./...
        go vet ./...
        go build -o bin/api.exe ./cmd/api
        go test ./... -cover
    }
}
