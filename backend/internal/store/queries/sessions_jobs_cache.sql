-- name: CreateRecordingSession :one
INSERT INTO recording_sessions (
    id, project_id, room_code, anchor_media_ms, started_server_utc_ms, state, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetRecordingSession :one
SELECT * FROM recording_sessions WHERE id = ? LIMIT 1;

-- name: ListRecordingSessionsByProject :many
SELECT * FROM recording_sessions WHERE project_id = ? ORDER BY created_at DESC;

-- name: UpdateRecordingSessionState :one
UPDATE recording_sessions SET state = ?, anchor_media_ms = ?, started_server_utc_ms = ? WHERE id = ? RETURNING *;

-- name: CreateRenderJob :one
INSERT INTO render_jobs (
    id, project_id, kind, status, progress, output_rel_path, error_text, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetRenderJob :one
SELECT * FROM render_jobs WHERE id = ? LIMIT 1;

-- name: ListRenderJobsByProject :many
SELECT * FROM render_jobs WHERE project_id = ? ORDER BY created_at DESC;

-- name: UpdateRenderJob :one
UPDATE render_jobs
SET status = ?, progress = ?, output_rel_path = ?, error_text = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: GetCatalogCache :one
SELECT * FROM catalog_cache WHERE cache_key = ? AND expires_at > ? LIMIT 1;

-- name: UpsertCatalogCache :exec
INSERT INTO catalog_cache (cache_key, provider, payload_json, expires_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(cache_key) DO UPDATE SET
    provider = excluded.provider,
    payload_json = excluded.payload_json,
    expires_at = excluded.expires_at;

-- name: PruneExpiredCatalogCache :exec
DELETE FROM catalog_cache WHERE expires_at <= ?;
