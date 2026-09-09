package catalog

// Series คือรูปร่างที่ frontend ใช้จริง — ตั้งใจให้ตรงกับ type Anime ใน
// aniwaku-smooth-streams/src/data/anime.ts เพื่อให้ Phase 1 สลับจาก mock มาเป็น API
// ได้โดยแก้ component น้อยที่สุด
//
// หมายเหตุ: field ที่เป็น URL ประกอบจาก object key + CDN base ที่ service layer
// ไม่เก็บ full URL ใน DB เพราะจะย้าย CDN ไม่ได้
type Series struct {
	ID         string   `json:"id"`
	Slug       string   `json:"slug"`
	Title      string   `json:"title"`   // ชื่อไทย (locale th)
	TitleEn    string   `json:"titleEn"` // ชื่ออังกฤษ (locale en)
	Year       int      `json:"year"`
	Status     string   `json:"status"` // AIRING | FINISHED | UPCOMING | HIATUS
	Score      float64  `json:"score"`
	ScoreCount int      `json:"scoreCount"` // จำนวนคนให้คะแนน — ใช้ใน JSON-LD aggregateRating
	Episodes   int      `json:"episodes"`   // จำนวนตอนทั้งหมดตามข้อมูล
	LatestEp   int      `json:"latestEp"`   // ตอนล่าสุดที่เผยแพร่แล้วจริง
	Genres     []string `json:"genres"`
	Synopsis   string   `json:"synopsis"`
	Studio     string   `json:"studio"`
	AirDay     *int     `json:"airDay"`  // 0=อาทิตย์ .. 6=เสาร์, nil = ไม่มีตารางฉาย
	AirTime    string   `json:"airTime"` // "HH:MM" UTC — client แปลง timezone เอง
	PosterURL  string   `json:"posterUrl"`
	BannerURL  string   `json:"bannerUrl"`
	UpdatedAt  string   `json:"updatedAt"` // ISO date — ใช้เป็น lastmod ใน sitemap
}

// Genre ใช้ในหน้า browse — frontend ต้องรู้ slug เพื่อส่งกลับมาเป็น filter
type Genre struct {
	Slug   string `json:"slug"`
	NameTh string `json:"nameTh"`
	NameEn string `json:"nameEn"`
}

type Episode struct {
	ID          string  `json:"id"`
	Number      float64 `json:"number"` // float เพราะมีตอน 7.5 จริง
	TitleTh     string  `json:"titleTh"`
	TitleEn     string  `json:"titleEn"`
	DurationSec int     `json:"durationSec"`
	ThumbURL    string  `json:"thumbUrl"`
	AirDate     *string `json:"airDate"` // ISO-8601, nil ถ้ายังไม่กำหนด
	HasVideo    bool    `json:"hasVideo"`
}

// ListParams คือ filter ที่ GET /v1/series รับ
type ListParams struct {
	Sort  string // latest | popular | score | airing
	Genre string // slug ของแนว
	Year  int
	Page  int
	Limit int
}

// Normalize ใส่ค่า default และกันค่าที่ทำให้ query แพงเกินจำเป็น
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	// เพดาน limit กัน client ขอทีเดียวหมื่นแถว
	if p.Limit < 1 || p.Limit > 60 {
		p.Limit = 24
	}
	switch p.Sort {
	case "latest", "popular", "score", "airing", "title":
	default:
		p.Sort = "popular"
	}
}

func (p ListParams) Offset() int { return (p.Page - 1) * p.Limit }
