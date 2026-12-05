-- name: ListActorsByProject :many
SELECT * FROM actors WHERE project_id = ? ORDER BY name ASC;

-- name: GetActor :one
SELECT * FROM actors WHERE id = ? LIMIT 1;

-- name: CreateActor :one
INSERT INTO actors (
    id, project_id, name, voice_type, gender, color_hex, device_latency_ms, discord_user_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateActor :one
UPDATE actors
SET name = ?, voice_type = ?, gender = ?, color_hex = ?, device_latency_ms = ?, discord_user_id = ?
WHERE id = ?
RETURNING *;

-- name: DeleteActor :exec
DELETE FROM actors WHERE id = ?;

-- name: ListCharactersByProject :many
SELECT * FROM characters WHERE project_id = ? ORDER BY rowid ASC;

-- name: GetCharacter :one
SELECT * FROM characters WHERE id = ? LIMIT 1;

-- name: CreateCharacter :one
INSERT INTO characters (
    id, project_id, name, role, gender, actor_id, color_hex, muted, solo, note, avatar_url, aliases_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateCharacter :one
UPDATE characters
SET name = ?, role = ?, gender = ?, actor_id = ?, color_hex = ?, muted = ?, solo = ?, note = ?, avatar_url = ?, aliases_json = ?
WHERE id = ?
RETURNING *;

-- name: DeleteCharacter :exec
DELETE FROM characters WHERE id = ?;

-- name: DeleteCharactersByProject :exec
DELETE FROM characters WHERE project_id = ?;
