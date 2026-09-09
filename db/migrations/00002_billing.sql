-- +goose Up
-- +goose StatementBegin

-- ═══════════════════════════════════════════════════════════════
-- Billing — ใช้จริงใน Phase 4 แต่สร้าง schema ไว้ก่อนเพราะ entitlements
-- ถูกอ้างจาก playback ตั้งแต่ Phase 3 (เช็คสิทธิ์ก่อนออก signed URL)
-- ═══════════════════════════════════════════════════════════════

CREATE TABLE plans (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code        text UNIQUE NOT NULL,          -- FREE | PREMIUM_MONTHLY | PREMIUM_YEARLY
  name        text NOT NULL,
  price_cents integer NOT NULL DEFAULT 0,
  currency    text NOT NULL DEFAULT 'THB',
  interval    text CHECK (interval IN ('MONTH','YEAR')),
  features    jsonb NOT NULL DEFAULT '{}'::jsonb,
  is_active   boolean NOT NULL DEFAULT true
);

CREATE TABLE subscriptions (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id              uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id              uuid NOT NULL REFERENCES plans(id),
  provider             text NOT NULL CHECK (provider IN ('stripe','omise')),
  provider_sub_id      text NOT NULL,
  status               text NOT NULL
                       CHECK (status IN ('ACTIVE','PAST_DUE','CANCELED','TRIALING')),
  current_period_end   timestamptz NOT NULL,
  cancel_at_period_end boolean NOT NULL DEFAULT false,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_sub_id)
);

-- cache สิทธิ์ไว้แยก เพื่อให้ playback เช็คสิทธิ์ได้ด้วย query เดียว
-- ไม่ต้อง join subscriptions + plans ทุกครั้งที่กดเล่นวิดีโอ
CREATE TABLE entitlements (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  feature    text NOT NULL,          -- WATCH_HD | WATCH_4K | NO_ADS | DOWNLOAD
  expires_at timestamptz,            -- NULL = ไม่มีวันหมดอายุ
  source     text NOT NULL,          -- subscription id หรือ 'MANUAL'
  PRIMARY KEY (user_id, feature)
);

-- webhook จาก payment provider ยิงซ้ำได้เสมอ (at-least-once delivery)
-- UNIQUE บน provider_event_id คือสิ่งที่กันไม่ให้ตัดเงิน/ต่ออายุซ้ำ
CREATE TABLE payment_events (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  provider          text NOT NULL,
  provider_event_id text NOT NULL,
  event_type        text NOT NULL,
  payload           jsonb NOT NULL,
  processed_at      timestamptz,
  error_message     text,
  received_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_event_id)
);

CREATE INDEX subscriptions_user_idx   ON subscriptions (user_id) WHERE status = 'ACTIVE';
-- ไม่ใส่ WHERE expires_at > now() เพราะ now() ไม่ IMMUTABLE — Postgres ปฏิเสธใน index predicate
CREATE INDEX entitlements_active_idx  ON entitlements (user_id, expires_at);
CREATE INDEX payment_unprocessed_idx  ON payment_events (received_at) WHERE processed_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS payment_events, entitlements, subscriptions, plans CASCADE;
-- +goose StatementEnd
