-- ไฟล์วิดีโอตัวอย่างสำหรับ dev เท่านั้น
--
-- ใช้สตรีม HLS สาธารณะที่เจ้าของเปิดให้ใช้ทดสอบได้:
--   - Mux test stream (มี ABR หลายชั้น)
--   - Big Buck Bunny (Blender Foundation, Creative Commons Attribution 3.0)
-- ไม่ใช่คอนเทนต์อนิเมะจริง — มีไว้พิสูจน์ว่า pipeline playback ทำงานเท่านั้น
--
-- provider = 'R2_HLS' แต่ manifest_key เก็บเป็น URL เต็ม
-- service จะข้ามการเซ็น URL ให้เองเมื่อเจอค่าที่ขึ้นต้นด้วย http (ดู playback.IsAbsoluteURL)
--
-- ใส่ให้ 3 ตอนแรกของ nightfall-blade: ตอน 1 มีทั้งซับและพากย์ไทย (ทดสอบปุ่มสลับ)
--                                      ตอน 2-3 มีแค่ซับ

BEGIN;

WITH target AS (
  SELECT e.id, e.number
  FROM episodes e JOIN series s ON s.id = e.series_id
  WHERE s.slug = 'nightfall-blade' AND e.number IN (1, 2, 3)
)
INSERT INTO video_assets (episode_id, kind, status, provider, manifest_key, duration_sec, renditions)
SELECT
  t.id,
  'SUB',
  'READY',
  'R2_HLS',
  'https://stream.mux.com/v69RSHhFelSm4701snP22dYz2jICy4E4FUyk02rW4gxRM.m3u8',
  1440,
  '[{"height":360,"bitrate":800000},{"height":720,"bitrate":2500000},{"height":1080,"bitrate":5000000}]'::jsonb
FROM target t
ON CONFLICT DO NOTHING;

-- พากย์ไทยเฉพาะตอนแรก เพื่อทดสอบว่า UI แสดงปุ่มสลับเฉพาะตอนที่มีจริง
WITH target AS (
  SELECT e.id
  FROM episodes e JOIN series s ON s.id = e.series_id
  WHERE s.slug = 'nightfall-blade' AND e.number = 1
)
INSERT INTO video_assets (episode_id, kind, status, provider, manifest_key, duration_sec, renditions)
SELECT
  t.id,
  'DUB_TH',
  'READY',
  'R2_HLS',
  'https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8',
  1440,
  '[{"height":480,"bitrate":1200000},{"height":720,"bitrate":2500000}]'::jsonb
FROM target t
ON CONFLICT DO NOTHING;

-- ตอนที่ 4 ตั้งใจให้ค้างสถานะ TRANSCODING เพื่อทดสอบว่า API ไม่ปล่อยไฟล์ที่ยังไม่พร้อม
WITH target AS (
  SELECT e.id
  FROM episodes e JOIN series s ON s.id = e.series_id
  WHERE s.slug = 'nightfall-blade' AND e.number = 4
)
INSERT INTO video_assets (episode_id, kind, status, provider, manifest_key, duration_sec)
SELECT t.id, 'SUB', 'TRANSCODING', 'R2_HLS', 'hls/pending/master.m3u8', 1440
FROM target t
ON CONFLICT DO NOTHING;

-- คำบรรยายตัวอย่าง (ผูกกับ asset ซับของตอนแรก)
WITH sub_asset AS (
  SELECT v.id
  FROM video_assets v
  JOIN episodes e ON e.id = v.episode_id
  JOIN series s   ON s.id = e.series_id
  WHERE s.slug = 'nightfall-blade' AND e.number = 1 AND v.kind = 'SUB'
  LIMIT 1
)
INSERT INTO subtitles (video_asset_id, locale, label, format, object_key, is_default)
SELECT id, 'th', 'ไทย', 'vtt', 'subtitles/nightfall-blade/1-th.vtt', true FROM sub_asset
UNION ALL
SELECT id, 'en', 'English', 'vtt', 'subtitles/nightfall-blade/1-en.vtt', false FROM sub_asset
ON CONFLICT DO NOTHING;

COMMIT;
