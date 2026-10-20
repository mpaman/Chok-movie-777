// Package ingest อ่าน drop job (วิดีโอดิบ + ซับ .vtt + manifest.json)
// แล้ว transcode เป็น HLS อัปขึ้น storage และบันทึกลง DB
//
// สัญญาไฟล์ manifest.json อธิบายไว้ที่ docs/ingest-contract.md (schema v1)
package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const schemaVersion = 1

// Manifest คือหน้าตา manifest.json ที่ jp2th-sub/make_drop.py เขียนมา
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Target        Target `json:"target"`
	Source        Source `json:"source"`
	Assets        []Asset `json:"assets"`
}

type Target struct {
	SeriesSlug    string  `json:"seriesSlug"`
	SeasonNumber  *int    `json:"seasonNumber"` // pointer: null = ซีรีส์ที่ไม่มี season
	EpisodeNumber float64 `json:"episodeNumber"`
}

type Source struct {
	File           string `json:"file"`           // relative ต่อโฟลเดอร์ job
	ChecksumSha256 string `json:"checksumSha256"` // → video_assets.source_checksum
	AudioLang      string `json:"audioLang"`
}

type Asset struct {
	Kind      string     `json:"kind"` // SUB | DUB_TH | DUB_EN
	Subtitles []Subtitle `json:"subtitles"`
}

type Subtitle struct {
	Locale    string `json:"locale"`
	Label     string `json:"label"`
	File      string `json:"file"` // relative ต่อโฟลเดอร์ job
	Format    string `json:"format"`
	IsDefault bool   `json:"isDefault"`
}

var validKind = map[string]bool{"SUB": true, "DUB_TH": true, "DUB_EN": true}

// LoadManifest อ่าน + validate manifest.json จากโฟลเดอร์ job
func LoadManifest(jobDir string) (Manifest, error) {
	var m Manifest
	raw, err := os.ReadFile(filepath.Join(jobDir, "manifest.json"))
	if err != nil {
		return m, fmt.Errorf("อ่าน manifest.json ไม่ได้: %w", err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("manifest.json ไม่ใช่ JSON ที่ถูกต้อง: %w", err)
	}
	if err := m.validate(jobDir); err != nil {
		return m, err
	}
	return m, nil
}

// validate ตรวจให้ครบก่อนเริ่ม transcode — fail fast ดีกว่าไปพังกลางทาง
func (m Manifest) validate(jobDir string) error {
	if m.SchemaVersion != schemaVersion {
		return fmt.Errorf("schemaVersion=%d ไม่รองรับ (ต้องเป็น %d)", m.SchemaVersion, schemaVersion)
	}
	if strings.TrimSpace(m.Target.SeriesSlug) == "" {
		return fmt.Errorf("target.seriesSlug ว่าง")
	}
	if m.Source.File == "" {
		return fmt.Errorf("source.file ว่าง")
	}
	if len(m.Source.ChecksumSha256) != 64 {
		return fmt.Errorf("source.checksumSha256 ต้องเป็น sha256 hex 64 ตัว (ได้ %d)", len(m.Source.ChecksumSha256))
	}
	if _, err := os.Stat(filepath.Join(jobDir, m.Source.File)); err != nil {
		return fmt.Errorf("ไม่พบไฟล์วิดีโอ %q: %w", m.Source.File, err)
	}
	if len(m.Assets) == 0 {
		return fmt.Errorf("ต้องมี assets อย่างน้อย 1 ตัว")
	}
	for i, a := range m.Assets {
		if !validKind[a.Kind] {
			return fmt.Errorf("assets[%d].kind=%q ไม่ถูกต้อง (SUB|DUB_TH|DUB_EN)", i, a.Kind)
		}
		defaults := 0
		for j, s := range a.Subtitles {
			if s.Format != "vtt" {
				return fmt.Errorf("assets[%d].subtitles[%d].format=%q — web รองรับแค่ vtt", i, j, s.Format)
			}
			if _, err := os.Stat(filepath.Join(jobDir, s.File)); err != nil {
				return fmt.Errorf("ไม่พบไฟล์ซับ %q: %w", s.File, err)
			}
			if s.IsDefault {
				defaults++
			}
		}
		if defaults > 1 {
			return fmt.Errorf("assets[%d] มี isDefault มากกว่า 1 อัน", i)
		}
	}
	return nil
}
