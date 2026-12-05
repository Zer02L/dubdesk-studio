-- name: ListProjects :many
SELECT * FROM projects ORDER BY updated_at DESC;

-- name: GetProject :one
SELECT * FROM projects WHERE id = ? LIMIT 1;

-- name: CreateProject :one
INSERT INTO projects (
    id, slug, folder_name, title_ru, title_en, fps_num, fps_den, duration_ms, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateProject :one
UPDATE projects
SET title_ru = ?, title_en = ?, fps_num = ?, fps_den = ?, duration_ms = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteProject :exec
DELETE FROM projects WHERE id = ?;

-- name: GetEpisodeByProject :one
SELECT * FROM episodes WHERE project_id = ? LIMIT 1;

-- name: UpsertEpisode :one
INSERT INTO episodes (
    id, project_id, mal_id, imdb_id, anilibria_id, anidb_id, season, episode_num, episode_title, poster_url, media_type
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(project_id) DO UPDATE SET
    mal_id = excluded.mal_id,
    imdb_id = excluded.imdb_id,
    anilibria_id = excluded.anilibria_id,
    anidb_id = excluded.anidb_id,
    season = excluded.season,
    episode_num = excluded.episode_num,
    episode_title = excluded.episode_title,
    poster_url = excluded.poster_url,
    media_type = excluded.media_type
RETURNING *;
