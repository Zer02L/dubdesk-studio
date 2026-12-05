-- +goose Up
-- +goose StatementBegin
ALTER TABLE episodes ADD COLUMN media_type TEXT NOT NULL DEFAULT 'anime';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE episodes DROP COLUMN media_type;
-- +goose StatementEnd
