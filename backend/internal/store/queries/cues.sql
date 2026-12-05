-- name: ListCuesByProject :many
SELECT * FROM cues WHERE project_id = ? ORDER BY start_ms ASC, sort_order ASC;

-- name: GetCue :one
SELECT * FROM cues WHERE id = ? LIMIT 1;

-- name: CreateCue :one
INSERT INTO cues (
    id, project_id, character_id, start_ms, end_ms, text, secondary_text, status, active_take_id, review_note, sort_order
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateCue :one
UPDATE cues
SET character_id = ?, start_ms = ?, end_ms = ?, text = ?, secondary_text = ?, status = ?, active_take_id = ?, review_note = ?, sort_order = ?
WHERE id = ?
RETURNING *;

-- name: ShiftCuesByProject :exec
UPDATE cues
SET
  start_ms = MAX(0, start_ms + CAST(sqlc.arg(delta_ms) AS INTEGER)),
  end_ms = MAX(MAX(0, start_ms + CAST(sqlc.arg(delta_ms) AS INTEGER)) + 100, end_ms + CAST(sqlc.arg(delta_ms) AS INTEGER))
WHERE project_id = sqlc.arg(project_id);

-- name: SwapCueLanguagesByProject :exec
UPDATE cues
SET text = secondary_text, secondary_text = text
WHERE project_id = ? AND TRIM(secondary_text) != '';

-- name: DeleteCue :exec
DELETE FROM cues WHERE id = ?;

-- name: DeleteCuesByProject :exec
DELETE FROM cues WHERE project_id = ?;

-- name: ListTakesByCue :many
SELECT * FROM cue_takes WHERE cue_id = ? ORDER BY created_at DESC;

-- name: ListTakesByProject :many
SELECT ct.* FROM cue_takes ct
INNER JOIN cues c ON c.id = ct.cue_id
WHERE c.project_id = ?
ORDER BY ct.created_at DESC;

-- name: CreateCueTake :one
INSERT INTO cue_takes (
    id, cue_id, actor_id, session_id, wav_rel_path, opus_rel_path, peaks_rel_path, start_offset_ms, duration_ms, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetCueTake :one
SELECT * FROM cue_takes WHERE id = ? LIMIT 1;

-- name: DeleteCueTake :exec
DELETE FROM cue_takes WHERE id = ?;

-- name: ListSubtitleStylesByProject :many
SELECT * FROM subtitle_styles WHERE project_id = ? ORDER BY is_builtin DESC, name ASC;

-- name: GetSubtitleStyle :one
SELECT * FROM subtitle_styles WHERE id = ? LIMIT 1;

-- name: GetActiveSubtitleStyle :one
SELECT * FROM subtitle_styles WHERE project_id = ? AND is_active = 1 LIMIT 1;

-- name: CreateSubtitleStyle :one
INSERT INTO subtitle_styles (
    id, project_id, name, is_active, is_builtin, style_json
) VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: DeactivateProjectSubtitleStyles :exec
UPDATE subtitle_styles SET is_active = 0 WHERE project_id = ?;

-- name: ActivateSubtitleStyle :exec
UPDATE subtitle_styles SET is_active = 1 WHERE id = ? AND project_id = ?;

-- name: UpdateSubtitleStyleJSON :one
UPDATE subtitle_styles SET name = ?, style_json = ? WHERE id = ? RETURNING *;

-- name: DeleteSubtitleStyle :exec
DELETE FROM subtitle_styles WHERE id = ?;
