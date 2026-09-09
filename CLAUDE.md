# ANIWAKU Backend — คู่มือสำหรับ Claude

อ่านตามลำดับนี้:

1. `../PROJECT.md` — ภาพรวมทั้งโปรเจกต์ สถานะแต่ละ phase และเรื่องที่ยังไม่ตัดสินใจ
2. `README.md` (ไฟล์ข้างๆ นี้) — stack, วิธีรัน, API contract, กฎการเขียนโค้ด

## เตือนสำคัญ

- Postgres ใน compose ใช้ **host port 55432** ไม่ใช่ 5432 (เครื่อง dev มี PostgreSQL 18 ยึด 5432 อยู่)
- `db/seeds/dev_seed.sql` เป็นไฟล์ generate — แก้ที่ `scripts/gen_seed.ts` แล้วรัน `.\run.ps1 gen-seed`
- เครื่องนี้**ไม่มี `make`** — ใช้ `.\run.ps1 <task>` (Makefile มีไว้เผื่อเครื่องอื่น)
- `playback` module ยังทำไม่ได้จนกว่าจะตัดสินใจเรื่องแหล่งคอนเทนต์ (ดู PROJECT.md ข้อ 2)
- query สาธารณะทุกตัวต้องมี `WHERE published_at IS NOT NULL`
- `ORDER BY` ต้องมาจาก whitelist ห้ามต่อ string จาก user input
