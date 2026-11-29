-- +goose Up
-- 2026-11-29: the 5 lessons that 003 did not seed (用户："你加一下").
-- Source of truth for wording and status: 工作台 H3 坑表 #35 #38 #41 #42 #43
-- (漫剧/短剧工具/skills/minimax-h3-video/references/pitfalls.md). Community-only items stay pending_verify.

INSERT INTO lessons (code, category, symptom, cause, remedy, evidence, status, hit_count, created_by) VALUES
(
    'L009', 'video',
    '纯天空或大面积天空的镜头里长出漂浮物：半透明人影、篷布、箱子等',
    '推测：同一请求里的人群/行李参考图渗进天空区域',
    '天空镜头写明"天空干净，只有飞机"；该镜头不需要人群时压低天空占比或不传人群参考图',
    '九月的麦浪 EP001 Clip00005 a1（天空人影）、a3（马车上方飘篷布和箱子）',
    'observed', 2, 'system'
),
(
    'L010', 'video',
    '惊飞的鸟群被画成尖翅剪影，在有飞机的片子里被看成飞机',
    '小尺度剪影与飞机形状相近',
    '有飞机的片子不用鸟群做预兆，改用尘土、低频地鸣和人物反应交代',
    '九月的麦浪 EP001 Clip00003 a1（用户："第二张图片飞的是鸟吗"）',
    'observed', 1, 'system'
),
(
    'L011', 'video',
    '首尾帧 FL2VA 中途偏离、结尾向尾帧跳变；锚点图与描述冲突时模型自补一刀硬切',
    '尾帧里的新状态没有入画的动作链；锚点图的昼夜/人物/机位与对应镜头描述不一致',
    '[Shot 1] 写 preserving all positions 先登记会动会响的物体；尾帧新出现的状态逆向写出入画动作；结尾写 The scene settles into the exact composition, lighting, and framing of <Picture 2>.；锚点图内容必须与对应镜头描述一致',
    '社区：方知微 X 长文《MiniMax H3 单段多硬切深度实测》（2026-11-28），本台未复现',
    'pending_verify', 1, 'system'
),
(
    'L012', 'video',
    '跨硬切时台词或歌声被切断；画外音、内心独白时角色乱张嘴',
    '切镜处默认断句；画外音没有锁定闭口',
    '跨硬切续说/续唱用 <scenetrans>（社区说法，非官方文档）；画外音/内心独白在台词后写 while his/her lips remain completely closed.（官方写法）。注意与工作台坑表 #23"</d> 后紧跟的文字被念出来"冲突，有台词的作品先统一验证再定写法',
    '社区：方知微 X 长文（2026-11-28），本台未复现；与坑表 #23 冲突待验证',
    'pending_verify', 1, 'system'
),
(
    'L013', 'video',
    '需要在片中某一帧锁定画面（中途锚点、负索引从片尾倒数）',
    'MiniMaxH3AddGuide 可在任意 frame_idx 注入图片/音频锚点（ComfyUI 0.46 已有该节点）',
    '串联 AddGuide；采样器 latent_image 仍连上游 latent（AddGuide 只输出 CONDITIONING，连错报 400）；对嘴镜头第 0 帧的 AddGuide 只连 audio/audio_vae、不连 image，否则人物被钉成木偶；能否接在全参考节点后面以同时保留人物参考待测',
    '社区：方知微 X 长文（2026-11-28），本台未复现',
    'pending_verify', 1, 'system'
)
ON CONFLICT (code) DO NOTHING;

-- +goose Down
DELETE FROM lessons WHERE code IN ('L009', 'L010', 'L011', 'L012', 'L013');
