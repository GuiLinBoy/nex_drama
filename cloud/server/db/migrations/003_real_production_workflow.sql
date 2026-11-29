-- +goose Up
-- Real production workflow alignment (P0 + P1):
-- 1. Continuity / Visual / Compliance Bibles on projects
-- 2. Clip generation modes (r2v / i2v / flf), first/last frame anchors, sub-shots, sampling knobs
-- 3. Asset multi-version history (no-clobber v1..vN + multi-ref edits provenance)
-- 4. Multi-take video attempts gallery (seed, steps, LoRA, auto self-check, 4x2 review sheet)
-- 5. Living lessons / pitfalls knowledge base

ALTER TABLE projects
    ADD COLUMN IF NOT EXISTS continuity_bible TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS visual_style_bible TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS compliance_rules TEXT NOT NULL DEFAULT '';

ALTER TABLE clips
    ADD COLUMN IF NOT EXISTS gen_mode TEXT NOT NULL DEFAULT 'r2v',
    ADD COLUMN IF NOT EXISTS first_frame_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS last_frame_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS parent_clip_id UUID REFERENCES clips(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS sampling_steps INT NOT NULL DEFAULT 4,
    ADD COLUMN IF NOT EXISTS use_lora BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE clips DROP CONSTRAINT IF EXISTS clips_gen_mode_check;
ALTER TABLE clips ADD CONSTRAINT clips_gen_mode_check CHECK (gen_mode IN ('r2v', 'i2v', 'flf'));

CREATE TABLE IF NOT EXISTS asset_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    version_no INT NOT NULL DEFAULT 1,
    label TEXT NOT NULL DEFAULT '',
    operation TEXT NOT NULL DEFAULT 'generate' CHECK (operation IN ('generate', 'edit', 'upload', 'sheet')),
    prompt_text TEXT NOT NULL DEFAULT '',
    base_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    ref_media_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    media_id UUID NOT NULL REFERENCES media_objects(id) ON DELETE CASCADE,
    provider_name TEXT NOT NULL DEFAULT '',
    model_name TEXT NOT NULL DEFAULT '',
    size_label TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'candidate' CHECK (status IN ('candidate', 'selected', 'rejected')),
    note TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_asset_versions_asset ON asset_versions(asset_id, version_no DESC);

CREATE TABLE IF NOT EXISTS clip_takes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    clip_id UUID NOT NULL REFERENCES clips(id) ON DELETE CASCADE,
    task_id UUID REFERENCES generation_tasks(id) ON DELETE SET NULL,
    attempt_no INT NOT NULL DEFAULT 1,
    run_tag TEXT NOT NULL DEFAULT '',
    gen_mode TEXT NOT NULL DEFAULT 'r2v' CHECK (gen_mode IN ('r2v', 'i2v', 'flf')),
    seed BIGINT NOT NULL DEFAULT 0,
    steps INT NOT NULL DEFAULT 4,
    use_lora BOOLEAN NOT NULL DEFAULT TRUE,
    resolution TEXT NOT NULL DEFAULT '1080P',
    duration_sec INT NOT NULL DEFAULT 6,
    prompt_snapshot TEXT NOT NULL DEFAULT '',
    ref_snapshot JSONB NOT NULL DEFAULT '[]'::jsonb,
    media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    ending_frame_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    sheet_media_id UUID REFERENCES media_objects(id) ON DELETE SET NULL,
    check_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    auto_pass BOOLEAN,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'selected', 'rejected', 'cancelled', 'error')),
    gen_seconds DOUBLE PRECISION,
    provider_driver TEXT NOT NULL DEFAULT '',
    provider_task_id TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_clip_takes_clip ON clip_takes(clip_id, attempt_no DESC);
CREATE INDEX IF NOT EXISTS idx_clip_takes_task ON clip_takes(task_id);

ALTER TABLE clips
    ADD COLUMN IF NOT EXISTS selected_take_id UUID REFERENCES clip_takes(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS lessons (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code TEXT NOT NULL UNIQUE,
    category TEXT NOT NULL DEFAULT 'video' CHECK (category IN ('video', 'image', 'post', 'storyboard', 'continuity')),
    symptom TEXT NOT NULL,
    cause TEXT NOT NULL DEFAULT '',
    remedy TEXT NOT NULL,
    evidence TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'observed' CHECK (status IN ('pending_verify', 'observed', 'confirmed', 'rule', 'invalid')),
    hit_count INT NOT NULL DEFAULT 1,
    source_project_id UUID REFERENCES projects(id) ON DELETE SET NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by TEXT NOT NULL DEFAULT 'system',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_lessons_category_status ON lessons(category, status, enabled);

INSERT INTO lessons (code, category, symptom, cause, remedy, evidence, status, hit_count, created_by) VALUES
(
    'L001', 'video',
    '全参考模式下文字与参考图冲突时，文字描述压不过参考图，改词多次依然按参考图构图/状态生成',
    '参考生视频强烈遵循参考图本身的内容与构图',
    '参考图必须画成该镜头该有的状态；图与文字冲突时优先改参考图或改用首尾帧（FL2VA / I2V）锁定画面，不要反复硬改文字',
    '九月的麦浪 EP001 / 大老爷们怀胎记 EP001 实测复盘',
    'confirmed', 4, 'system'
),
(
    'L002', 'video',
    '提示词中的否定描述无效甚至起反作用（如写“没有天线”“没有战车”“no music”反而生成对应元素）',
    '视频模型容易把否定句里的实体名词当作要绘制的内容',
    '全部改用正面状态描述（如“坡顶线干干净净”“纯环境风声”）；要排除的物体直接从参考图或首帧中移除',
    '九月的麦浪 EP001 实测与社区独立佐证',
    'confirmed', 3, 'system'
),
(
    'L003', 'video',
    '大远景中极小尺度人物出现整体“滑行”漂移，或静态群像错位',
    '像素尺度过小难以生成合理迈腿动作，易被同向运动物体带偏',
    '改用首尾帧模式（FLF），尾帧以首帧为底图做局部编辑并将静止人物像素区域锁回原位，或赋予清晰原地动作',
    '九月的麦浪 Clip00004W-a1 实测一次通过',
    'confirmed', 3, 'system'
),
(
    'L004', 'video',
    '近景/中景载具、军机被模型自动补画敏感标志、条纹或车身乱码文字',
    '模型对历史载具存在先验涂装记忆，仅写“无标志”不足以压制',
    '合规敏感载具保持远景、剪影或运动模糊，避免近景机腹/车身特写；抽帧大拼板重点核查，出现即废弃重出',
    '九月的麦浪 EP001 实测 5 次',
    'rule', 5, 'system'
),
(
    'L005', 'video',
    '单镜头主体过多（如同时塞入战车、马车、马与多角色）导致物体粘连或道具变形',
    '中景画面内语义密度过高导致跨主体特征混淆',
    '单镜头主要物体控制在 2–3 个，明确写清彼此之间的空间间隔距离',
    '九月的麦浪 Clip00004 a1 复盘',
    'observed', 1, 'system'
),
(
    'L006', 'video',
    '状态变化动作（如帽子被吹掉）被模型直接跳过过程、从结果开场',
    '模型在整段约束看到结果状态后提前在第 0 帧执行',
    '先显式写明开场初始状态（“镜头开始时还戴着…”），再写出变化发生的精确时间点与过程',
    '九月的麦浪 Clip00007 a1 -> a3 复盘',
    'observed', 2, 'system'
),
(
    'L007', 'video',
    '生成阶段提示词写入“胶片颗粒”，后续超分时颗粒被放大成满屏干裂纹',
    '超分模型将原生粗噪点误当高频纹理进一步锐化放大',
    '生成阶段保持画面干净通透，不写胶片颗粒；质感颗粒留在最终母带/后期剪辑阶段统一轻度叠加',
    '社区 RTX PRO 6000 实测待本台复核',
    'pending_verify', 1, 'system'
),
(
    'L008', 'video',
    '4 步蒸馏跑 >4.5 秒且含多次硬切的镜头，切点偏移或多出插镜',
    '极低步数蒸馏模型对长时长多硬切控制力下降',
    '长段多硬切镜头在抽卡参数中切换 6–8 步 LoRA 或 20 步标准采样做 A/B 对比，或拆分为独立子镜头生成',
    '九月的麦浪 Clip00004/00007 现象与社区实测',
    'pending_verify', 2, 'system'
)
ON CONFLICT (code) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS lessons;
ALTER TABLE clips DROP COLUMN IF EXISTS selected_take_id;
DROP TABLE IF EXISTS clip_takes;
DROP TABLE IF EXISTS asset_versions;
ALTER TABLE clips
    DROP CONSTRAINT IF EXISTS clips_gen_mode_check,
    DROP COLUMN IF EXISTS use_lora,
    DROP COLUMN IF EXISTS sampling_steps,
    DROP COLUMN IF EXISTS parent_clip_id,
    DROP COLUMN IF EXISTS last_frame_media_id,
    DROP COLUMN IF EXISTS first_frame_media_id,
    DROP COLUMN IF EXISTS gen_mode;
ALTER TABLE projects
    DROP COLUMN IF EXISTS compliance_rules,
    DROP COLUMN IF EXISTS visual_style_bible,
    DROP COLUMN IF EXISTS continuity_bible;
