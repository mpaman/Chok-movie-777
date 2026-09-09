-- +goose Up
-- +goose StatementBegin

-- ═══════════════════════════════════════════════════════════════
-- ANIWAKU — schema เริ่มต้น
--
-- หลักการออกแบบ:
-- 1. slug คือ identity ถาวรของหน้าในสายตา Google — ห้ามเปลี่ยนหลัง launch
-- 2. ชื่อเรื่องแยกเป็นตาราง translations เพราะจะขายหลายภาษา (เพิ่มภาษา = INSERT ไม่ใช่ ALTER)
-- 3. video_assets แยกจาก episodes เพราะ 1 ตอนมีหลายไฟล์ (ซับ/พากย์/หลาย provider)
--    และทำให้ย้าย provider (Cloudflare Stream -> self-host HLS) ได้โดยไม่ migrate ทั้งระบบ
-- 4. published_at IS NULL = draft — public API ต้อง filter ออกทุก query
-- ═══════════════════════════════════════════════════════════════

CREATE EXTENSION IF NOT EXISTS "pgcrypto";   -- gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS "citext";     -- email case-insensitive
CREATE EXTENSION IF NOT EXISTS "pg_trgm";    -- ค้นหาชื่อเรื่องภาษาไทย (tsvector ตัดคำไทยไม่ได้)

-- ─────────────────────── Catalog ───────────────────────

CREATE TABLE studios (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug       text UNIQUE NOT NULL,
  name       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE genres (
  id      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug    text UNIQUE NOT NULL,
  name_th text NOT NULL,
  name_en text NOT NULL
);

CREATE TABLE series (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug           text UNIQUE NOT NULL,
  type           text NOT NULL DEFAULT 'TV'
                 CHECK (type IN ('TV','MOVIE','OVA','ONA','SPECIAL')),
  status         text NOT NULL
                 CHECK (status IN ('AIRING','FINISHED','UPCOMING','HIATUS')),
  season_year    smallint,
  season         text CHECK (season IN ('WINTER','SPRING','SUMMER','FALL')),
  studio_id      uuid REFERENCES studios(id) ON DELETE SET NULL,
  total_episodes smallint,
  duration_min   smallint,
  age_rating     text CHECK (age_rating IN ('G','PG','PG13','R17','R18')),

  -- ตารางฉาย: เก็บเป็น UTC เสมอ แล้วแปลง timezone ที่ client
  -- (ถ้าเก็บเวลาไทยตรงๆ พอขยายไปต่างประเทศจะพังทันที)
  air_day        smallint CHECK (air_day BETWEEN 0 AND 6),  -- 0=อาทิตย์
  air_time_utc   time,

  score          numeric(3,1) CHECK (score >= 0 AND score <= 10),
  score_count    integer NOT NULL DEFAULT 0,
  popularity     integer NOT NULL DEFAULT 0,

  poster_key     text,       -- R2 object key ไม่ใช่ full URL (เปลี่ยน CDN ได้โดยไม่แก้ข้อมูล)
  banner_key     text,
  trailer_url    text,

  anilist_id     integer UNIQUE,   -- sync metadata อัตโนมัติจาก AniList
  mal_id         integer UNIQUE,

  published_at   timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE series_translations (
  series_id uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  locale    text NOT NULL,      -- th | en | ja | ja-romaji | zh
  title     text NOT NULL,
  synopsis  text,
  PRIMARY KEY (series_id, locale)
);

CREATE TABLE series_genres (
  series_id uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  genre_id  uuid NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
  PRIMARY KEY (series_id, genre_id)
);

CREATE TABLE seasons (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  series_id     uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  number        smallint NOT NULL,
  title         text,
  episode_count smallint,
  UNIQUE (series_id, number)
);

CREATE TABLE episodes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  series_id     uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  season_id     uuid REFERENCES seasons(id) ON DELETE SET NULL,
  -- numeric ไม่ใช่ integer เพราะอนิเมะมีตอน 7.5 (recap / special) จริง
  number        numeric(6,1) NOT NULL,
  title_th      text,
  title_en      text,
  synopsis      text,
  duration_sec  integer,
  thumbnail_key text,
  air_date      timestamptz,
  published_at  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  -- NULLS NOT DISTINCT (Postgres 15+) จำเป็นเพราะซีรีส์ที่ไม่มี season จะมี season_id = NULL
  -- ถ้าใช้ UNIQUE ธรรมดา Postgres ถือว่า NULL != NULL แปลว่าใส่ตอนซ้ำได้ไม่จำกัด
  -- และ ON CONFLICT (series_id, season_id, number) จะหา index ไม่เจอ
  UNIQUE NULLS NOT DISTINCT (series_id, season_id, number)
);

-- ─────────────────────── Video ───────────────────────

CREATE TABLE video_assets (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  episode_id        uuid NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  kind              text NOT NULL CHECK (kind IN ('SUB','DUB_TH','DUB_EN')),
  status            text NOT NULL DEFAULT 'PENDING'
                    CHECK (status IN ('PENDING','TRANSCODING','READY','FAILED')),
  provider          text NOT NULL CHECK (provider IN ('R2_HLS','CF_STREAM','MUX')),
  provider_asset_id text,
  manifest_key      text,        -- hls/{episode_id}/{asset_id}/master.m3u8
  drm_key_id        text,
  duration_sec      integer,
  renditions        jsonb,       -- [{"height":1080,"bitrate":5000000}]
  source_checksum   text,        -- กัน ingest ไฟล์เดิมซ้ำ
  error_message     text,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE subtitles (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  video_asset_id uuid NOT NULL REFERENCES video_assets(id) ON DELETE CASCADE,
  locale         text NOT NULL,
  label          text NOT NULL,
  format         text NOT NULL DEFAULT 'vtt' CHECK (format IN ('vtt','srt','ass')),
  object_key     text NOT NULL,
  is_default     boolean NOT NULL DEFAULT false
);

-- ─────────────────────── Users ───────────────────────

CREATE TABLE users (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email             citext UNIQUE NOT NULL,
  password_hash     text,                    -- NULL = OAuth อย่างเดียว
  display_name      text NOT NULL,
  avatar_key        text,
  locale            text NOT NULL DEFAULT 'th',
  role              text NOT NULL DEFAULT 'USER' CHECK (role IN ('USER','MOD','ADMIN')),
  email_verified_at timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id            uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  -- เก็บ hash เท่านั้น — ถ้า DB หลุด token ที่ยังไม่หมดอายุต้องใช้ไม่ได้
  refresh_token_hash text NOT NULL,
  user_agent         text,
  ip_hash            text,                   -- hash ไม่เก็บ IP ดิบ (PDPA)
  expires_at         timestamptz NOT NULL,
  revoked_at         timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE watch_progress (
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  episode_id   uuid NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  position_sec integer NOT NULL CHECK (position_sec >= 0),
  duration_sec integer NOT NULL CHECK (duration_sec > 0),
  completed_at timestamptz,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, episode_id)
);

CREATE TABLE watchlist (
  user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  series_id uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  status    text NOT NULL DEFAULT 'PLAN'
            CHECK (status IN ('PLAN','WATCHING','COMPLETED','DROPPED')),
  added_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, series_id)
);

CREATE TABLE ratings (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  series_id  uuid NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  score      smallint NOT NULL CHECK (score BETWEEN 1 AND 10),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, series_id)
);

CREATE TABLE comments (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  series_id  uuid REFERENCES series(id) ON DELETE CASCADE,
  episode_id uuid REFERENCES episodes(id) ON DELETE CASCADE,
  parent_id  uuid REFERENCES comments(id) ON DELETE CASCADE,
  body       text NOT NULL,
  status     text NOT NULL DEFAULT 'VISIBLE'
             CHECK (status IN ('VISIBLE','HIDDEN','DELETED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (series_id IS NOT NULL OR episode_id IS NOT NULL)
);

-- ─────────────────────── Indexes ───────────────────────
-- partial index บน published_at: public query ทุกตัวมี WHERE published_at IS NOT NULL อยู่แล้ว
-- ทำให้ index เล็กลงและไม่กิน draft ที่ยังไม่เผยแพร่

CREATE INDEX series_published_idx  ON series (published_at DESC) WHERE published_at IS NOT NULL;
CREATE INDEX series_score_idx      ON series (score DESC NULLS LAST) WHERE published_at IS NOT NULL;
CREATE INDEX series_popularity_idx ON series (popularity DESC) WHERE published_at IS NOT NULL;
CREATE INDEX series_season_idx     ON series (season_year, season);
CREATE INDEX series_airday_idx     ON series (air_day) WHERE status = 'AIRING';

-- ค้นชื่อเรื่องด้วย trigram — รองรับภาษาไทยที่ไม่มีเว้นวรรคระหว่างคำ
-- (ถ้าโตกว่านี้ให้ย้ายไป Meilisearch/Typesense ซึ่ง tokenize ไทยได้ดีกว่ามาก)
CREATE INDEX series_title_trgm_idx ON series_translations USING gin (title gin_trgm_ops);

CREATE INDEX episodes_series_idx   ON episodes (series_id, number);
CREATE INDEX video_ready_idx       ON video_assets (episode_id, kind) WHERE status = 'READY';
CREATE INDEX progress_recent_idx   ON watch_progress (user_id, updated_at DESC);
CREATE INDEX comments_series_idx   ON comments (series_id, created_at DESC) WHERE status = 'VISIBLE';
CREATE INDEX sessions_user_idx     ON sessions (user_id) WHERE revoked_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS comments, ratings, watchlist, watch_progress, sessions, users,
  subtitles, video_assets, episodes, seasons, series_genres, series_translations,
  series, genres, studios CASCADE;
-- +goose StatementEnd
