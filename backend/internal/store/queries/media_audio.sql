-- name: ListMediaAssetsByProject :many
SELECT * FROM media_assets WHERE project_id = ? ORDER BY created_at DESC;

-- name: GetMediaAsset :one
SELECT * FROM media_assets WHERE id = ? LIMIT 1;

-- name: GetLatestMediaAssetByKind :one
SELECT * FROM media_assets WHERE project_id = ? AND kind = ? ORDER BY created_at DESC LIMIT 1;

-- name: CreateMediaAsset :one
INSERT INTO media_assets (
    id, project_id, kind, rel_path, codec_info_json, audio_track_index, duration_ms, sample_rate, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: DeleteMediaAsset :exec
DELETE FROM media_assets WHERE id = ?;

-- name: ListAudioTracksByProject :many
SELECT * FROM audio_tracks WHERE project_id = ? ORDER BY created_at ASC;

-- name: GetAudioTrack :one
SELECT * FROM audio_tracks WHERE id = ? LIMIT 1;

-- name: CreateAudioTrack :one
INSERT INTO audio_tracks (
    id, project_id, actor_id, source, name, wav_rel_path, opus_rel_path, peaks_rel_path,
    start_ms, offset_ms, volume, muted, solo, color_hex, duration_ms, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateAudioTrack :one
UPDATE audio_tracks
SET name = ?, actor_id = ?, start_ms = ?, offset_ms = ?, volume = ?, muted = ?, solo = ?, color_hex = ?
WHERE id = ?
RETURNING *;

-- name: DeleteAudioTrack :exec
DELETE FROM audio_tracks WHERE id = ?;
