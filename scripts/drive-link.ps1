# ผูกไฟล์ Google Drive เข้ากับตอน — เล่นตรงจาก Drive ผ่าน /v1/stream/gdrive (ไม่โหลด ไม่ transcode ไม่เก็บในเครื่อง)
#
# ทำ: ffprobe อ่านความยาว/ความสูงจาก Drive (ดึงแค่ header ไม่กี่ MB)
#     -> แทนที่ video_assets ของ (ตอน, kind) ด้วยแถว provider=GDRIVE ใน transaction เดียว
#
# ต้องมี: migration 00003 · ไฟล์แชร์แบบ "Anyone with the link" · ตอนปลายทางมีใน DB แล้ว
#
# ใช้:
#   .\scripts\drive-link.ps1 -FileId <id> -SeriesSlug cn -Episode 1
#   .\scripts\drive-link.ps1 -FileId <id> -SeriesSlug cn -Episode 1 -DryRun   # แสดง SQL ไม่รัน

param(
    [Parameter(Mandatory = $true)] [string]$FileId,
    [Parameter(Mandatory = $true)] [string]$SeriesSlug,
    [Parameter(Mandatory = $true)] [double]$Episode,
    [ValidateSet('SUB', 'DUB_TH', 'DUB_EN')] [string]$Kind = 'SUB',
    [string]$Container = 'aniwaku-postgres',
    [switch]$DryRun
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}

function Fail([string]$msg) {
    Write-Host "[!] $msg" -ForegroundColor Red
    exit 1
}

# ค่าพวกนี้ไปอยู่ใน SQL — validate ให้แน่นก่อน (ไม่มี parameter binding ผ่าน psql -f)
if ($FileId -notmatch '^[A-Za-z0-9_-]{20,}$') { Fail "FileId ไม่ถูกรูปแบบ (ใส่แค่ ID ไม่ใช่ URL)" }
if ($SeriesSlug -notmatch '^[a-z0-9-]+$') { Fail "SeriesSlug ต้องเป็น a-z 0-9 - เท่านั้น" }

# ── 1) อ่าน metadata จาก Drive ──
$url = "https://drive.usercontent.google.com/download?export=download&confirm=t&id=$FileId"
$probe = ffprobe -v error -select_streams v:0 -show_entries stream=height:format=duration -of json $url 2>$null | ConvertFrom-Json
if (-not $probe -or -not $probe.format.duration) {
    Fail "ffprobe อ่านไฟล์จาก Drive ไม่ได้ — เช็คการแชร์ / quota / ว่าเป็นวิดีโอจริง"
}
$duration = [int][math]::Round([double]$probe.format.duration)
$height = [int]$probe.streams[0].height
Write-Host "[1/2] $FileId -> ${duration}s, ${height}p"

# ── 2) เขียน DB ──
$num = $Episode.ToString([Globalization.CultureInfo]::InvariantCulture)
$sql = @"
\set ON_ERROR_STOP on
BEGIN;
CREATE TEMP TABLE target ON COMMIT DROP AS
  SELECT e.id FROM episodes e JOIN series s ON s.id = e.series_id
  WHERE s.slug = '$SeriesSlug' AND e.number = $num AND e.season_id IS NULL;
DO `$`$ BEGIN
  IF (SELECT count(*) FROM target) <> 1 THEN
    RAISE EXCEPTION 'ไม่พบตอน $SeriesSlug ep $num (สร้างตอนก่อน)';
  END IF;
END `$`$;
DELETE FROM video_assets WHERE episode_id = (SELECT id FROM target) AND kind = '$Kind';
INSERT INTO video_assets (episode_id, kind, status, provider, provider_asset_id, manifest_key, duration_sec, renditions)
  SELECT id, '$Kind', 'READY', 'GDRIVE', '$FileId', 'gdrive/$FileId', $duration, '[{"height": $height, "bitrate": 0}]'::jsonb
  FROM target;
UPDATE episodes SET duration_sec = $duration, updated_at = now() WHERE id = (SELECT id FROM target);
COMMIT;
"@

if ($DryRun) {
    Write-Host $sql
    exit 0
}

# ส่งผ่านไฟล์ + docker cp ไม่ใช่ stdin pipe — pipe ของ PowerShell re-encode ภาษาไทยพัง
$tmp = [IO.Path]::GetTempFileName()
[IO.File]::WriteAllText($tmp, $sql, (New-Object Text.UTF8Encoding $false))
docker cp $tmp "${Container}:/tmp/drive-link.sql" | Out-Null
docker exec $Container psql -U aniwaku -d aniwaku -q -f /tmp/drive-link.sql
$code = $LASTEXITCODE
Remove-Item $tmp
if ($code -ne 0) { Fail "เขียน DB ไม่สำเร็จ ($SeriesSlug ep $num)" }
Write-Host "[2/2] ผูก $SeriesSlug ep $num กับ Drive แล้ว" -ForegroundColor Green
