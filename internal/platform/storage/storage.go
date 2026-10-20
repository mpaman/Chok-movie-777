// Package storage อัปโหลดไฟล์ขึ้น object storage แบบ S3-compatible
//
// dev = MinIO (ในเครื่อง), prod = Cloudflare R2 — ใช้โค้ดตัวเดียวกัน
// ต่างแค่ endpoint/credentials ที่ส่งเข้ามาตอนสร้าง Client
//
// เฉพาะ cmd/ingest ที่ import แพ็กเกจนี้ — API server หลักไม่ต้องพึ่ง S3 SDK
// (playback แค่ HMAC-sign URL, ตัว edge/MinIO เป็นคนเสิร์ฟไฟล์)
package storage

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Client struct {
	mc     *minio.Client
	bucket string
}

// New สร้าง client จาก endpoint แบบ host:port (ไม่มี scheme)
// useSSL=false สำหรับ MinIO ในเครื่อง, true สำหรับ R2
func New(endpoint, accessKey, secretKey, bucket string, useSSL bool) (*Client, error) {
	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("สร้าง storage client ไม่สำเร็จ: %w", err)
	}
	return &Client{mc: mc, bucket: bucket}, nil
}

// EnsureBucket สร้าง bucket ถ้ายังไม่มี (idempotent)
func (c *Client) EnsureBucket(ctx context.Context) error {
	exists, err := c.mc.BucketExists(ctx, c.bucket)
	if err != nil {
		return fmt.Errorf("เช็ค bucket ไม่สำเร็จ: %w", err)
	}
	if exists {
		return nil
	}
	if err := c.mc.MakeBucket(ctx, c.bucket, minio.MakeBucketOptions{}); err != nil {
		return fmt.Errorf("สร้าง bucket %q ไม่สำเร็จ: %w", c.bucket, err)
	}
	return nil
}

// MakePublicRead เปิดให้อ่าน object แบบ anonymous (ใช้เฉพาะ dev — prod ให้ edge คุมสิทธิ์)
//
// จำเป็นตอน dev เพราะ signed URL ที่ Go ออกจะมี ?exp&sig ต่อท้าย
// MinIO เมิน query ที่ไม่รู้จักแล้วเสิร์ฟไฟล์ตรงๆ ได้ก็ต่อเมื่อ object อ่านได้แบบ public
func (c *Client) MakePublicRead(ctx context.Context) error {
	policy := fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": {"AWS": ["*"]},
    "Action": ["s3:GetObject"],
    "Resource": ["arn:aws:s3:::%s/*"]
  }]
}`, c.bucket)
	if err := c.mc.SetBucketPolicy(ctx, c.bucket, policy); err != nil {
		return fmt.Errorf("ตั้ง public-read policy ไม่สำเร็จ: %w", err)
	}
	return nil
}

// UploadFile อัปไฟล์เดียว key = object key ปลายทาง (เช่น hls/<ep>/SUB/master.m3u8)
func (c *Client) UploadFile(ctx context.Context, key, localPath string) error {
	key = strings.TrimLeft(key, "/")
	_, err := c.mc.FPutObject(ctx, c.bucket, key, localPath, minio.PutObjectOptions{
		ContentType: contentTypeOf(localPath),
	})
	if err != nil {
		return fmt.Errorf("อัป %q ไม่สำเร็จ: %w", key, err)
	}
	return nil
}

// UploadDir อัปทั้งโฟลเดอร์ (recursive) ไปไว้ใต้ keyPrefix
// ใช้กับผลลัพธ์ HLS ที่ ffmpeg สร้าง (master.m3u8 + <v>/index.m3u8 + segment)
func (c *Client) UploadDir(ctx context.Context, keyPrefix, localDir string) error {
	keyPrefix = strings.Trim(keyPrefix, "/")
	return filepath.WalkDir(localDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(localDir, path)
		if err != nil {
			return err
		}
		// object key ใช้ forward slash เสมอ (Windows ให้ backslash)
		key := keyPrefix + "/" + filepath.ToSlash(rel)
		return c.UploadFile(ctx, key, path)
	})
}

// RemovePrefix ลบทุก object ใต้ prefix (recursive) — ใช้เก็บกวาดไฟล์ของตอนที่ถูกลบ
//
// prefix ต้องไม่ว่าง (ว่าง = ทั้ง bucket) และจะถูกเติม "/" ท้ายเสมอ
// กัน hls/abc ไปโดน hls/abcdef
func (c *Client) RemovePrefix(ctx context.Context, prefix string) error {
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return fmt.Errorf("ปฏิเสธการลบ: prefix ว่าง")
	}
	prefix += "/"

	objects := c.mc.ListObjects(ctx, c.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true})
	toRemove := make(chan minio.ObjectInfo)
	var listErr error
	go func() {
		defer close(toRemove)
		for obj := range objects {
			if obj.Err != nil {
				listErr = obj.Err
				return
			}
			toRemove <- obj
		}
	}()

	var firstErr error
	for rmErr := range c.mc.RemoveObjects(ctx, c.bucket, toRemove, minio.RemoveObjectsOptions{}) {
		if firstErr == nil {
			firstErr = fmt.Errorf("ลบ %q ไม่สำเร็จ: %w", rmErr.ObjectName, rmErr.Err)
		}
	}
	if listErr != nil {
		return fmt.Errorf("list %q ไม่สำเร็จ: %w", prefix, listErr)
	}
	return firstErr
}

// contentTypeOf เดา content-type จากนามสกุล — HLS/VTT ต้องถูกต้องไม่งั้น player ไม่เล่น
func contentTypeOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".m3u8":
		return "application/vnd.apple.mpegurl"
	case ".ts":
		return "video/mp2t"
	case ".m4s", ".mp4":
		return "video/mp4"
	case ".vtt":
		return "text/vtt; charset=utf-8"
	default:
		if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}
