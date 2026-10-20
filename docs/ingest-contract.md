# ANIWAKU Ingest Contract — jp2th-sub → aniwaku (Phase 3.x)

> สัญญาการส่งของระหว่าง 2 โปรเจกต์ที่แยกกัน:
> - **jp2th-sub** (Python) = โรงงานทำซับ: เสียงญี่ปุ่น → whisper → Google แปล → `.vtt` ไทย
> - **aniwaku** (Go + TanStack) = เว็บสตรีมมิง: transcode HLS + เสิร์ฟให้คนดู
>
> 2 โปรเจกต์ **ไม่รู้จักกันตรงๆ** — เชื่อมกันหลวมๆ ผ่าน **drop folder + manifest.json** เท่านั้น
> (jp2th-sub ไม่ต้องต่อ Postgres/S3 · aniwaku ไม่ต้องรู้ว่าซับมาจากไหน)
>
> โหมดที่เลือก: **Softsub (WebVTT)** — ซับแยกไฟล์ คนดูเปิด/ปิด/เปลี่ยนภาษาได้ ไม่ burn ติดภาพ

---

## 1. ขอบเขต — ใครทำอะไร

```
[วิดีโอดิบ ja]                         jp2th-sub (Python)
      │                                     │
      │  ─────────────────────────────────► │  whisper ถอด + Google แปล
      │                                     ▼
      │                          ทำ th.vtt / ja.vtt / en.vtt
      │                                     │
      ▼                                     ▼
   วางลง drop/inbox/{job}/  ◄──── เขียน manifest.json + คัดลอกไฟล์
      │
      ▼
  aniwaku `run.ps1 ingest`  ── อ่าน manifest ──►  ffmpeg → HLS (หลาย bitrate)
      │                                              │
      │                                              ▼
      │                                       อัปขึ้น MinIO/R2
      ▼                                              │
  INSERT video_assets + subtitles  ◄────────────────┘
      │
      ▼
  playback.Ticket() (มีอยู่แล้ว) → signed URL → hls.js เล่น + ซ้อนซับ
```

**เส้นแบ่งความรับผิดชอบ:**
- jp2th-sub ทำ **ซับอย่างเดียว** (ไม่ transcode วิดีโอ, ไม่ burn) — output = ไฟล์ `.vtt`
- aniwaku ทำ **วิดีโอ (transcode HLS) + เก็บ + เสิร์ฟ** ทั้งหมด
- วิดีโอดิบที่ส่งเข้า ingest = **ไม่มีซับติด** (เสียงญี่ปุ่นเดิม) — ซับไปซ้อนตอนเล่นด้วย vtt track

---

## 2. Drop folder layout

Path (เครื่องบ้าน — **อยู่นอก OneDrive** กันไฟล์แตกเงียบ; ดู overview ข้อ 6):
`D:\aniwaku-drop\`  (ตั้งค่าผ่าน env `INGEST_DROP_DIR`)

```
aniwaku-drop/
├── inbox/                         # jp2th-sub / operator วางของใหม่ที่นี่
│   └── naruto-s1e01/              # 1 โฟลเดอร์ = 1 job = 1 ตอน
│       ├── manifest.json          # หัวใจของ contract (ดู §3)
│       ├── raw/
│       │   └── source.mkv         # วิดีโอดิบ ไม่มีซับติด
│       └── subs/
│           ├── th.vtt             # จาก jp2th-sub
│           └── ja.vtt             # (ออปชัน) ซับญี่ปุ่นต้นฉบับ
│
├── processing/                    # ingest ย้าย job มาที่นี่ระหว่างทำ (กันรันซ้อน)
├── done/                          # สำเร็จ → ย้ายมา (เก็บ manifest.json ไว้ audit, ลบ raw ได้)
└── failed/                        # ล้มเหลว → ย้ายมา + เขียน error.log ข้างใน
```

**กฎ:**
- 1 โฟลเดอร์ใน `inbox/` = 1 ตอน ชื่อโฟลเดอร์เป็น slug อ่านออก (ไม่ใช่ identity จริง — identity อยู่ใน manifest)
- ingest หยิบเฉพาะโฟลเดอร์ที่ **มี `manifest.json` ครบ** เท่านั้น (กันหยิบตอนที่ยังก๊อปไฟล์ไม่เสร็จ — หรือใช้ไฟล์ธง `.ready`)
- ไฟล์ path ใน manifest = **relative ต่อโฟลเดอร์ job** เสมอ

---

## 3. manifest.json schema (v1)

```jsonc
{
  "schemaVersion": 1,

  // ── ระบุตอนปลายทาง (map ไป episodes: UNIQUE series_id+season+number) ──
  "target": {
    "seriesSlug":    "naruto",   // series.slug — identity ถาวร (กติกา overview ข้อ 1)
    "seasonNumber":  1,
    "episodeNumber": 1
  },

  // ── วิดีโอต้นฉบับ ──
  "source": {
    "file":           "raw/source.mkv",   // relative ต่อโฟลเดอร์ job
    "checksumSha256": "9f2c...ab",         // → video_assets.source_checksum (กัน ingest ซ้ำ)
    "audioLang":      "ja"                  // ภาษาเสียงในไฟล์ (ใช้ตั้ง label/kind)
  },

  // ── asset การเล่น 1 ตัว = 1 แถวใน video_assets ──
  // Softsub: 1 asset (kind=SUB) แนบ subtitle หลายภาษาได้ ไม่ต้องมีหลาย asset
  "assets": [
    {
      "kind": "SUB",              // SUB | DUB_TH | DUB_EN  (ตรง CHECK ใน video_assets)
      "subtitles": [
        {
          "locale":    "th",       // subtitles.locale
          "label":     "ไทย",      // subtitles.label (ข้อความบนปุ่มเลือกซับ)
          "file":      "subs/th.vtt",
          "format":    "vtt",      // vtt | srt | ass (CHECK) — ใช้ vtt เสมอสำหรับ web
          "isDefault": true         // subtitles.is_default — เปิดค่าเริ่มต้น 1 อันเท่านั้น
        },
        {
          "locale":    "ja",
          "label":     "日本語",
          "file":      "subs/ja.vtt",
          "format":    "vtt",
          "isDefault": false
        }
      ]
    }
  ]
}
```

### 3.1 การ map ลง DB (ingest ทำอัตโนมัติ)

| manifest | ลงตาราง/คอลัมน์ | หมายเหตุ |
|---|---|---|
| `target.*` | resolve → `episodes.id` | หา episode จาก seriesSlug+season+number; ไม่เจอ = job FAILED |
| `source.checksumSha256` | `video_assets.source_checksum` | ถ้ามี checksum นี้ + READY อยู่แล้ว → **skip ingest ซ้ำ** |
| `assets[].kind` | `video_assets.kind` | |
| (ingest สร้างเอง) | `video_assets.provider = 'R2_HLS'` | dev = MinIO, prod = R2 — provider เดียวกัน |
| (ffmpeg สร้าง) | `video_assets.manifest_key = hls/{episode_id}/{asset_id}/master.m3u8` | เก็บ **object key ไม่เก็บ full URL** (กติกา overview ข้อ 3) |
| (ffmpeg สร้าง) | `video_assets.renditions` (jsonb) | `[{"height":720,"bitrate":2500000}, ...]` |
| (ffprobe) | `video_assets.duration_sec` | |
| `subtitles[].*` | 1 แถวใน `subtitles` ต่อภาษา | `object_key = subs/{episode_id}/{asset_id}/{locale}.vtt` |

### 3.2 Object key convention ใน storage bucket

```
hls/{episode_id}/{asset_id}/master.m3u8      ← video_assets.manifest_key
hls/{episode_id}/{asset_id}/720p/index.m3u8
hls/{episode_id}/{asset_id}/720p/seg_000.ts
subs/{episode_id}/{asset_id}/th.vtt          ← subtitles.object_key
subs/{episode_id}/{asset_id}/ja.vtt
```
ใช้ `episode_id`/`asset_id` (uuid) เป็น key ไม่ใช้ slug → เปลี่ยน slug ไม่กระทบไฟล์ที่อัปแล้ว

---

## 4. Task breakdown — Phase 3.x

### 3.1 Storage (aniwaku) — ทำก่อน เพราะทุกอย่างต่อจากนี้
- [ ] เพิ่ม service `minio` ใน docker-compose (host port `59000` API / `59001` console — เลี่ยงชนแบบ Postgres 55432); volume mount ไป `D:\aniwaku-media` **นอก OneDrive**
- [ ] เพิ่ม `run.ps1` task: `minio-up` / สร้าง bucket `aniwaku-media` (public-read ใน dev)
- [ ] Go storage client (`internal/platform/storage/`) — อัปไฟล์ขึ้น S3-compatible (ใช้ `minio-go` หรือ `aws-sdk-go-v2`, dep เดียว)
- [ ] set `.env`: `VIDEO_BASE_URL=http://localhost:59000/aniwaku-media` + `VIDEO_SIGNING_SECRET=<random>` → signed URL เล่นได้ทันที (MinIO เมิน `?exp&sig`)
- [ ] verify: อัปไฟล์ทดสอบ → เปิด signed URL ใน browser ได้จริง

### 3.2 jp2th-sub — เพิ่ม output .vtt + เตรียม drop
- [ ] เพิ่มฟังก์ชันเขียน `.vtt` (SRT→VTT: header `WEBVTT` + เวลาใช้ `.` แทน `,`) — ~15 บรรทัด ต่อยอดจาก `format_timestamp`
- [ ] เพิ่ม `--vtt` flag ใน `jp2th_sub.py` / `translate_srt.py`
- [ ] (ออปชัน) สคริปต์ `make_drop.py`: รับ วิดีโอ + episode target → สร้างโฟลเดอร์ `inbox/{job}/` + คัด raw + subs + gen `manifest.json` + คำนวณ sha256
- [ ] ⚠️ ไม่ทำ burn-in — วิดีโอที่ส่งเข้า drop ต้องไม่มีซับติด

### 3.3 aniwaku ingest — งานหลัก
- [ ] `run.ps1 ingest` (หรือ `cmd/ingest/`): scan `inbox/` หา job ที่มี manifest
- [ ] validate manifest (schemaVersion, target มีจริง, ไฟล์ครบ) — fail fast ย้ายไป `failed/`
- [ ] idempotency: เช็ค `source_checksum` — ถ้า READY แล้ว skip
- [ ] ffprobe → duration; ffmpeg → HLS ABR ladder (เริ่ม 720p/480p/360p, H.264 ก่อน) segment ~6s
- [ ] อัป HLS + vtt ขึ้น storage ตาม key convention (§3.2)
- [ ] INSERT `video_assets` (status PENDING→TRANSCODING→READY) + `subtitles` ในทรานแซกชันเดียว
- [ ] ล้มเหลว → `status=FAILED` + `error_message` + ย้าย job ไป `failed/`
- [ ] ⚠️ **INSERT ลง DB = ต้อง confirm กับ Man ก่อนรันจริง** (แม้เป็น dev Postgres ที่ re-seed ได้ — กติกา global ข้อ 5)

### 3.4 Frontend player — เติมส่วนแสดงซับ
- [ ] ตรวจ `VideoPlayer.tsx` ว่าอ่าน `ticket.sources[].subtitles[]` แล้ว render เป็น track ใน hls.js/`<track>` หรือยัง
- [ ] ปุ่มเลือกซับ (ปิด/ไทย/日本語) + จำค่าที่เลือก
- [ ] เปลี่ยนความหมายปุ่มเลือกเซิร์ฟเวอร์เดิม (ANIWAKU-1/SAKURA/KIWI) → **เลือกซับ/พากย์** ตาม `kind` (overview หมายเหตุท้าย)

### 3.5 (prod — ไว้ทีหลัง) edge verify
- [ ] Cloudflare Worker/nginx ตรวจ `sig`+`exp` ก่อน proxy R2 (dev ข้ามได้)
- [ ] ผูกลายเซ็นกับ user/IP (daily 09-12 next item)

---

## 5. ลำดับแนะนำ

`3.1 storage` → `3.2 jp2th vtt` → ทำ **1 ตอนจริงตั้งแต่ต้นจนจบ** (end-to-end) ด้วย `3.3 ingest` → `3.4 player`
อย่าทำครบทุกตอนก่อน — ดัน 1 ตอนให้เล่นได้บนเว็บพร้อมซับไทยก่อน แล้วค่อยขยาย

## 6. Definition of Done (Phase 3.x)
เปิด `http://localhost:5199/watch/{slug}` → กดเล่น → HLS สตรีมจาก MinIO ผ่าน signed URL → เห็นซับไทยซ้อน → กดปิด/สลับเป็นซับญี่ปุ่นได้
