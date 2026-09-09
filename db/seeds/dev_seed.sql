-- ไฟล์นี้ generate จาก scripts/gen_seed.ts — อย่าแก้ด้วยมือ
-- ใช้เฉพาะ dev/staging เท่านั้น ห้ามรันบน production
BEGIN;

INSERT INTO studios (slug, name) VALUES
  ('studio-kagami', 'Studio Kagami'),
  ('aurora-works', 'Aurora Works'),
  ('pixelwave', 'PixelWave'),
  ('nine-tails-anime', 'Nine Tails Anime'),
  ('studio-hoshi', 'Studio Hoshi')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO genres (slug, name_th, name_en) VALUES
  ('action', 'แอ็คชั่น', 'Action'),
  ('fantasy', 'แฟนตาซี', 'Fantasy'),
  ('romance', 'โรแมนซ์', 'Romance'),
  ('comedy', 'คอมเมดี้', 'Comedy'),
  ('drama', 'ดราม่า', 'Drama'),
  ('sci-fi', 'ไซไฟ', 'Sci-Fi'),
  ('horror', 'สยองขวัญ', 'Horror'),
  ('sports', 'กีฬา', 'Sports'),
  ('slice-of-life', 'ชีวิตประจำวัน', 'Slice of Life'),
  ('isekai', 'อิเซไก', 'Isekai'),
  ('mecha', 'เมคา', 'Mecha'),
  ('mystery', 'ลึกลับ', 'Mystery')
ON CONFLICT (slug) DO NOTHING;

-- ดาบพิฆาตรัตติกาล (Nightfall Blade)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('nightfall-blade', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'studio-kagami'),
          12, 24, 'PG13', 1, '11:30'::time,
          7.2, 107, 990,
          'https://picsum.photos/seed/aniwaku1/400/600',
          'https://picsum.photos/seed/aniwakuwide1/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ดาบพิฆาตรัตติกาล', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Nightfall Blade', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'nightfall-blade' AND g.slug = 'action'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'nightfall-blade' AND g.slug = 'comedy'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide1/640/360',
       now() - ((12 - n) * interval '7 day'),
       CASE WHEN n <= 12 THEN now() - ((12 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'nightfall-blade'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- เมืองลอยฟ้าอะซูเรีย (Azuria Skycity)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('azuria-skycity', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'aurora-works'),
          18, 24, 'PG13', 2, '13:00'::time,
          8.2, 114, 980,
          'https://picsum.photos/seed/aniwaku2/400/600',
          'https://picsum.photos/seed/aniwakuwide2/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'เมืองลอยฟ้าอะซูเรีย', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Azuria Skycity', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'azuria-skycity' AND g.slug = 'fantasy'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'azuria-skycity' AND g.slug = 'slice-of-life'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide2/640/360',
       now() - ((2 - n) * interval '7 day'),
       CASE WHEN n <= 2 THEN now() - ((2 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'azuria-skycity'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- บันทึกนักเวทย์เงา (Chronicle of the Shadow Mage)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('chronicle-of-the-shadow-mage', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'pixelwave'),
          24, 24, 'PG13', 3, '14:15'::time,
          9.2, 121, 970,
          'https://picsum.photos/seed/aniwaku3/400/600',
          'https://picsum.photos/seed/aniwakuwide3/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'บันทึกนักเวทย์เงา', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Chronicle of the Shadow Mage', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'chronicle-of-the-shadow-mage' AND g.slug = 'romance'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'chronicle-of-the-shadow-mage' AND g.slug = 'fantasy'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide3/640/360',
       now() - ((3 - n) * interval '7 day'),
       CASE WHEN n <= 3 THEN now() - ((3 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'chronicle-of-the-shadow-mage'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- หัวใจเหล็กกล้า (Steelheart Rondo)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('steelheart-rondo', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'nine-tails-anime'),
          30, 24, 'PG13', 4, '15:30'::time,
          7.5, 128, 960,
          'https://picsum.photos/seed/aniwaku4/400/600',
          'https://picsum.photos/seed/aniwakuwide4/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'หัวใจเหล็กกล้า', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Steelheart Rondo', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'steelheart-rondo' AND g.slug = 'comedy'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'steelheart-rondo' AND g.slug = 'horror'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide4/640/360',
       now() - ((30 - n) * interval '7 day'),
       CASE WHEN n <= 30 THEN now() - ((30 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'steelheart-rondo'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ฤดูร้อนที่ไม่มีวันจบ (The Endless Summer)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('the-endless-summer', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'studio-hoshi'),
          12, 24, 'PG13', 5, '16:45'::time,
          8.5, 135, 950,
          'https://picsum.photos/seed/aniwaku5/400/600',
          'https://picsum.photos/seed/aniwakuwide5/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ฤดูร้อนที่ไม่มีวันจบ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'The Endless Summer', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-endless-summer' AND g.slug = 'drama'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-endless-summer' AND g.slug = 'mystery'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide5/640/360',
       now() - ((5 - n) * interval '7 day'),
       CASE WHEN n <= 5 THEN now() - ((5 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'the-endless-summer'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ผู้พิทักษ์ประตูมิติ (Gatekeeper Zero)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('gatekeeper-zero', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'studio-kagami'),
          18, 24, 'PG13', 6, '10:00'::time,
          9.5, 142, 940,
          'https://picsum.photos/seed/aniwaku6/400/600',
          'https://picsum.photos/seed/aniwakuwide6/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ผู้พิทักษ์ประตูมิติ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Gatekeeper Zero', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'gatekeeper-zero' AND g.slug = 'sci-fi'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'gatekeeper-zero' AND g.slug = 'drama'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide6/640/360',
       now() - ((6 - n) * interval '7 day'),
       CASE WHEN n <= 6 THEN now() - ((6 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'gatekeeper-zero'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ราชันแห่งดวงดาว (Monarch of Stars)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('monarch-of-stars', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'aurora-works'),
          24, 24, 'PG13', 0, '11:30'::time,
          7.8, 149, 930,
          'https://picsum.photos/seed/aniwaku7/400/600',
          'https://picsum.photos/seed/aniwakuwide7/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ราชันแห่งดวงดาว', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Monarch of Stars', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'monarch-of-stars' AND g.slug = 'horror'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'monarch-of-stars' AND g.slug = 'isekai'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide7/640/360',
       now() - ((24 - n) * interval '7 day'),
       CASE WHEN n <= 24 THEN now() - ((24 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'monarch-of-stars'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- คาเฟ่ปลายซอย (Café at the Alley's End)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('cafe-at-the-alleys-end', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'pixelwave'),
          30, 24, 'PG13', 1, '13:00'::time,
          8.8, 156, 920,
          'https://picsum.photos/seed/aniwaku8/400/600',
          'https://picsum.photos/seed/aniwakuwide8/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'คาเฟ่ปลายซอย', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Café at the Alley''s End', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'cafe-at-the-alleys-end' AND g.slug = 'sports'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'cafe-at-the-alleys-end' AND g.slug = 'romance'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide8/640/360',
       now() - ((8 - n) * interval '7 day'),
       CASE WHEN n <= 8 THEN now() - ((8 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'cafe-at-the-alleys-end'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- สงครามเมคาสีคราม (Cobalt Mecha War)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('cobalt-mecha-war', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'nine-tails-anime'),
          12, 24, 'PG13', 2, '14:15'::time,
          9.8, 163, 910,
          'https://picsum.photos/seed/aniwaku9/400/600',
          'https://picsum.photos/seed/aniwakuwide9/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'สงครามเมคาสีคราม', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Cobalt Mecha War', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'cobalt-mecha-war' AND g.slug = 'slice-of-life'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'cobalt-mecha-war' AND g.slug = 'sports'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide9/640/360',
       now() - ((9 - n) * interval '7 day'),
       CASE WHEN n <= 9 THEN now() - ((9 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'cobalt-mecha-war'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- เสียงเรียกจากท้องทะเล (Call of the Deep Tide)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('call-of-the-deep-tide', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'studio-hoshi'),
          18, 24, 'PG13', 3, '15:30'::time,
          8.1, 170, 900,
          'https://picsum.photos/seed/aniwaku10/400/600',
          'https://picsum.photos/seed/aniwakuwide10/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'เสียงเรียกจากท้องทะเล', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Call of the Deep Tide', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'call-of-the-deep-tide' AND g.slug = 'isekai'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'call-of-the-deep-tide' AND g.slug = 'action'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide10/640/360',
       now() - ((18 - n) * interval '7 day'),
       CASE WHEN n <= 18 THEN now() - ((18 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'call-of-the-deep-tide'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- โรงเรียนนักล่าปีศาจ (Demon Hunter Academy)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('demon-hunter-academy', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'studio-kagami'),
          24, 24, 'PG13', 4, '16:45'::time,
          9.1, 177, 890,
          'https://picsum.photos/seed/aniwaku11/400/600',
          'https://picsum.photos/seed/aniwakuwide11/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'โรงเรียนนักล่าปีศาจ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Demon Hunter Academy', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'demon-hunter-academy' AND g.slug = 'mecha'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'demon-hunter-academy' AND g.slug = 'sci-fi'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide11/640/360',
       now() - ((11 - n) * interval '7 day'),
       CASE WHEN n <= 11 THEN now() - ((11 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'demon-hunter-academy'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- วันที่ฝนไม่เคยหยุด (The Rain Never Stops)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('the-rain-never-stops', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'aurora-works'),
          30, 24, 'PG13', 5, '10:00'::time,
          7.4, 184, 880,
          'https://picsum.photos/seed/aniwaku12/400/600',
          'https://picsum.photos/seed/aniwakuwide12/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'วันที่ฝนไม่เคยหยุด', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'The Rain Never Stops', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-rain-never-stops' AND g.slug = 'mystery'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-rain-never-stops' AND g.slug = 'mecha'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide12/640/360',
       now() - ((12 - n) * interval '7 day'),
       CASE WHEN n <= 12 THEN now() - ((12 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'the-rain-never-stops'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- นักดาบพเนจรแห่งเอลเดน (Wandering Sword of Elden)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('wandering-sword-of-elden', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'pixelwave'),
          12, 24, 'PG13', 6, '11:30'::time,
          8.4, 191, 870,
          'https://picsum.photos/seed/aniwaku13/400/600',
          'https://picsum.photos/seed/aniwakuwide13/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'นักดาบพเนจรแห่งเอลเดน', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Wandering Sword of Elden', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'wandering-sword-of-elden' AND g.slug = 'action'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'wandering-sword-of-elden' AND g.slug = 'comedy'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide13/640/360',
       now() - ((12 - n) * interval '7 day'),
       CASE WHEN n <= 12 THEN now() - ((12 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'wandering-sword-of-elden'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ห้องเรียนลับชั้นเจ็ด (The Seventh Floor Classroom)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('the-seventh-floor-classroom', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'nine-tails-anime'),
          18, 24, 'PG13', 0, '13:00'::time,
          9.4, 198, 860,
          'https://picsum.photos/seed/aniwaku14/400/600',
          'https://picsum.photos/seed/aniwakuwide14/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ห้องเรียนลับชั้นเจ็ด', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'The Seventh Floor Classroom', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-seventh-floor-classroom' AND g.slug = 'fantasy'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-seventh-floor-classroom' AND g.slug = 'slice-of-life'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide14/640/360',
       now() - ((14 - n) * interval '7 day'),
       CASE WHEN n <= 14 THEN now() - ((14 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'the-seventh-floor-classroom'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ตำนานหมาป่าเงิน (Legend of the Silver Wolf)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('legend-of-the-silver-wolf', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'studio-hoshi'),
          24, 24, 'PG13', 1, '14:15'::time,
          7.7, 205, 850,
          'https://picsum.photos/seed/aniwaku15/400/600',
          'https://picsum.photos/seed/aniwakuwide15/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ตำนานหมาป่าเงิน', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Legend of the Silver Wolf', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'legend-of-the-silver-wolf' AND g.slug = 'romance'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'legend-of-the-silver-wolf' AND g.slug = 'fantasy'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide15/640/360',
       now() - ((15 - n) * interval '7 day'),
       CASE WHEN n <= 15 THEN now() - ((15 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'legend-of-the-silver-wolf'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- โลกอีกใบของฉัน (My Other World)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('my-other-world', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'studio-kagami'),
          30, 24, 'PG13', 2, '15:30'::time,
          8.7, 212, 840,
          'https://picsum.photos/seed/aniwaku16/400/600',
          'https://picsum.photos/seed/aniwakuwide16/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'โลกอีกใบของฉัน', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'My Other World', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'my-other-world' AND g.slug = 'comedy'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'my-other-world' AND g.slug = 'horror'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide16/640/360',
       now() - ((30 - n) * interval '7 day'),
       CASE WHEN n <= 30 THEN now() - ((30 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'my-other-world'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- กีฬาสีฤดูใบไม้ผลิ (Spring Field Days)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('spring-field-days', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'aurora-works'),
          12, 24, 'PG13', 3, '16:45'::time,
          9.7, 219, 830,
          'https://picsum.photos/seed/aniwaku17/400/600',
          'https://picsum.photos/seed/aniwakuwide17/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'กีฬาสีฤดูใบไม้ผลิ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Spring Field Days', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'spring-field-days' AND g.slug = 'drama'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'spring-field-days' AND g.slug = 'mystery'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide17/640/360',
       now() - ((5 - n) * interval '7 day'),
       CASE WHEN n <= 5 THEN now() - ((5 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'spring-field-days'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- เจ้าหญิงแห่งเถ้าถ่าน (Princess of Ashes)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('princess-of-ashes', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'pixelwave'),
          18, 24, 'PG13', 4, '10:00'::time,
          8, 226, 820,
          'https://picsum.photos/seed/aniwaku18/400/600',
          'https://picsum.photos/seed/aniwakuwide18/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'เจ้าหญิงแห่งเถ้าถ่าน', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Princess of Ashes', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'princess-of-ashes' AND g.slug = 'sci-fi'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'princess-of-ashes' AND g.slug = 'drama'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide18/640/360',
       now() - ((18 - n) * interval '7 day'),
       CASE WHEN n <= 18 THEN now() - ((18 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'princess-of-ashes'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- รหัสลับดวงจันทร์ (Lunar Cipher)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('lunar-cipher', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'nine-tails-anime'),
          24, 24, 'PG13', 5, '11:30'::time,
          9, 233, 810,
          'https://picsum.photos/seed/aniwaku19/400/600',
          'https://picsum.photos/seed/aniwakuwide19/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'รหัสลับดวงจันทร์', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Lunar Cipher', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'lunar-cipher' AND g.slug = 'horror'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'lunar-cipher' AND g.slug = 'isekai'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide19/640/360',
       now() - ((24 - n) * interval '7 day'),
       CASE WHEN n <= 24 THEN now() - ((24 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'lunar-cipher'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ร้านซ่อมความทรงจำ (The Memory Repair Shop)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('the-memory-repair-shop', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'studio-hoshi'),
          30, 24, 'PG13', 6, '13:00'::time,
          7.3, 240, 800,
          'https://picsum.photos/seed/aniwaku20/400/600',
          'https://picsum.photos/seed/aniwakuwide20/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ร้านซ่อมความทรงจำ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'The Memory Repair Shop', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-memory-repair-shop' AND g.slug = 'sports'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-memory-repair-shop' AND g.slug = 'romance'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide20/640/360',
       now() - ((20 - n) * interval '7 day'),
       CASE WHEN n <= 20 THEN now() - ((20 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'the-memory-repair-shop'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ปีศาจในสวนดอกไม้ (Demon in the Flower Garden)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('demon-in-the-flower-garden', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'studio-kagami'),
          12, 24, 'PG13', 0, '14:15'::time,
          8.3, 247, 790,
          'https://picsum.photos/seed/aniwaku21/400/600',
          'https://picsum.photos/seed/aniwakuwide21/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ปีศาจในสวนดอกไม้', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Demon in the Flower Garden', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'demon-in-the-flower-garden' AND g.slug = 'slice-of-life'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'demon-in-the-flower-garden' AND g.slug = 'sports'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide21/640/360',
       now() - ((9 - n) * interval '7 day'),
       CASE WHEN n <= 9 THEN now() - ((9 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 12) AS n
WHERE s.slug = 'demon-in-the-flower-garden'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ทัพเรือเหนือเมฆ (Fleet Above the Clouds)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('fleet-above-the-clouds', 'TV', 'FINISHED', 2024,
          (SELECT id FROM studios WHERE slug = 'aurora-works'),
          18, 24, 'PG13', 1, '15:30'::time,
          9.3, 254, 780,
          'https://picsum.photos/seed/aniwaku22/400/600',
          'https://picsum.photos/seed/aniwakuwide22/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ทัพเรือเหนือเมฆ', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Fleet Above the Clouds', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'fleet-above-the-clouds' AND g.slug = 'isekai'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'fleet-above-the-clouds' AND g.slug = 'action'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide22/640/360',
       now() - ((18 - n) * interval '7 day'),
       CASE WHEN n <= 18 THEN now() - ((18 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 18) AS n
WHERE s.slug = 'fleet-above-the-clouds'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- ครูฝึกนักผจญภัย (Adventurer's Instructor)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('adventurers-instructor', 'TV', 'AIRING', 2025,
          (SELECT id FROM studios WHERE slug = 'pixelwave'),
          24, 24, 'PG13', 2, '16:45'::time,
          7.6, 261, 770,
          'https://picsum.photos/seed/aniwaku23/400/600',
          'https://picsum.photos/seed/aniwakuwide23/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'ครูฝึกนักผจญภัย', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'Adventurer''s Instructor', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'adventurers-instructor' AND g.slug = 'mecha'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'adventurers-instructor' AND g.slug = 'sci-fi'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide23/640/360',
       now() - ((23 - n) * interval '7 day'),
       CASE WHEN n <= 23 THEN now() - ((23 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 24) AS n
WHERE s.slug = 'adventurers-instructor'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

-- คืนที่ดาวร่วงหล่น (The Night Stars Fell)
WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES ('the-night-stars-fell', 'TV', 'AIRING', 2026,
          (SELECT id FROM studios WHERE slug = 'nine-tails-anime'),
          30, 24, 'PG13', 3, '10:00'::time,
          8.6, 268, 760,
          'https://picsum.photos/seed/aniwaku24/400/600',
          'https://picsum.photos/seed/aniwakuwide24/1600/600', now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', 'คืนที่ดาวร่วงหล่น', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
UNION ALL
SELECT id, 'en', 'The Night Stars Fell', 'เรื่องราวการผจญภัยของกลุ่มตัวละครที่ต้องเผชิญหน้ากับความลับที่ถูกซ่อนไว้มานานนับศตวรรษ ท่ามกลางมิตรภาพ การสูญเสีย และการค้นหาความหมายของคำว่าบ้าน' FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-night-stars-fell' AND g.slug = 'mystery'
ON CONFLICT DO NOTHING;
INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = 'the-night-stars-fell' AND g.slug = 'mecha'
ON CONFLICT DO NOTHING;
INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide24/640/360',
       now() - ((24 - n) * interval '7 day'),
       CASE WHEN n <= 24 THEN now() - ((24 - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, 30) AS n
WHERE s.slug = 'the-night-stars-fell'
ON CONFLICT (series_id, season_id, number) DO NOTHING;

COMMIT;
