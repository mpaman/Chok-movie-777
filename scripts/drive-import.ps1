# นำเข้าวิดีโอจาก Google Drive -> drop job -> ingest (ใช้บนเครื่อง local เท่านั้น)
#
# flow: gdown โหลดลง inbox\<job>\raw\source.mp4 -> sha256 -> manifest.json -> .ready -> run.ps1 ingest
# ไม่ผ่าน make_drop.py เพราะตัวนั้นบังคับต้องมีซับ + copy ไฟล์ใหญ่ซ้ำอีกรอบ
#
# ต้องมี: python -m pip install gdown · ไฟล์บน Drive แชร์แบบ "Anyone with the link"
# ตอนปลายทาง (series + episode) ต้องมีใน DB ก่อน — ingest ไม่สร้างตอนให้
#
# ใช้:
#   .\scripts\drive-import.ps1 -FileId <id> -SeriesSlug adventurers-instructor -Episode 4
#   .\scripts\drive-import.ps1 -FileId <id> -SeriesSlug x -Episode 1 -ThVtt D:\subs\ep1.th.vtt -AudioLang ja
#   .\scripts\drive-import.ps1 ... -DryRun      # โหลด + สร้าง job แต่ยังไม่ ingest (ไม่เขียน .ready)
#   .\scripts\drive-import.ps1 ... -KeepSource  # ไม่ลบวิดีโอต้นฉบับใน done\ หลัง ingest สำเร็จ

param(
    [Parameter(Mandatory = $true)] [string]$FileId,
    [Parameter(Mandatory = $true)] [string]$SeriesSlug,
    [Parameter(Mandatory = $true)] [double]$Episode,
    [Nullable[int]]$Season = $null,
    [ValidateSet('SUB', 'DUB_TH', 'DUB_EN')] [string]$Kind = 'SUB',
    [string]$AudioLang = 'en',
    [string]$ThVtt,
    [string]$DropDir = 'D:\aniwaku-drop',
    [switch]$DryRun,
    [switch]$KeepSource
)

# Continue เหมือน run.ps1 — python/go เขียน progress ลง stderr แล้ว PS 5.1 ตีเป็น error
$ErrorActionPreference = 'Continue'
try {
    [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
    $env:PYTHONUTF8 = '1'
} catch {}

$backendDir = Split-Path $PSScriptRoot -Parent

function Fail([string]$msg) {
    Write-Host "[!] $msg" -ForegroundColor Red
    exit 1
}

# Drive file ID ใช้ได้แค่ตัวอักษร/ตัวเลข/-/_ — กันเอา URL ทั้งเส้นมาใส่ผิดช่อง
if ($FileId -notmatch '^[A-Za-z0-9_-]{20,}$') {
    Fail "FileId ไม่ถูกรูปแบบ: ใส่แค่ ID (ส่วนหลัง /file/d/) ไม่ใช่ URL ทั้งเส้น"
}
if ($ThVtt -and -not (Test-Path $ThVtt)) { Fail "ไม่พบไฟล์ซับ: $ThVtt" }

$seasonTag = if ($null -eq $Season) { '' } else { "s$Season" }
$jobName = "$SeriesSlug-${seasonTag}e$Episode-drive"
$jobDir = Join-Path $DropDir "inbox\$jobName"
if (Test-Path $jobDir) { Fail "job นี้มีอยู่แล้ว: $jobDir (ลบก่อนถ้าจะทำซ้ำ)" }

$rawDir = Join-Path $jobDir 'raw'
New-Item -ItemType Directory -Force $rawDir | Out-Null
$sourcePath = Join-Path $rawDir 'source.mp4'

# ── 1) โหลดจาก Drive — gdown จัดการหน้า "ไฟล์ใหญ่เกินสแกนไวรัส" ให้เอง ──
Write-Host "[1/4] โหลดจาก Drive ($FileId) -> $sourcePath"
python -m gdown $FileId -O $sourcePath
if ($LASTEXITCODE -ne 0 -or -not (Test-Path $sourcePath)) {
    Remove-Item -Recurse -Force $jobDir -ErrorAction SilentlyContinue
    Fail "โหลดไม่สำเร็จ — เช็คว่าไฟล์แชร์แบบ Anyone with the link และยังไม่ติด quota ของ Drive"
}
$sizeMb = [math]::Round((Get-Item $sourcePath).Length / 1MB)
Write-Host "      ได้ไฟล์ $sizeMb MB"

# ── 2) checksum — ตรงกับ video_assets.source_checksum (กัน transcode ซ้ำ) ──
Write-Host "[2/4] คำนวณ sha256..."
$checksum = (Get-FileHash -Algorithm SHA256 $sourcePath).Hash.ToLower()

# ── 3) manifest.json (schema v1 ตาม docs/ingest-contract.md) ──
$subtitles = @()
if ($ThVtt) {
    $subsDir = Join-Path $jobDir 'subs'
    New-Item -ItemType Directory -Force $subsDir | Out-Null
    Copy-Item $ThVtt (Join-Path $subsDir 'th.vtt')
    $subtitles += [ordered]@{ locale = 'th'; label = 'ไทย'; file = 'subs/th.vtt'; format = 'vtt'; isDefault = $true }
}
$manifest = [ordered]@{
    schemaVersion = 1
    target        = [ordered]@{ seriesSlug = $SeriesSlug; seasonNumber = $Season; episodeNumber = $Episode }
    source        = [ordered]@{ file = 'raw/source.mp4'; checksumSha256 = $checksum; audioLang = $AudioLang }
    assets        = @([ordered]@{ kind = $Kind; subtitles = $subtitles })
}
# -Depth ต้องพอถึง subtitles (ชั้นที่ 4) · เขียน UTF-8 ไม่มี BOM เพื่อให้ Go json.Unmarshal อ่านได้
$json = $manifest | ConvertTo-Json -Depth 6
[System.IO.File]::WriteAllText((Join-Path $jobDir 'manifest.json'), $json, (New-Object System.Text.UTF8Encoding $false))
Write-Host "[3/4] เขียน manifest.json แล้ว"

if ($DryRun) {
    Write-Host "[dry-run] job พร้อมที่ $jobDir แต่ยังไม่เขียน .ready (ingest จะไม่หยิบ)" -ForegroundColor Yellow
    Write-Host "          ingest จริง: New-Item '$jobDir\.ready' แล้ว .\run.ps1 ingest"
    exit 0
}

# .ready เขียนท้ายสุด — ingest หยิบเฉพาะ job ที่มีธงนี้
New-Item -ItemType File (Join-Path $jobDir '.ready') | Out-Null

# ── 4) ingest ──
Write-Host "[4/4] ingest (transcode HLS ใช้เวลาหลายนาที)..."
Push-Location $backendDir
try { & .\run.ps1 ingest } finally { Pop-Location }

$doneRaw = Join-Path $DropDir "done\$jobName\raw"
if (Test-Path $doneRaw) {
    if (-not $KeepSource) {
        Remove-Item -Recurse -Force $doneRaw
        Write-Host "เสร็จ — ลบวิดีโอต้นฉบับใน done\ แล้ว (HLS อยู่ใน MinIO)" -ForegroundColor Green
    } else {
        Write-Host "เสร็จ — เก็บต้นฉบับไว้ที่ $doneRaw" -ForegroundColor Green
    }
} else {
    Write-Host "ingest ไม่สำเร็จ — ดู log ด้านบน และโฟลเดอร์ $DropDir\failed\$jobName" -ForegroundColor Red
    exit 1
}
