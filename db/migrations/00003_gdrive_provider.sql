-- +goose Up
-- GDRIVE = เล่น mp4 ต้นฉบับจาก Google Drive ผ่าน Go proxy (/v1/stream/gdrive/...)
-- ไม่ transcode ไม่เก็บไฟล์ในเครื่อง · manifest_key = 'gdrive/<drive file id>'
ALTER TABLE video_assets DROP CONSTRAINT video_assets_provider_check;
ALTER TABLE video_assets ADD CONSTRAINT video_assets_provider_check
  CHECK (provider IN ('R2_HLS','CF_STREAM','MUX','GDRIVE'));

-- +goose Down
ALTER TABLE video_assets DROP CONSTRAINT video_assets_provider_check;
ALTER TABLE video_assets ADD CONSTRAINT video_assets_provider_check
  CHECK (provider IN ('R2_HLS','CF_STREAM','MUX'));
