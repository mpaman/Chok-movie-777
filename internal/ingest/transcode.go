package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Rendition คือความละเอียดหนึ่งชั้นใน ABR ladder (ตรงกับ video_assets.renditions)
type Rendition struct {
	Height  int `json:"height"`
	Bitrate int `json:"bitrate"`
}

// ladder มาตรฐาน — เรียงจากสูงไปต่ำ ffmpeg จะ scale ลงเท่านั้น (ไม่ upscale)
// เริ่มที่ 720p เพราะ H.264 + ไฟล์เล็ก คุมค่า storage ให้อยู่ในโควตาฟรี R2
var defaultLadder = []Rendition{
	{Height: 720, Bitrate: 2_500_000},
	{Height: 480, Bitrate: 1_200_000},
	{Height: 360, Bitrate: 700_000},
}

// probeInfo คือ subset ของผล ffprobe ที่เราสนใจ
type probeInfo struct {
	DurationSec int
	Height      int
}

// Probe อ่าน duration + ความสูงของวิดีโอด้วย ffprobe
func Probe(ctx context.Context, videoPath string) (probeInfo, error) {
	var info probeInfo

	// duration อยู่ที่ format.duration (วินาที ทศนิยม)
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error",
		"-show_entries", "format=duration:stream=height",
		"-select_streams", "v:0", "-of", "json", videoPath).Output()
	if err != nil {
		return info, fmt.Errorf("ffprobe ล้มเหลว (ติดตั้ง ffmpeg แล้วหรือยัง?): %w", err)
	}

	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Height int `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return info, fmt.Errorf("อ่านผล ffprobe ไม่ได้: %w", err)
	}

	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil {
		info.DurationSec = int(d)
	}
	if len(parsed.Streams) > 0 {
		info.Height = parsed.Streams[0].Height
	}
	if info.Height == 0 {
		return info, fmt.Errorf("อ่านความสูงวิดีโอไม่ได้ — ไฟล์อาจไม่มีสตรีมภาพ")
	}
	return info, nil
}

// laddedFor คืน rendition ที่ไม่เกินความสูงต้นฉบับ (อย่างน้อยชั้นต่ำสุดเสมอ)
func ladderFor(sourceHeight int) []Rendition {
	var out []Rendition
	for _, r := range defaultLadder {
		if r.Height <= sourceHeight {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		// ต้นฉบับเล็กกว่า 360p — ใช้ชั้นต่ำสุดชั้นเดียว
		out = append(out, defaultLadder[len(defaultLadder)-1])
	}
	return out
}

// TranscodeHLS แปลงวิดีโอเป็น HLS หลาย bitrate ลง outDir
//
// ผลลัพธ์: outDir/master.m3u8 + outDir/<i>/index.m3u8 + segment .ts
// คืน ladder ที่ใช้จริงเพื่อบันทึกลง video_assets.renditions
func TranscodeHLS(ctx context.Context, videoPath, outDir string, sourceHeight int) ([]Rendition, error) {
	ladder := ladderFor(sourceHeight)

	args := []string{"-y", "-i", videoPath}

	// สร้าง split + scale filter ต่อ 1 rendition
	var filter strings.Builder
	fmt.Fprintf(&filter, "[0:v]split=%d", len(ladder))
	for i := range ladder {
		fmt.Fprintf(&filter, "[v%d]", i)
	}
	for i, r := range ladder {
		// -2 = ให้ ffmpeg คำนวณความกว้างเองให้หารด้วย 2 ลงตัว (codec ต้องการ)
		fmt.Fprintf(&filter, ";[v%d]scale=w=-2:h=%d[v%dout]", i, r.Height, i)
	}
	args = append(args, "-filter_complex", filter.String())

	// map วิดีโอแต่ละชั้น + เสียงชุดเดียวกันทุกชั้น
	for i, r := range ladder {
		args = append(args,
			"-map", fmt.Sprintf("[v%dout]", i),
			fmt.Sprintf("-c:v:%d", i), "libx264",
			fmt.Sprintf("-b:v:%d", i), strconv.Itoa(r.Bitrate),
			"-preset", "veryfast", "-g", "48", "-keyint_min", "48", "-sc_threshold", "0",
		)
	}
	for i := range ladder {
		args = append(args, "-map", "a:0?", fmt.Sprintf("-c:a:%d", i), "aac", fmt.Sprintf("-b:a:%d", i), "128k")
	}

	// var_stream_map จับคู่ video+audio เป็นแต่ละ variant
	var streamMap strings.Builder
	for i := range ladder {
		if i > 0 {
			streamMap.WriteByte(' ')
		}
		fmt.Fprintf(&streamMap, "v:%d,a:%d", i, i)
	}

	args = append(args,
		"-f", "hls",
		"-hls_time", "6",
		"-hls_playlist_type", "vod",
		"-hls_segment_filename", outDir+"/%v/seg_%03d.ts",
		"-master_pl_name", "master.m3u8",
		"-var_stream_map", streamMap.String(),
		outDir+"/%v/index.m3u8",
	)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg transcode ล้มเหลว: %w\n%s", err, tail(string(out), 40))
	}
	return ladder, nil
}

// thumbnailSeekSec เลือกจุดดึงภาพปก: ~10% ของความยาว จำกัดช่วง 3–60 วิ
// (เลี่ยงเฟรมดำช่วงต้น/ไตเติล และไม่ลึกเกินไปสำหรับคลิปยาว)
func thumbnailSeekSec(durationSec int) int {
	s := durationSec / 10
	if s < 3 {
		s = 3
	}
	if s > 60 {
		s = 60
	}
	return s
}

// ExtractThumbnail ดึง 1 เฟรมเป็นภาพปก JPEG กว้าง 640px
func ExtractThumbnail(ctx context.Context, videoPath string, durationSec int, outPath string) error {
	seek := strconv.Itoa(thumbnailSeekSec(durationSec))
	// -ss ก่อน -i = seek เร็ว (ไม่ decode ตั้งแต่ต้น) · -frames:v 1 = เฟรมเดียว
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y",
		"-ss", seek, "-i", videoPath,
		"-frames:v", "1", "-q:v", "3", "-vf", "scale=640:-2", outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg ดึงภาพปกล้มเหลว: %w\n%s", err, tail(string(out), 20))
	}
	return nil
}

// tail คืน n บรรทัดท้ายของ log — ffmpeg log ยาวมาก เอาแค่ช่วงที่มัก error
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
