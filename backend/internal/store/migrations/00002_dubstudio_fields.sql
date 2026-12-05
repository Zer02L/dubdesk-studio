-- +goose Up
-- +goose StatementBegin
ALTER TABLE episodes ADD COLUMN anidb_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE actors ADD COLUMN gender TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN gender TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN avatar_url TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN aliases_json TEXT NOT NULL DEFAULT '[]';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE characters DROP COLUMN aliases_json;
ALTER TABLE characters DROP COLUMN avatar_url;
ALTER TABLE characters DROP COLUMN gender;
ALTER TABLE actors DROP COLUMN gender;
ALTER TABLE episodes DROP COLUMN anidb_id;
-- +goose StatementEnd
