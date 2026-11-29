-- +goose Up
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_video_resolution_check;
UPDATE projects SET video_resolution = '720P' WHERE video_resolution = '768P';
ALTER TABLE projects ALTER COLUMN video_resolution SET DEFAULT '1080P';
ALTER TABLE projects ADD CONSTRAINT projects_video_resolution_check
    CHECK (video_resolution IN ('480P', '720P', '1080P', '2K', '4K'));

-- +goose Down
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_video_resolution_check;
UPDATE projects SET video_resolution = '768P' WHERE video_resolution = '720P';
ALTER TABLE projects ALTER COLUMN video_resolution SET DEFAULT '768P';
ALTER TABLE projects ADD CONSTRAINT projects_video_resolution_check
    CHECK (video_resolution IN ('480P', '768P', '1080P', '2K', '4K'));
