/*
 * ANIWAKU media edge — Cloudflare Worker หน้า R2 (Phase 3.5)
 *
 * หน้าที่: ตรวจลายเซ็นของ signed URL ที่ Go ออก แล้วเสิร์ฟไฟล์วิดีโอจาก R2
 *
 * ทำไมต้องมี Worker ตัวนี้ (ไม่เปิด bucket public แบบ dev):
 *   Go เซ็นแค่ URL ของ master.m3u8 เท่านั้น (playback/signer.go)
 *   แต่ hls.js จะไล่โหลด 0/index.m3u8 แล้ว 0/seg_000.ts ต่อ ซึ่งเป็น relative
 *   → พอ resolve relative แล้ว query ?exp&sig หลุดหาย → ไม่มีลายเซ็นติดไป
 *   Worker จึง "rewrite" ทุกบรรทัดลูกใน .m3u8 ให้เติม ?exp&sig ที่ re-sign ใหม่
 *   (ใช้ exp เดิม) ก่อนส่งกลับ → sub-request ทุกตัวมีลายเซ็นครบ
 *
 * ความเข้ากันกับ Go (ต้องตรงเป๊ะ — playback/signer.go):
 *   message = `${objectKey}\n${expUnix}`   (objectKey ไม่มี slash นำหน้า)
 *   sig     = base64url( HMAC-SHA256(VIDEO_SIGNING_SECRET, message) )  ไม่มี padding
 *
 * env ที่ต้องตั้ง (ดู wrangler.toml):
 *   VIDEO_SIGNING_SECRET  (secret)  — ต้องเป็นค่าเดียวกับฝั่ง Go เป๊ะ
 *   ALLOWED_ORIGIN        (var)     — origin ของ frontend เช่น https://aniwaku.pages.dev ("*" = ทุก origin)
 *   MEDIA                 (r2 binding) — bucket วิดีโอ (aniwaku-media)
 */

const M3U8_CT = "application/vnd.apple.mpegurl";

export default {
  async fetch(request, env) {
    const origin = env.ALLOWED_ORIGIN || "*";

    if (request.method === "OPTIONS") {
      return new Response(null, { status: 204, headers: corsHeaders(origin) });
    }
    if (request.method !== "GET" && request.method !== "HEAD") {
      return deny(405, "รองรับเฉพาะ GET/HEAD", origin);
    }

    const url = new URL(request.url);
    // object key = path หลัง "/" (Go เซ็น key ที่ไม่มี slash นำหน้า)
    const key = decodeURIComponent(url.pathname.replace(/^\/+/, ""));
    if (!key) return deny(404, "ไม่ได้ระบุไฟล์", origin);

    const exp = url.searchParams.get("exp");
    const sig = url.searchParams.get("sig");
    if (!exp || !sig) return deny(403, "ลิงก์ไม่มีลายเซ็น", origin);

    // ── ตรวจลายเซ็น + วันหมดอายุ ──
    const check = await verify(env.VIDEO_SIGNING_SECRET, key, exp, sig);
    if (check !== "ok") return deny(403, check, origin);

    // ── ดึงไฟล์จาก R2 (รองรับ Range สำหรับ .ts) ──
    const range = request.headers.get("range");
    const obj = await env.MEDIA.get(key, range ? { range: parseRange(range) } : undefined);
    if (!obj) return deny(404, "ไม่พบไฟล์", origin);

    const isManifest =
      key.endsWith(".m3u8") ||
      (obj.httpMetadata?.contentType || "").includes("mpegurl");

    // .m3u8 → rewrite บรรทัดลูกให้ติดลายเซ็น (re-sign ด้วย exp เดิม)
    if (isManifest) {
      const text = await obj.text();
      const rewritten = await rewriteManifest(text, key, exp, env.VIDEO_SIGNING_SECRET);
      return new Response(rewritten, {
        status: 200,
        headers: {
          ...corsHeaders(origin),
          "content-type": M3U8_CT,
          // manifest signed URL อายุสั้นอยู่แล้ว — กัน CDN cache ข้าม user/ช่วงเวลา
          "cache-control": "no-store",
        },
      });
    }

    // .ts / .vtt / รูป → stream ตรงจาก R2
    const headers = new Headers(corsHeaders(origin));
    obj.writeHttpMetadata(headers);
    headers.set("etag", obj.httpEtag);
    // segment เปลี่ยน key ทุกครั้งที่ transcode ใหม่ → cache ยาวได้ (แต่ private ต่อ edge)
    headers.set("cache-control", "public, max-age=31536000, immutable");

    const status = obj.range ? 206 : 200;
    if (obj.range) {
      const end = obj.range.offset + obj.range.length - 1;
      headers.set("content-range", `bytes ${obj.range.offset}-${end}/${obj.size}`);
    }
    headers.set("accept-ranges", "bytes");

    return new Response(request.method === "HEAD" ? null : obj.body, { status, headers });
  },
};

// ── rewrite ─────────────────────────────────────────────────────────────
// เติม ?exp&sig ให้ทุก URI ลูกใน .m3u8 โดย re-sign ด้วย exp เดิม
async function rewriteManifest(text, manifestKey, exp, secret) {
  const dir = manifestKey.slice(0, manifestKey.lastIndexOf("/") + 1); // "hls/<ep>/<kind>/" หรือ ".../0/"
  const lines = text.split("\n");
  const out = [];

  for (const raw of lines) {
    const line = raw.replace(/\r$/, "");
    const trimmed = line.trim();

    // แท็กที่มี URI="..." (เช่น #EXT-X-MEDIA) — เซ็นค่าในเครื่องหมายคำพูด
    if (trimmed.startsWith("#") && /URI="/.test(trimmed)) {
      out.push(
        await replaceAsync(line, /URI="([^"]+)"/g, async (_, uri) => {
          const signed = await signChild(uri, dir, exp, secret);
          return `URI="${signed}"`;
        })
      );
      continue;
    }

    // บรรทัดว่าง / คอมเมนต์ / แท็ก = ปล่อยผ่าน
    if (trimmed === "" || trimmed.startsWith("#")) {
      out.push(line);
      continue;
    }

    // บรรทัด URI (variant playlist หรือ segment)
    out.push(await signChild(trimmed, dir, exp, secret));
  }

  return out.join("\n");
}

// signChild: ต่อ URI ลูก (relative) เข้ากับ dir → คำนวณ key เต็ม → เซ็น → คืน "child?exp&sig"
// คืนค่าเป็น "relative + query" เพื่อให้ hls.js resolve กับ dir เดิมได้เหมือนเดิม
async function signChild(uri, dir, exp, secret) {
  if (/^https?:\/\//i.test(uri)) return uri; // absolute URL ภายนอก — ไม่แตะ
  const childKey = normalizeKey(dir + uri);
  const sig = await sign(secret, childKey, exp);
  const [path, existingQuery] = uri.split("?");
  const extra = existingQuery ? existingQuery + "&" : "";
  return `${path}?${extra}exp=${exp}&sig=${sig}`;
}

// normalizeKey ยุบ "./" และ "../" ใน object key (เผื่อ manifest อ้างแบบ ../)
function normalizeKey(key) {
  const parts = [];
  for (const seg of key.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") parts.pop();
    else parts.push(seg);
  }
  return parts.join("/");
}

// ── ลายเซ็น (ต้องตรงกับ Go playback/signer.go) ────────────────────────────
async function sign(secret, key, exp) {
  const mac = await hmac(secret, `${key}\n${exp}`);
  return b64url(mac);
}

async function verify(secret, key, exp, sig) {
  const n = Math.floor(Date.now() / 1000);
  const expNum = parseInt(exp, 10);
  if (!Number.isFinite(expNum)) return "ค่า exp ไม่ถูกต้อง";
  if (n > expNum) return "ลิงก์หมดอายุแล้ว";
  const expected = await sign(secret, key, exp);
  // เทียบแบบ constant-time
  if (!timingSafeEqual(expected, sig)) return "ลายเซ็นไม่ถูกต้อง";
  return "ok";
}

async function hmac(secret, message) {
  const cryptoKey = await crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"]
  );
  return crypto.subtle.sign("HMAC", cryptoKey, new TextEncoder().encode(message));
}

// base64url ไม่มี padding — ตรงกับ Go base64.RawURLEncoding
function b64url(buf) {
  let bin = "";
  const bytes = new Uint8Array(buf);
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function timingSafeEqual(a, b) {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

// ── helpers ───────────────────────────────────────────────────────────────
function parseRange(header) {
  // รองรับ "bytes=START-END" และ "bytes=START-"
  const m = /bytes=(\d+)-(\d*)/.exec(header);
  if (!m) return undefined;
  const offset = parseInt(m[1], 10);
  if (m[2] === "") return { offset };
  return { offset, length: parseInt(m[2], 10) - offset + 1 };
}

async function replaceAsync(str, regex, fn) {
  const promises = [];
  str.replace(regex, (match, ...args) => {
    promises.push(fn(match, ...args));
    return match;
  });
  const results = await Promise.all(promises);
  return str.replace(regex, () => results.shift());
}

function corsHeaders(origin) {
  return {
    "access-control-allow-origin": origin,
    "access-control-allow-methods": "GET, HEAD, OPTIONS",
    "access-control-allow-headers": "range",
    "access-control-expose-headers": "content-length, content-range, accept-ranges",
    vary: "Origin",
  };
}

function deny(status, msg, origin) {
  return new Response(JSON.stringify({ error: msg }), {
    status,
    headers: { ...corsHeaders(origin), "content-type": "application/json; charset=utf-8" },
  });
}
