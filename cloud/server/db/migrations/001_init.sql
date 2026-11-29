-- +goose Up
-- Core schema for Nex Drama cloud-native AI short-drama studio.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Global runtime limits & genre configuration
CREATE TABLE runtime_settings (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    h3_max_running INT NOT NULL DEFAULT 3 CHECK (h3_max_running >= 1),
    image_max_running INT NOT NULL DEFAULT 2 CHECK (image_max_running >= 1),
    image_daily_cap INT NOT NULL DEFAULT 50 CHECK (image_daily_cap >= 1),
    active_projects_max INT NOT NULL DEFAULT 5 CHECK (active_projects_max >= 1),
    default_workflow_mode TEXT NOT NULL DEFAULT 'streamlined'
        CHECK (default_workflow_mode IN ('strict', 'streamlined', 'auto')),
    genre_configs JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO runtime_settings (id, genre_configs) VALUES (
    1,
    '{
      "3d-guoman": {
        "label": "3D 风格化国漫",
        "style_prompt": "3D风格化中国仙侠动画质感，柔和体积光，精细布料物理模拟，高对比清雅色调",
        "image_priority": {
          "reference": ["grok-imagine-image-quality", "gpt-image-2.5-sunburst", "grok-imagine-image-2.0"],
          "edit": ["grok-imagine-image-quality", "grok-imagine-image-2.0", "gpt-image-2.5"],
          "scene": ["grok-imagine-image-quality", "grok-imagine-image-2.0", "gpt-image-2.5-sunburst"]
        },
        "aigc_required": true
      },
      "live-action": {
        "label": "AI 写实真人剧",
        "style_prompt": "写实真人电影质感，自然肤质与毛孔细节，真实面料与物理光影，柔和自然光",
        "image_priority": {
          "reference": ["grok-imagine-image-2.0", "gpt-image-2.5", "grok-imagine-image-quality"],
          "edit": ["grok-imagine-image-2.0", "gpt-image-2.5", "grok-imagine-image-quality"],
          "scene": ["grok-imagine-image-2.0", "gpt-image-2.5-sunburst", "grok-imagine-image-quality"]
        },
        "aigc_required": true
      },
      "urban": {
        "label": "现代都市短剧",
        "style_prompt": "当代中国都市写实电影质感，自然肤质与现代服饰，自然窗光混合暖色实用灯源，干净中性调色",
        "image_priority": {
          "reference": ["grok-imagine-image-2.0", "gpt-image-2.5", "grok-imagine-image-quality"],
          "edit": ["grok-imagine-image-2.0", "gpt-image-2.5", "grok-imagine-image-quality"],
          "scene": ["grok-imagine-image-2.0", "gpt-image-2.5-sunburst", "grok-imagine-image-quality"]
        },
        "aigc_required": true
      }
    }'::jsonb
);

-- 2. Configurable AI / Media provider profiles (API keys encrypted via AES-256-GCM)
CREATE TABLE provider_profiles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    category TEXT NOT NULL CHECK (category IN ('llm', 'image', 'video', 'tts', 'asr', 'render')),
    driver TEXT NOT NULL,
    name TEXT NOT NULL,
    base_url TEXT NOT NULL DEFAULT '',
    api_key_enc BYTEA,
    api_key_mask TEXT NOT NULL DEFAULT '',
    default_model TEXT NOT NULL DEFAULT '',
    config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_provider_profiles_category ON provider_profiles(category, enabled);

-- 3. Media objects (Aliyun OSS direct / local dev)
CREATE TABLE media_objects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID,
    storage_driver TEXT NOT NULL CHECK (storage_driver IN ('oss', 'local')),
    object_key TEXT NOT NULL UNIQUE,
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    sha256 CHAR(64) NOT NULL,
    width INT,
    height INT,
    duration_sec DOUBLE PRECISION,
    meta_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_media_objects_project ON media_objects(project_id, created_at DESC);

-- 4. Drama projects
CREATE TABLE projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_user_id TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    genre TEXT NOT NULL DEFAULT 'live-action',
    mode TEXT NOT NULL DEFAULT 'short' CHECK (mode IN ('short', 'series')),
    ratio TEXT NOT NULL DEFAULT '9:16' CHECK (ratio IN ('9:16', '16:9', '3:4', '4:3', '1:1', '21:9')),
    character_sheet_ratio TEXT NOT NULL DEFAULT '16:9',
    target_duration_sec INT NOT NULL DEFAULT 60 CHECK (target_duration_sec > 0),
    max_revisions INT NOT NULL DEFAULT 2 CHECK (max_revisions >= 1),
    workflow_mode TEXT NOT NULL DEFAULT 'streamlined' CHECK (workflow_mode IN ('strict', 'streamlined', 'auto')),
    library_status TEXT NOT NULL DEFAULT 'in_progress' CHECK (library_status IN ('in_progress', 'completed', 'archived')),
    spec_status TEXT NOT NULL DEFAULT 'draft' CHECK (spec_status IN ('draft', 'approved', 'locked')),
    llm_provider_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    image_provider_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    video_provider_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    tts_provider_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    asr_provider_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    image_model TEXT NOT NULL DEFAULT 'grok-imagine-image-2.0',
    video_model TEXT NOT NULL DEFAULT 'MiniMax-H3',
    video_resolution TEXT NOT NULL DEFAULT '768P' CHECK (video_resolution IN ('480P', '768P', '1080P', '2K', '4K')),
    video_audio_mode TEXT NOT NULL DEFAULT 'generate' CHECK (video_audio_mode IN ('generate', 'mute')),
    use_context_ir BOOLEAN NOT NULL DEFAULT FALSE,
    narration_voice_id TEXT NOT NULL DEFAULT '',
    narration_speed DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    style_prompt TEXT NOT NULL DEFAULT '',
    conventions_md TEXT NOT NULL DEFAULT '',
    post_config JSONB NOT NULL DEFAULT '{
      "loudness_lufs": -14,
      "true_peak_db": -1,
      "bgm_duck_db": 12,
      "narration_duck_db": 6,
      "bgm_gain_db": 0,
      "subtitles": "srt",
      "burn_subtitles": true,
      "aigc_label": {"visible": true, "metadata": true, "text": "本片含 AI 生成内容", "badge": "AI 生成", "badge_position": "top-right"}
    }'::jsonb,
    delivery_intent JSONB NOT NULL DEFAULT '{"purpose": "preview", "platform": "", "use": ""}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_projects_status ON projects(library_status, updated_at DESC);

ALTER TABLE media_objects
    ADD CONSTRAINT fk_media_objects_project
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;

-- 5. Source documents (novels, outlines, notes)
CREATE TABLE source_documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    doc_type TEXT NOT NULL CHECK (doc_type IN ('source', 'outline', 'style_guide')),
    title TEXT NOT NULL,
    content_text TEXT NOT NULL DEFAULT '',
    sha256 CHAR(64) NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_source_documents_project ON source_documents(project_id, doc_type, sort_order);

-- 6. Episodes
CREATE TABLE episodes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    synopsis TEXT NOT NULL DEFAULT '',
    target_duration_sec INT NOT NULL DEFAULT 60,
    sort_order INT NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'in_progress', 'ready', 'delivered')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, code)
);

CREATE INDEX idx_episodes_project ON episodes(project_id, sort_order);

-- 7. Assets (characters, scenes, props + derived forms/wardrobe)
CREATE TABLE assets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    asset_type TEXT NOT NULL CHECK (asset_type IN ('character', 'scene', 'prop')),
    name TEXT NOT NULL,
    parent_asset_id UUID REFERENCES assets(id) ON DELETE SET NULL,
    relation TEXT NOT NULL DEFAULT '',
    detail_text TEXT NOT NULL DEFAULT '',
    visual_summary TEXT NOT NULL DEFAULT '',
    voice_desc TEXT NOT NULL DEFAULT '',
    prompt_text TEXT NOT NULL DEFAULT '',
    sheet_prompt_text TEXT NOT NULL DEFAULT '',
    image_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    sheet_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    reference_media_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'generated', 'approved', 'failed')),
    fingerprint_sha256 TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, code)
);

CREATE INDEX idx_assets_project ON assets(project_id, asset_type, code);

-- 8. Clips (storyboards + draft/final video + continuity + narration)
CREATE TABLE clips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    episode_id UUID NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    sort_order INT NOT NULL DEFAULT 1,
    duration_sec INT NOT NULL DEFAULT 6 CHECK (duration_sec BETWEEN 4 AND 15),
    source_story TEXT NOT NULL DEFAULT '',
    continue_from_clip_id UUID REFERENCES clips(id) ON DELETE SET NULL,
    continuity_reason TEXT NOT NULL DEFAULT '',
    shots JSONB NOT NULL DEFAULT '[]'::jsonb,
    narration JSONB NOT NULL DEFAULT '[]'::jsonb,
    voice_anchor JSONB NOT NULL DEFAULT '[]'::jsonb,
    prompt_text TEXT NOT NULL DEFAULT '',
    needs_draft BOOLEAN NOT NULL DEFAULT FALSE,
    draft_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    draft_status TEXT NOT NULL DEFAULT 'planned' CHECK (draft_status IN ('planned', 'generated', 'approved', 'failed')),
    draft_ending_frame_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    final_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    final_status TEXT NOT NULL DEFAULT 'planned' CHECK (final_status IN ('planned', 'generated', 'approved', 'failed')),
    final_ending_frame_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    final_from_draft BOOLEAN NOT NULL DEFAULT FALSE,
    fingerprint_sha256 TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, code)
);

CREATE INDEX idx_clips_episode ON clips(episode_id, sort_order);

-- 9. Clip-to-Asset binding
CREATE TABLE clip_assets (
    clip_id UUID NOT NULL REFERENCES clips(id) ON DELETE CASCADE,
    asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'reference' CHECK (role IN ('reference', 'first_frame', 'last_frame', 'composition')),
    sort_order INT NOT NULL DEFAULT 0,
    PRIMARY KEY (clip_id, asset_id)
);

-- 10. Character voice timbre templates (first-speaking closeout lifecycle)
CREATE TABLE voices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    character_code TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    source_clip_id UUID REFERENCES clips(id) ON DELETE SET NULL,
    start_sec DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (start_sec >= 0),
    end_sec DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (end_sec >= start_sec),
    sample_text TEXT NOT NULL DEFAULT '',
    audio_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    forms JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'generated', 'approved', 'failed')),
    fingerprint_sha256 TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, character_code)
);

CREATE INDEX idx_voices_project ON voices(project_id, character_code);

-- 11. Versioned Review DAG + append-only hash-chained decisions
CREATE TABLE review_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    review_key TEXT NOT NULL,
    stage SMALLINT NOT NULL DEFAULT 1,
    kind TEXT NOT NULL CHECK (kind IN ('plan', 'storyboard', 'image_prompt', 'image', 'audio', 'video_prompt', 'video', 'final', 'exception')),
    subject_type TEXT NOT NULL DEFAULT '',
    subject_id UUID,
    subject_code TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    depends_on JSONB NOT NULL DEFAULT '[]'::jsonb,
    problems JSONB NOT NULL DEFAULT '[]'::jsonb,
    fingerprint_sha256 CHAR(64) NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('draft', 'pending', 'approved', 'changes_requested', 'deferred', 'stale', 'blocked')),
    submitted_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, review_key)
);

CREATE INDEX idx_review_items_project ON review_items(project_id, stage, status);

CREATE TABLE review_decisions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    review_item_id UUID NOT NULL REFERENCES review_items(id) ON DELETE CASCADE,
    seq_no BIGINT NOT NULL,
    prev_hash CHAR(64) NOT NULL,
    record_hash CHAR(64) NOT NULL,
    request_id TEXT NOT NULL UNIQUE,
    action TEXT NOT NULL CHECK (action IN ('approve', 'request_changes', 'defer', 'resume', 'comment')),
    note TEXT NOT NULL DEFAULT '',
    item_fingerprint CHAR(64) NOT NULL,
    actor_user_id TEXT NOT NULL,
    actor_type TEXT NOT NULL DEFAULT 'user' CHECK (actor_type IN ('user', 'agent', 'system')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, seq_no)
);

CREATE INDEX idx_review_decisions_item ON review_decisions(review_item_id, created_at DESC);

-- 12. Budget batches & immutable financial ledger
CREATE TABLE budget_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('video', 'image', 'speech')),
    unit TEXT NOT NULL CHECK (unit IN ('points', 'images')),
    limit_amount NUMERIC(14,2) NOT NULL CHECK (limit_amount >= 0),
    used_amount NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (used_amount >= 0),
    pending_settlements JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);

CREATE INDEX idx_budget_batches_project ON budget_batches(project_id, kind);

-- 13. Unified generation & media processing tasks (linked to River jobs)
CREATE TABLE generation_tasks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    budget_batch_id UUID REFERENCES budget_batches(id) ON DELETE SET NULL,
    provider_profile_id UUID REFERENCES provider_profiles(id) ON DELETE SET NULL,
    river_job_id BIGINT,
    task_type TEXT NOT NULL CHECK (task_type IN (
        'llm_breakdown', 'llm_storyboard', 'llm_prompt',
        'image_gen', 'video_gen', 'tts_narrate',
        'asr_align', 'video_assemble', 'tail_frame', 'voice_cut'
    )),
    target_type TEXT NOT NULL DEFAULT '',
    target_id UUID,
    target_code TEXT NOT NULL DEFAULT '',
    attempt_no INT NOT NULL DEFAULT 1 CHECK (attempt_no >= 1),
    idempotency_key TEXT NOT NULL UNIQUE,
    provider_driver TEXT NOT NULL DEFAULT '',
    provider_task_id TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    request_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    preflight_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    result_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN (
        'queued', 'submitting', 'running', 'verifying',
        'succeeded', 'failed', 'blocked', 'cancelled', 'unknown'
    )),
    estimate_points NUMERIC(14,2) NOT NULL DEFAULT 0,
    actual_points NUMERIC(14,2),
    estimate_images INT NOT NULL DEFAULT 0,
    billing_status TEXT NOT NULL DEFAULT 'none' CHECK (billing_status IN (
        'none', 'reserved', 'settled', 'settlement_pending', 'refunded', 'refund_pending'
    )),
    error_message TEXT NOT NULL DEFAULT '',
    submitted_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_generation_tasks_project ON generation_tasks(project_id, created_at DESC);
CREATE INDEX idx_generation_tasks_active ON generation_tasks(status, provider_driver)
    WHERE status IN ('queued', 'submitting', 'running', 'verifying', 'unknown');

CREATE TABLE ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID REFERENCES projects(id) ON DELETE SET NULL,
    budget_batch_id UUID REFERENCES budget_batches(id) ON DELETE SET NULL,
    task_id UUID REFERENCES generation_tasks(id) ON DELETE SET NULL,
    operation_id TEXT NOT NULL UNIQUE,
    provider_driver TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('charge', 'settle', 'refund', 'quota_exhausted', 'resume')),
    points_delta NUMERIC(14,2) NOT NULL DEFAULT 0,
    images_delta INT NOT NULL DEFAULT 0,
    estimated_points NUMERIC(14,2),
    actual_points NUMERIC(14,2),
    meta_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ledger_entries_project ON ledger_entries(project_id, created_at DESC);
CREATE INDEX idx_ledger_entries_daily_images ON ledger_entries(provider_driver, created_at)
    WHERE images_delta <> 0;

-- 14. Licensed music library & episode post-production renders
CREATE TABLE music_tracks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title TEXT NOT NULL,
    artist TEXT NOT NULL DEFAULT '',
    mood_tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    media_id UUID NOT NULL REFERENCES media_objects(id) ON DELETE RESTRICT,
    duration_sec DOUBLE PRECISION NOT NULL DEFAULT 0,
    loopable BOOLEAN NOT NULL DEFAULT FALSE,
    license_name TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL DEFAULT '',
    attribution TEXT NOT NULL DEFAULT '',
    license_verified BOOLEAN NOT NULL DEFAULT FALSE,
    evidence_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    usage_scope JSONB NOT NULL DEFAULT '{"platforms": [], "uses": []}'::jsonb,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE episode_renders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    episode_id UUID NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL DEFAULT 'preview' CHECK (purpose IN ('preview', 'public_release')),
    video_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    srt_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    music_track_id UUID REFERENCES music_tracks(id) ON DELETE SET NULL,
    measured_lufs DOUBLE PRECISION,
    measured_true_peak DOUBLE PRECISION,
    actual_duration_sec DOUBLE PRECISION,
    validation_report JSONB NOT NULL DEFAULT '{}'::jsonb,
    delivery_check_passed BOOLEAN NOT NULL DEFAULT FALSE,
    aigc_labeled BOOLEAN NOT NULL DEFAULT FALSE,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_episode_renders_episode ON episode_renders(episode_id, created_at DESC);

-- 15. Persisted ReactFlow canvas layouts (replaces browser-only localStorage)
CREATE TABLE canvas_layouts (
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    scope_key TEXT NOT NULL,
    user_id TEXT NOT NULL,
    layout_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    hidden_nodes JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, scope_key, user_id)
);

-- 16. Unified audit & activity timeline
CREATE TABLE audit_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    actor_user_id TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL DEFAULT 'user' CHECK (actor_type IN ('user', 'agent', 'system')),
    role_name TEXT NOT NULL DEFAULT '总导演',
    stage TEXT NOT NULL DEFAULT '',
    event_type TEXT NOT NULL,
    target_code TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    meta_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_events_project ON audit_events(project_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS canvas_layouts;
DROP TABLE IF EXISTS episode_renders;
DROP TABLE IF EXISTS music_tracks;
DROP TABLE IF EXISTS ledger_entries;
DROP TABLE IF EXISTS generation_tasks;
DROP TABLE IF EXISTS budget_batches;
DROP TABLE IF EXISTS review_decisions;
DROP TABLE IF EXISTS review_items;
DROP TABLE IF EXISTS voices;
DROP TABLE IF EXISTS clip_assets;
DROP TABLE IF EXISTS clips;
DROP TABLE IF EXISTS assets;
DROP TABLE IF EXISTS episodes;
DROP TABLE IF EXISTS source_documents;
DROP TABLE IF EXISTS projects CASCADE;
DROP TABLE IF EXISTS media_objects;
DROP TABLE IF EXISTS provider_profiles;
DROP TABLE IF EXISTS runtime_settings;
