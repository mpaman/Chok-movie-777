-- +goose Up
-- +goose StatementBegin

-- ═══════════════════════════════════════════════════════════════
-- Phase 4 — จ่ายเงินผ่าน Omise แบบ "ซื้อแพ็กตามช่วงเวลา" (ไม่ตัดบัตรอัตโนมัติ)
--
-- ทำไมไม่ใช้ recurring: PromptPay ตัดซ้ำอัตโนมัติไม่ได้ และคนไทยส่วนใหญ่จ่ายด้วย PromptPay
-- → ซื้อครั้งละ 1 เดือน/1 ปี แล้ว "ต่ออายุจากวันหมดเดิม" ถ้ายังไม่หมด (ไม่เสียวันที่จ่ายไปแล้ว)
-- ═══════════════════════════════════════════════════════════════

-- mock = ผู้ให้บริการจำลองตอน dev (ไม่มี key) — production ห้ามใช้ (config fail fast)
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_provider_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_provider_check
  CHECK (provider IN ('stripe','omise','mock'));

-- payments = การจ่ายแต่ละครั้ง (1 แถว = 1 charge ของ Omise)
-- ราคา/แพ็กถูก snapshot ไว้ตอนสร้าง — แก้ราคาแพ็กทีหลังไม่กระทบ charge ที่ค้างอยู่
CREATE TABLE payments (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id            uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id            uuid NOT NULL REFERENCES plans(id),
  provider           text NOT NULL CHECK (provider IN ('omise','mock')),
  provider_charge_id text,
  method             text NOT NULL CHECK (method IN ('card','promptpay')),
  amount_cents       integer NOT NULL CHECK (amount_cents > 0),
  currency           text NOT NULL,
  status             text NOT NULL DEFAULT 'PENDING'
                     CHECK (status IN ('PENDING','SUCCESSFUL','FAILED','EXPIRED')),
  failure_message    text,
  -- กันต่ออายุซ้ำ: ตั้งค่าครั้งเดียวตอนให้สิทธิ์ (webhook กับ polling อาจมาพร้อมกัน)
  fulfilled_at       timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_charge_id)
);
CREATE INDEX payments_user_idx ON payments (user_id, created_at DESC);

-- subscription ต่อผู้ใช้มีได้แถวเดียว (ซื้อซ้ำ = ต่ออายุแถวเดิม)
CREATE UNIQUE INDEX subscriptions_one_per_user ON subscriptions (user_id);

-- แพ็กเริ่มต้น — ราคาเป็นสตางค์ (Omise ใช้หน่วยย่อยสุด) · features = entitlement ที่จะได้
INSERT INTO plans (code, name, price_cents, currency, interval, features) VALUES
  ('PREMIUM_MONTHLY', 'Premium รายเดือน', 9900,  'THB', 'MONTH', '{"entitlements":["WATCH_HD","NO_ADS"]}'),
  ('PREMIUM_YEARLY',  'Premium รายปี',    99000, 'THB', 'YEAR',  '{"entitlements":["WATCH_HD","NO_ADS"]}')
ON CONFLICT (code) DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS payments;
DELETE FROM plans WHERE code IN ('PREMIUM_MONTHLY','PREMIUM_YEARLY')
  AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.plan_id = plans.id);
DROP INDEX IF EXISTS subscriptions_one_per_user;
ALTER TABLE subscriptions DROP CONSTRAINT subscriptions_provider_check;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_provider_check
  CHECK (provider IN ('stripe','omise'));
-- +goose StatementEnd
