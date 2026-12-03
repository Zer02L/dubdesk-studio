-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS projects (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL,
    folder_name TEXT NOT NULL UNIQUE,
    title_ru TEXT NOT NULL DEFAULT '',
    title_en TEXT NOT NULL DEFAULT '',
    fps_num INTEGER NOT NULL DEFAULT 24000,
    fps_den INTEGER NOT NULL DEFAULT 1001,
    duration_ms INTEGER NOT NULL DEFAULT 75000,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS episodes (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL UNIQUE REFERENCES projects(id) ON DELETE CASCADE,
    mal_id INTEGER NOT NULL DEFAULT 0,
    imdb_id TEXT NOT NULL DEFAULT '',
    anilibria_id INTEGER NOT NULL DEFAULT 0,
    season INTEGER NOT NULL DEFAULT 1,
    episode_num INTEGER NOT NULL DEFAULT 1,
    episode_title TEXT NOT NULL DEFAULT '',
    poster_url TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS media_assets (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    rel_path TEXT NOT NULL,
    codec_info_json TEXT NOT NULL DEFAULT '{}',
    audio_track_index INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    sample_rate INTEGER NOT NULL DEFAULT 48000,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS actors (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    voice_type TEXT NOT NULL DEFAULT '',
    color_hex TEXT NOT NULL DEFAULT '#3B82F6',
    device_latency_ms INTEGER NOT NULL DEFAULT 0,
    discord_user_id TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS characters (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'Main',
    actor_id TEXT REFERENCES actors(id) ON DELETE SET NULL,
    color_hex TEXT NOT NULL DEFAULT '#3B82F6',
    muted INTEGER NOT NULL DEFAULT 0,
    solo INTEGER NOT NULL DEFAULT 0,
    note TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS cues (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    character_id TEXT REFERENCES characters(id) ON DELETE SET NULL,
    start_ms INTEGER NOT NULL,
    end_ms INTEGER NOT NULL,
    text TEXT NOT NULL,
    secondary_text TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    active_take_id TEXT NOT NULL DEFAULT '',
    review_note TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cue_takes (
    id TEXT PRIMARY KEY,
    cue_id TEXT NOT NULL REFERENCES cues(id) ON DELETE CASCADE,
    actor_id TEXT REFERENCES actors(id) ON DELETE SET NULL,
    session_id TEXT NOT NULL DEFAULT '',
    wav_rel_path TEXT NOT NULL,
    opus_rel_path TEXT NOT NULL DEFAULT '',
    peaks_rel_path TEXT NOT NULL DEFAULT '',
    start_offset_ms INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audio_tracks (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    actor_id TEXT REFERENCES actors(id) ON DELETE SET NULL,
    source TEXT NOT NULL DEFAULT 'double_ender',
    name TEXT NOT NULL,
    wav_rel_path TEXT NOT NULL DEFAULT '',
    opus_rel_path TEXT NOT NULL DEFAULT '',
    peaks_rel_path TEXT NOT NULL DEFAULT '',
    start_ms INTEGER NOT NULL DEFAULT 0,
    offset_ms INTEGER NOT NULL DEFAULT 0,
    volume REAL NOT NULL DEFAULT 1.0,
    muted INTEGER NOT NULL DEFAULT 0,
    solo INTEGER NOT NULL DEFAULT 0,
    color_hex TEXT NOT NULL DEFAULT '#3B82F6',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS recording_sessions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    room_code TEXT NOT NULL,
    anchor_media_ms INTEGER NOT NULL DEFAULT 0,
    started_server_utc_ms INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'arming',
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS subtitle_styles (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 0,
    is_builtin INTEGER NOT NULL DEFAULT 0,
    style_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS render_jobs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued',
    progress REAL NOT NULL DEFAULT 0.0,
    output_rel_path TEXT NOT NULL DEFAULT '',
    error_text TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS catalog_cache (
    cache_key TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_cues_project_sort ON cues(project_id, sort_order, start_ms);
CREATE INDEX IF NOT EXISTS idx_media_project ON media_assets(project_id, kind);
CREATE INDEX IF NOT EXISTS idx_audio_tracks_project ON audio_tracks(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_render_jobs_project ON render_jobs(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_catalog_cache_expires ON catalog_cache(expires_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_catalog_cache_expires;
DROP INDEX IF EXISTS idx_render_jobs_project;
DROP INDEX IF EXISTS idx_audio_tracks_project;
DROP INDEX IF EXISTS idx_media_project;
DROP INDEX IF EXISTS idx_cues_project_sort;

DROP TABLE IF EXISTS catalog_cache;
DROP TABLE IF EXISTS render_jobs;
DROP TABLE IF EXISTS subtitle_styles;
DROP TABLE IF EXISTS recording_sessions;
DROP TABLE IF EXISTS audio_tracks;
DROP TABLE IF EXISTS cue_takes;
DROP TABLE IF EXISTS cues;
DROP TABLE IF EXISTS characters;
DROP TABLE IF EXISTS actors;
DROP TABLE IF EXISTS media_assets;
DROP TABLE IF EXISTS episodes;
DROP TABLE IF EXISTS projects;
-- +goose StatementEnd
