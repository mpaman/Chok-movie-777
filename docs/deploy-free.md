# ANIWAKU — Deploy ฟรี (demo / portfolio)

> เป้าหมาย: เว็บออนไลน์ให้คนเปิดดูได้จริง งบ **$0** ระดับ demo (วิดีโอ 2–3 ตอน)
> Phase 3.5 (edge verify signed URL) ทำเสร็จแล้ว → prod เล่นวิดีโอได้แบบ signed จริง ไม่ต้องเปิด bucket public

## สถาปัตยกรรมฟรี

```
                         ┌────────────────────────────┐
  ผู้ใช้ ── https ──►  Cloudflare Workers (Frontend)   │  TanStack Start (SSR)
                         └──────────────┬─────────────┘
                                        │ server function (BFF)
                                        ▼
                         ┌────────────────────────────┐
                         │  Cloud Run (Go API)         │  scale-to-zero
                         └───────┬─────────────┬──────┘
                                 │             │ HMAC-sign เท่านั้น (ไม่แตะไฟล์)
                     DATABASE_URL│             │ ออก URL: {VIDEO_BASE_URL}/{key}?exp&sig
                                 ▼             ▼
                         ┌───────────┐   ┌────────────────────────────┐
                         │  Neon PG  │   │  Cloudflare Worker (media)  │ verify sig → อ่าน R2
                         └───────────┘   └──────────────┬─────────────┘
                                                        ▼
                                                 ┌────────────┐
                                                 │  R2 bucket │  egress ฟรี
                                                 └────────────┘
```

| ชั้น | บริการฟรี | โควตาฟรี | หมายเหตุ |
|---|---|---|---|
| Frontend | Cloudflare Workers | 100k req/วัน | target เดิมของโปรเจกต์ |
| Go API | Google Cloud Run | 2M req/เดือน + scale-to-zero | ไม่มีคนใช้ = ไม่จ่าย |
| DB | Neon Postgres | 0.5GB + autosuspend | |
| Video | Cloudflare R2 | 10GB + **egress ฟรี** | 10GB ≈ ไม่กี่ตอน (demo พอ) |
| Edge | Cloudflare Worker | 100k req/วัน | verify sig หน้า R2 |

> ⚠️ **แผนเดิมเขียน Fly.io — ไม่ฟรีจริงแล้ว** จึงใช้ Cloud Run แทน (scale-to-zero จริง)
> Upstash Redis ยังไม่ต้องใช้จนกว่าจะทำ Phase 4 (billing/rate-limit จริงจัง)

---

## 0) เตรียมก่อน (ครั้งเดียว)

**บัญชี:** Cloudflare · Neon (neon.tech) · Google Cloud (มี free trial + always-free Cloud Run)

**CLI:**
```powershell
npm i -g wrangler                              # Cloudflare
# gcloud: ติดตั้งจาก https://cloud.google.com/sdk/docs/install
go install github.com/pressly/goose/v3/cmd/goose@latest   # ถ้ายังไม่มี (มีจาก run.ps1 deps แล้ว)
```

**สร้าง secret 2 ตัว (เก็บไว้ให้ดี — ใช้หลายที่ ต้องตรงกัน):**
```powershell
# รันแล้ว copy ค่าเก็บไว้
[Convert]::ToBase64String((1..48 | % {Get-Random -Max 256}))   # = JWT_SECRET
[Convert]::ToBase64String((1..48 | % {Get-Random -Max 256}))   # = VIDEO_SIGNING_SECRET
```
- `JWT_SECRET` → ใช้เฉพาะ Cloud Run (Go)
- `VIDEO_SIGNING_SECRET` → ใช้ **ทั้ง Cloud Run และ media Worker ต้องเป๊ะเท่ากัน** (ไม่งั้น verify ไม่ผ่าน เล่นวิดีโอไม่ได้)

---

## 1) Neon — Postgres

1. neon.tech → New Project (region เลือกใกล้ Cloud Run เช่น Singapore)
2. copy **connection string** (`postgres://user:pass@ep-xxx.ap-southeast-1.aws.neon.tech/neondb?sslmode=require`)
3. รัน migration จากเครื่อง:
```powershell
$env:GOOSE_DRIVER="postgres"
$env:GOOSE_DBSTRING="<connection string จาก Neon>"
goose -dir db/migrations up
```
4. **ไม่ต้อง seed dev data** (24 เรื่อง mock) — prod จะ upload หนังจริงผ่าน `/admin` แทน
   - ถ้าอยากได้ genres/โครงเริ่มต้น ค่อยเลือก seed เฉพาะบางส่วน

---

## 2) R2 — เก็บวิดีโอ

```powershell
wrangler r2 bucket create aniwaku-media
```

**สร้าง S3 API token** (ให้ ingest อัปไฟล์ได้): Cloudflare Dashboard → R2 → **Manage R2 API Tokens** → Create → *Object Read & Write* เฉพาะ bucket `aniwaku-media`
- จดไว้: **Access Key ID**, **Secret Access Key**, **Account ID** (endpoint = `<accountid>.r2.cloudflarestorage.com`)

> R2 **ไม่ต้องเปิด public** — media Worker เป็นคนอ่านผ่าน binding แล้ว verify sig เอง

---

## 3) media Worker — edge verify (Phase 3.5)

```powershell
cd edge/media-worker
npm install
wrangler secret put VIDEO_SIGNING_SECRET      # วางค่า VIDEO_SIGNING_SECRET (ตัวเดียวกับข้อ 0)
wrangler deploy
```
- ได้ URL เช่น `https://aniwaku-media.<subdomain>.workers.dev` → **จดไว้เป็น `VIDEO_BASE_URL`**
- (ถ้ามีโดเมนเอง ค่อยผูก custom domain ให้ Worker ทีหลัง)

**ทดสอบเร็ว ๆ ว่า verify ทำงาน** (ควรได้ 403 เพราะไม่มี sig):
```powershell
curl.exe -i "https://aniwaku-media.<subdomain>.workers.dev/hls/x/SUB/master.m3u8"
# → HTTP/1.1 403  {"error":"ลิงก์ไม่มีลายเซ็น"}   ✅ ถูกแล้ว
```

---

## 4) Cloud Run — Go API

```powershell
# ตั้ง project + เปิด service ที่ต้องใช้ (ครั้งเดียว)
gcloud auth login
gcloud config set project <YOUR_GCP_PROJECT>
gcloud services enable run.googleapis.com cloudbuild.googleapis.com

# build จาก Dockerfile + deploy (Cloud Build สร้าง image ให้ ไม่ต้องมี Docker ในเครื่อง)
gcloud run deploy aniwaku-api `
  --source . `
  --region asia-southeast1 `
  --allow-unauthenticated `
  --port 8080 `
  --set-env-vars "APP_ENV=production" `
  --set-env-vars "DATABASE_URL=<Neon connection string>" `
  --set-env-vars "JWT_SECRET=<JWT_SECRET>" `
  --set-env-vars "VIDEO_SIGNING_SECRET=<VIDEO_SIGNING_SECRET>" `
  --set-env-vars "VIDEO_BASE_URL=https://aniwaku-media.<subdomain>.workers.dev" `
  --set-env-vars "CDN_BASE_URL=https://aniwaku-media.<subdomain>.workers.dev" `
  --set-env-vars "ALLOWED_ORIGINS=https://<frontend>.workers.dev"
```

> ค่า `ALLOWED_ORIGINS` ยังไม่รู้จน deploy FE เสร็จ (ข้อ 6) — ใส่ค่าชั่วคราวไปก่อนแล้วค่อย `gcloud run services update` ทีหลังได้

- ได้ URL เช่น `https://aniwaku-api-xxx.a.run.app` → **จดไว้เป็น API base ของ FE**

> 🔴 **prod ไม่มี dev-admin bootstrap** (โค้ด upsert admin ทำเฉพาะ `!production`) → ต้องสร้าง admin เอง:
> register ผ่านเว็บ 1 บัญชี แล้ว `UPDATE users SET role='ADMIN' WHERE email='<you>'` บน Neon (ยืนยันก่อนรัน)

---

## 5) นำหนังจริงขึ้น R2 — เลือก A หรือ B

> transcode (ffmpeg) กินทั้ง CPU และดิสก์ → เป็นตัวตัดสินว่าจะทำที่เครื่องเรา หรือบน Cloud Run

### ตัวเลือก A — ingest จากเครื่อง (แนะนำสำหรับ demo · ฟรีจริง · เชื่อถือได้)

ทำ transcode ที่เครื่องบ้าน (มี ffmpeg อยู่แล้ว) แล้วอัปผลลัพธ์ขึ้น R2 + เขียน DB prod:
```powershell
# วางไฟล์ drop job ที่ INGEST_DROP_DIR ตามปกติ (make_drop.py จาก jp2th-sub)
$env:APP_ENV="production"                       # ← สำคัญ: ข้าม MakePublicRead (R2 อยู่ private)
$env:DATABASE_URL="<Neon connection string>"
$env:STORAGE_ENDPOINT="<accountid>.r2.cloudflarestorage.com"
$env:STORAGE_ACCESS_KEY="<R2 Access Key ID>"
$env:STORAGE_SECRET_KEY="<R2 Secret Access Key>"
$env:STORAGE_BUCKET="aniwaku-media"
$env:STORAGE_USE_SSL="true"
$env:VIDEO_BASE_URL="https://aniwaku-media.<subdomain>.workers.dev"
$env:CDN_BASE_URL="https://aniwaku-media.<subdomain>.workers.dev"
go run ./cmd/ingest
```
- transcode + upload HLS/ซับ/ปก ขึ้น R2 + เขียน DB (Neon) เหมือน dev ต่างแค่ปลายทาง
- Cloud Run image เป็นตัวเบา (Dockerfile หลัก) → ประหยัด ไม่ต้องมี ffmpeg
- หน้าเว็บ `/admin` ยังใช้จัดการเรื่อง/ตอน (CRUD) ได้ปกติ — แค่ไม่ใช้ `/admin/import` อัปวิดีโอ

### ตัวเลือก B — อัปผ่านหน้าเว็บ `/admin/import` (สะดวก แต่มีเงื่อนไข)

ให้ Cloud Run transcode เอง — ต้องใช้ **image ที่มี ffmpeg** + flag พิเศษ:
```powershell
gcloud run deploy aniwaku-api `
  --source . --region asia-southeast1 --allow-unauthenticated --port 8080 `
  --no-cpu-throttling `              # ← งาน transcode รันหลังส่ง response (goroutine) ต้องมี CPU ตลอด
  --memory 2Gi `                     # ← /tmp เป็น tmpfs (อยู่ใน RAM) ต้องพอเก็บวิดีโอ+HLS ระหว่างแปลง
  --timeout 3600 `
  --set-env-vars "INGEST_DROP_DIR=/tmp/aniwaku-drop" `   # ← path ที่เขียนได้บน Cloud Run
  --set-env-vars "APP_ENV=production,DATABASE_URL=...,JWT_SECRET=...,VIDEO_SIGNING_SECRET=...,VIDEO_BASE_URL=...,CDN_BASE_URL=...,ALLOWED_ORIGINS=...,STORAGE_ENDPOINT=...,STORAGE_ACCESS_KEY=...,STORAGE_SECRET_KEY=...,STORAGE_BUCKET=aniwaku-media,STORAGE_USE_SSL=true"
```
> build ด้วย image ffmpeg: Cloud Build ใช้ `Dockerfile` ค่า default → ต้องบอกให้ใช้ `Dockerfile.ffmpeg`
> วิธีง่ายสุด: build+push เองแล้ว deploy ด้วย `--image` แทน `--source`:
> ```powershell
> gcloud builds submit --tag gcr.io/<PROJECT>/aniwaku-api-ffmpeg -f Dockerfile.ffmpeg .
> gcloud run deploy aniwaku-api --image gcr.io/<PROJECT>/aniwaku-api-ffmpeg --region asia-southeast1 ... (flag เหมือนบน)
> ```

**ข้อควรรู้ของตัวเลือก B (ตรงไปตรงมา):**
- `--no-cpu-throttling` = จ่าย CPU ตลอดช่วงที่ instance ยังอยู่ (ไม่ใช่เฉพาะตอนมี request) → **ไม่ฟรี 100%** แต่ระดับ demo (อัปนานๆ ที + instance ดับเองเมื่อ idle) ยังอยู่ในโควตา/ถูกมาก
- ต้องใช้ `STORAGE_*` env บน Cloud Run ด้วย (ตัวเลือก A ใช้เฉพาะตอน ingest จากเครื่อง)
- ⚠️ **งาน transcode ยัง async (goroutine หลัง 202)** — ถ้า instance โดน scale down กลางคันงานหลุด · คลิปยาวเสี่ยงกว่า · ถ้าจะเอาให้ชัวร์จริงต้องรื้อเป็น sync-within-request หรือแยก job queue (งานเพิ่ม — ดู "งานต่อยอด" ท้ายไฟล์)
- คลิปใหญ่กิน RAM (tmpfs) — 720p 24 นาทีอาจแตะ ~1GB ระหว่างแปลง → `--memory 2Gi` ขั้นต่ำ

> 💡 **สรุป**: demo/portfolio ใช้ **A** (ฟรี+นิ่ง) · อยากโชว์ว่าอัปผ่านเว็บได้ค่อยสลับ **B**

---

## 6) Frontend — Cloudflare Workers

`aniwaku-smooth-streams` (repo ต่อ Lovable — **ห้าม force push/rebase**)

1. ตั้ง env ให้ FE ชี้ API prod (ดู `.env`/`wrangler` ของ FE — ตัวแปร API base URL) = `https://aniwaku-api-xxx.a.run.app`
2. build + deploy:
```powershell
cd ../aniwaku-smooth-streams
bun run build          # หรือ npm run build (Nitro → .output)
wrangler deploy        # หรือ npx wrangler pages deploy ตาม config ที่ Lovable ตั้งไว้
```
3. ได้โดเมน FE เช่น `https://aniwaku.<subdomain>.workers.dev`

**ปิดวง CORS** (เอาโดเมน FE จริงไปใส่ 2 ที่):
```powershell
# Cloud Run
gcloud run services update aniwaku-api --region asia-southeast1 `
  --set-env-vars "ALLOWED_ORIGINS=https://aniwaku.<subdomain>.workers.dev"
# media Worker: แก้ ALLOWED_ORIGIN ใน edge/media-worker/wrangler.toml เป็นโดเมน FE แล้ว
cd ../Chok-movie-777/edge/media-worker; wrangler deploy
```

---

## 7) ตรวจหลัง deploy (checklist)

- [ ] `curl https://aniwaku-api-xxx.a.run.app/healthz` → ready
- [ ] เปิดเว็บ FE → register → login ได้ (cookie httpOnly ติด)
- [ ] `/admin` เข้าได้ด้วยบัญชี ADMIN (ที่ตั้ง role เอง)
- [ ] เปิดหน้า `/watch/<slug>` → player โหลด master.m3u8 (200) → variant + segment (200 ทุกตัว ผ่าน Worker)
- [ ] เปิด DevTools Network: ทุก request วิดีโอมี `?exp&sig` และได้ 200 (ไม่มี 403)
- [ ] ลองแก้ `sig` ใน URL มั่ว → ต้องได้ 403 (verify ทำงาน)
- [ ] ซับไทยขึ้น + สลับความละเอียดได้

---

## ข้อจำกัด / กับดัก prod (รู้ไว้ก่อนเจอ)

1. **R2 ฟรี 10GB** — HLS 720p ~300–500MB/ตอน 24 นาที → เก็บได้ ~20–30 ตอน demo · เกินแล้วจ่าย ~$0.015/GB/เดือน (egress ยังฟรี)
2. **Cloud Run cold start** — ไม่มีคนเข้าสักพัก request แรกช้า ~1–3 วิ (Go เร็ว ไม่หนักเท่า JVM) · ยอมรับได้สำหรับ demo
3. **Neon autosuspend** — DB หลับเมื่อไม่มี query → query แรกหลังหลับ +~0.5s
4. **transcode ผ่าน `/admin/import`** — image หลัก (distroless) ไม่มี ffmpeg → ใช้ไม่ได้ · ต้องสลับไป **ตัวเลือก B (ข้อ 5)** ด้วย `Dockerfile.ffmpeg` + flag `--no-cpu-throttling` · demo แนะนำ **ตัวเลือก A** (ingest จากเครื่อง) ฟรีและนิ่งกว่า
5. **admin รหัสเดาได้ต้องไม่มีใน prod** — ยืนยันแล้วว่า bootstrap ทำเฉพาะ non-production ✅ (ต้องตั้ง ADMIN เองตามข้อ 4)
6. **VIDEO_SIGNING_SECRET ต้องตรงกัน 3 ที่** (Cloud Run env + Worker secret + ตอน ingest) — ผิดตัวเดียว = 403 ทั้งเว็บ

---

## สรุป env ทั้งหมด (cheat sheet)

| ตัวแปร | Cloud Run (API) | media Worker | ingest (เครื่อง) | ค่า |
|---|:-:|:-:|:-:|---|
| `APP_ENV` | ✅ | | ✅ | `production` |
| `DATABASE_URL` | ✅ | | ✅ | Neon conn string |
| `JWT_SECRET` | ✅ | | | secret A |
| `VIDEO_SIGNING_SECRET` | ✅ | ✅ (secret) | | secret B (ตรงกันทุกที่) |
| `VIDEO_BASE_URL` | ✅ | | ✅ | Worker URL |
| `CDN_BASE_URL` | ✅ | | ✅ | Worker URL |
| `ALLOWED_ORIGINS` | ✅ | | | FE URL |
| `ALLOWED_ORIGIN` | | ✅ (wrangler.toml) | | FE URL |
| `STORAGE_*` | ✅ (เฉพาะตัวเลือก B) | | ✅ (ตัวเลือก A) | R2 endpoint/key/secret/bucket |

---

## งานต่อยอด (ถ้าจะไปเกิน demo)

- **web upload ให้ชัวร์**: รื้อ `admin.createIngest` จาก goroutine async → รอ transcode ใน request (sync, ภายใน `--timeout 3600`) หรือแยก **job queue + worker service** (Cloud Run job / Pub/Sub) → กัน job หลุดตอน instance scale down
- **เกิน 10GB**: R2 จ่ายตามใช้ (~$0.015/GB/เดือน, egress ยังฟรี)
- **โดเมนจริง**: ผูก custom domain ให้ทั้ง FE Worker, media Worker (`VIDEO_BASE_URL` เปลี่ยนเป็นโดเมนเรา), Cloud Run
- **Phase 4 billing**: เปิด `PLAYBACK_REQUIRED_FEATURE=WATCH_HD` + ต่อ Upstash Redis (rate-limit/entitlement cache)
