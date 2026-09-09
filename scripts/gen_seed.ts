/**
 * แปลง mock data ของ frontend (src/data/anime.ts) เป็น SQL seed สำหรับ dev
 *
 * รัน: node --experimental-strip-types scripts/gen_seed.ts > db/seeds/dev_seed.sql
 *
 * ทำไมต้อง generate ไม่เขียนมือ: mock ฝั่ง frontend เป็น deterministic
 * (สร้างจาก index) ถ้าเขียน SQL มือแล้ววันหลัง mock เปลี่ยน ข้อมูลสองฝั่งจะไม่ตรงกัน
 */
import { ANIME, GENRES, DAYS, slugify } from "../../aniwaku-smooth-streams/src/data/anime.ts";

const q = (s: string) => "'" + s.replace(/'/g, "''") + "'";
const out: string[] = [];

out.push(`-- ไฟล์นี้ generate จาก scripts/gen_seed.ts — อย่าแก้ด้วยมือ`);
out.push(`-- ใช้เฉพาะ dev/staging เท่านั้น ห้ามรันบน production`);
out.push(`BEGIN;`);
out.push(``);

// ── studios ──
const studios = [...new Set(ANIME.map((a) => a.studio))];
out.push(`INSERT INTO studios (slug, name) VALUES`);
out.push(
  studios.map((s) => `  (${q(slugify(s))}, ${q(s)})`).join(",\n") +
    `\nON CONFLICT (slug) DO NOTHING;`,
);
out.push(``);

// ── genres ──
// name_en ยังไม่มีใน mock — ใช้ slug ที่ transliterate ไว้ก่อน แล้วให้ทีมแก้ทีหลัง
const GENRE_EN: Record<string, string> = {
  "แอ็คชั่น": "Action", "แฟนตาซี": "Fantasy", "โรแมนซ์": "Romance",
  "คอมเมดี้": "Comedy", "ดราม่า": "Drama", "ไซไฟ": "Sci-Fi",
  "สยองขวัญ": "Horror", "กีฬา": "Sports", "ชีวิตประจำวัน": "Slice of Life",
  "อิเซไก": "Isekai", "เมคา": "Mecha", "ลึกลับ": "Mystery",
};
out.push(`INSERT INTO genres (slug, name_th, name_en) VALUES`);
out.push(
  GENRES.map((g) => {
    const en = GENRE_EN[g] ?? g;
    return `  (${q(slugify(en))}, ${q(g)}, ${q(en)})`;
  }).join(",\n") + `\nON CONFLICT (slug) DO NOTHING;`,
);
out.push(``);

// ── series + translations + genres + episodes ──
const dayIndex: Record<string, number> = { sun: 0, mon: 1, tue: 2, wed: 3, thu: 4, fri: 5, sat: 6 };

for (const a of ANIME) {
  const status = a.status === "กำลังฉาย" ? "AIRING" : "FINISHED";
  const day = dayIndex[a.day] ?? "NULL";
  // mock เก็บ airTime เป็นเวลาไทย — schema เก็บ UTC จึงลบ 7 ชั่วโมง
  const [hh, mm] = a.airTime.split(":").map(Number);
  const utcHour = (((hh ?? 0) - 7) + 24) % 24;
  const airUtc = `${String(utcHour).padStart(2, "0")}:${String(mm ?? 0).padStart(2, "0")}`;

  out.push(`-- ${a.title} (${a.titleEn})`);
  out.push(`WITH s AS (
  INSERT INTO series (slug, type, status, season_year, studio_id, total_episodes,
                      duration_min, age_rating, air_day, air_time_utc, score, score_count,
                      popularity, poster_key, banner_key, published_at)
  VALUES (${q(a.slug)}, 'TV', ${q(status)}, ${a.year},
          (SELECT id FROM studios WHERE slug = ${q(slugify(a.studio))}),
          ${a.episodes}, 24, 'PG13', ${day}, ${q(airUtc)}::time,
          ${a.score}, ${100 + a.seed * 7}, ${1000 - a.seed * 10},
          ${q(`https://picsum.photos/seed/aniwaku${a.seed}/400/600`)},
          ${q(`https://picsum.photos/seed/aniwakuwide${a.seed}/1600/600`)}, now())
  ON CONFLICT (slug) DO UPDATE SET updated_at = now()
  RETURNING id
)
INSERT INTO series_translations (series_id, locale, title, synopsis)
SELECT id, 'th', ${q(a.title)}, ${q(a.synopsis)} FROM s
UNION ALL
SELECT id, 'en', ${q(a.titleEn)}, ${q(a.synopsis)} FROM s
ON CONFLICT (series_id, locale) DO UPDATE SET title = EXCLUDED.title;`);

  for (const g of a.genres) {
    const en = GENRE_EN[g] ?? g;
    out.push(`INSERT INTO series_genres (series_id, genre_id)
SELECT s.id, g.id FROM series s, genres g
WHERE s.slug = ${q(a.slug)} AND g.slug = ${q(slugify(en))}
ON CONFLICT DO NOTHING;`);
  }

  // ตอน: เผยแพร่ถึง latestEp เท่านั้น ที่เหลือเป็น draft (published_at NULL)
  // เพื่อให้ทดสอบได้ว่า API กรอง draft ออกจริง
  out.push(`INSERT INTO episodes (series_id, number, title_th, title_en, duration_sec, thumbnail_key, air_date, published_at)
SELECT s.id, n::numeric,
       'ตอนที่ ' || n, 'Episode ' || n,
       1440, 'https://picsum.photos/seed/aniwakuwide${a.seed}/640/360',
       now() - ((${a.latestEp} - n) * interval '7 day'),
       CASE WHEN n <= ${a.latestEp} THEN now() - ((${a.latestEp} - n) * interval '7 day') ELSE NULL END
FROM series s, generate_series(1, ${a.episodes}) AS n
WHERE s.slug = ${q(a.slug)}
ON CONFLICT (series_id, season_id, number) DO NOTHING;`);
  out.push(``);
}

out.push(`COMMIT;`);
console.log(out.join("\n"));
