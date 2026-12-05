-- +goose Up
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_cues_project_sort;
CREATE INDEX IF NOT EXISTS idx_cues_project_start ON cues(project_id, start_ms, sort_order);
CREATE INDEX IF NOT EXISTS idx_cue_takes_cue_created ON cue_takes(cue_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_characters_project ON characters(project_id);
CREATE INDEX IF NOT EXISTS idx_actors_project_name ON actors(project_id, name);
CREATE INDEX IF NOT EXISTS idx_subtitle_styles_project ON subtitle_styles(project_id, is_builtin DESC, name);
CREATE INDEX IF NOT EXISTS idx_media_project_kind_created ON media_assets(project_id, kind, created_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_media_project_kind_created;
DROP INDEX IF EXISTS idx_subtitle_styles_project;
DROP INDEX IF EXISTS idx_actors_project_name;
DROP INDEX IF EXISTS idx_characters_project;
DROP INDEX IF EXISTS idx_cue_takes_cue_created;
DROP INDEX IF EXISTS idx_cues_project_start;
CREATE INDEX IF NOT EXISTS idx_cues_project_sort ON cues(project_id, sort_order, start_ms);
-- +goose StatementEnd
