---
name: nex_drama_gen
description: >-
  End-to-end production orchestrator for Nex Drama AI short dramas and cinematic MVs.
  Use when creating, optimizing, generating, reviewing, or delivering a project across
  the full pipeline: script/storyboard optimization, Magpie lock-face image/keyframe
  generation, MiniMax H3 Chinese prompt authoring & 13-group preflight, Colab CLI GPU
  batch video generation (with watchdog & hot-retake), Nex Drama Cloud (8080) canvas
  sync (/takes/import & /renders/import), and final cut archiving.
---

# `nex_drama_gen` — Nex Drama 端到端制片编排 Skill

本 Skill 随仓库 `GuiLinBoy/nex_drama` 共享给团队成员，把**本地工作台（`漫剧/`）+ 图像网关（Magpie / NexorAI）+ Colab CLI GPU（ComfyUI MiniMax H3）+ 云端控制台（Nex Drama Cloud `127.0.0.1:8080`）**编排成一条可重复、可热返工、双端一致的标准生产流水线。

> 开始制作前，先确认项目已遵循 [OVERRIDES.md](../../../漫剧/短剧工具/OVERRIDES.md) 与 [CODEX_WORKFLOW.md](../../../漫剧/短剧工具/tools/CODEX_WORKFLOW.md)；不要修改核心清单 JSON，所有 `assets.json` / `clips.json` / `voices.json` 改动必须经 `漫剧/短剧工具/tools/pipeline_state.py --role <岗位>` 执行。

---

## 团队铁律（不可违背）

1. **【L017 审后关机铁律】Colab 批量生成结束后严禁自动 `colab stop`！**  
   - 全部片段落盘后，只立即上传同步到云端 8080 画布并维持 `watchdog.py`（默认 30 分钟无进展兜底）防忘关；
   - **必须等用户审片全部通过（或用户明确要求停机）后，才执行 `colab stop` 释放 GPU**，否则有废片返工时需重新抢 G4 并二次下载 ~60GB 权重。
2. **三闸口人工确认**：分镜与参考设定 → 美术出图/关键帧 → 提示词预检与出片通道，每个闸口必须停下等用户明确确认；严禁伪造 `approved` 状态或未经确认触发付费 API 生成。
3. **眼见为实质检**：所有生成的资产图、关键帧及视频 4×2 高清拼板（`*_review.jpg`），必须在汇报前亲自通过图像查看工具逐张目视核验，如实报告瑕疵与切点建议。
4. **凭据隔离**：严禁读取、打印或向日志/仓库写入任何 API Key、`.env` 或 `%USERPROFILE%\.nexdrama-private\` 中的私有启动脚本文本。

---

## 七阶段标准编排流程

### 阶段 1｜立项、剧本与分镜定稿（编剧 + 总导演）
1. 拆解或优化剧本与分镜：严守**单镜单动作**、**3D 转向/过肩方向数学核验**（行进方向 + 镜头侧 → 确定哪侧肩靠镜 → 向近镜侧回身）、**180° 轴线**与 `I2V / FLF / R2V` 模式分配。细节见 [references/storyboard-and-pitfalls.md](./references/storyboard-and-pitfalls.md)。
2. 写入本地分镜文档，并通过 `pipeline_state.py --role 编剧` 更新 `assets.json` 与 `clips.json`。
3. 同步至云端 8080（项目文档 `documents`、资产 `assets`、片段 `clips` 与 `genMode`），文档一律使用规范 Markdown。API 契约见 [references/cloud8080-sync.md](./references/cloud8080-sync.md)。
4. 运行 `validate_project.py --project <作品目录> --episode <EP> --stage plan` 确认 `0 errors`。**暂停等用户审阅分镜。**

### 阶段 2｜美术出图与关键帧对齐（美术）
1. **锁脸与同源链**：
   - 先生成「世界总图」与「主角基准图」；同角色跨时空/服装变体、同场景多视角及成对关键帧（如 `FLF` 尾帧 → 下镜 `I2V` 首帧），**一律使用图生图/多图编辑**（如本机 `tools-magpie/gen_edit.py --ref`）保持身份与空间几何一致。
   - 若某段使用 `I2V` / `FLF`，所有关键帧必须裁净黑边并精确规整到目标画幅（如 `21:9` 为 `1792×768`，`16:9` 为 `1344×768`）。
2. 逐张目视核验每张资产图与关键帧（脸部一致、五指自然、道具方向与文字洁净），回填 `visual_summary`（先编剧回填，再美术标 `generated` 避免自动降级陷阱），并上传绑定到云端 8080（`POST /api/v1/media/upload` → `PATCH /api/v1/assets/{id}` / `PATCH /api/v1/clips/{id}`）。
3. 写出 `reports/美术自检-<EP>-v001.md`。**暂停等用户看图确认「通过」。**

### 阶段 3｜资产定稿、H3 中文提示词与 13 组预检（总导演 + 编剧）
1. 用户看图通过后：经 `pipeline_state.py --role 总导演` 将全部通过资产标为 `approved`，同步调用云端 `POST /api/v1/assets/{id}/status` 标为 `approved`。
2. 编写全集 MiniMax H3 中文视频提示词（`单集制作/<EP>/视频_ClipNNNNN.prompt.txt`，UTF-8 无 BOM + LF）：
   - 严格区分 `I2V/FLF`（只用 `[ClipNNNNN-首帧参考]` / `[ClipNNNNN-尾帧参考]`）与 `R2V`（六段式，显式写 `"此图只提供身份与服装，姿态与构图由镜头决定"`）；
   - 严格排除 L007 胶片颗粒词、L018 反面禁声词（仅在 `overall_soundscape` 末句保留 `全程无对白。`，MV/后期配乐段一律 `non_diegetic_music: N/A`）、并确保全段时间戳严格单调递增。
3. 同步至云端 8080 并逐段跑 `POST /api/v1/clips/{clipId}/preflight`，**强制达到 `0 errors`、`0 warnings`**；再跑 `validate_project.py --stage assets` 确认 `ok: true`。
4. 输出 `reports/提示词预检-<EP>-v001.md` 并同步为云端文档。**暂停等用户确认生成通道（Colab CLI / CompShare API）与批次策略。**

### 阶段 4｜Colab CLI GPU 批量生成（摄影）
完整操作参数与排错见 [references/colab-h3-playbook.md](./references/colab-h3-playbook.md)。标准四步命令（所有 `colab` 命令均需走网络代理时请先配置 `HTTP_PROXY` / `HTTPS_PROXY`）：

1. **离线编译预检**（0 算力消耗，自动检查参考图与 `<Picture N>` 顺序）：
   ```bash
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py dryrun \
     --project "<作品目录>" --episode EP001 --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>"
   ```
2. **申请 GPU 并立刻挂看门狗**（默认 `G4` RTX PRO 6000 96GB；503 时 CLI 自动退避重试）：
   ```bash
   colab new -s <session_name> --gpu G4
   # 立即后台启动看门狗（30 分钟无进展或满 4 小时自动释放防忘关）：
   python -I -X utf8 h3_colab/watchdog.py --session <session_name> --run <run_name> --idle 30 --max-hours 4
   ```
3. **按主干分组装机并一次性提交**（所有 `i2v/flf` 连跑、后台并行拉 `r2v` 后连跑，零主干切换）：
   ```bash
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py setup \
     --project "<作品目录>" --episode EP001 --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" \
     --session <session_name> --run <run_name>

   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py prep \
     --project "<作品目录>" --episode EP001 --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" \
     --session <session_name> --run <run_name>
   ```
4. **持续监听、下载、自动质检与生成 480px 高清 4×2 拼板**：
   ```bash
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py watch \
     --project "<作品目录>" --episode EP001 --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" \
     --session <session_name> --run <run_name>
   ```
   - `watch` 结束后**不会停机**，会保持 GPU 热待命（由看门狗兜底），同时自动复制成片至 `单集制作/<EP>/试生成/` 与 `视频_ClipNNNNN.mp4` 并拼接无损顺播预览。

### 阶段 5｜强制同步 8080 画布、目视质检与热返工（总导演 + 摄影）
1. **立刻同步全部 Take 至云端 8080 画布与导演审核页**（让用户第一时间在浏览器看片）：
   ```bash
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/sync_takes_cloud.py \
     --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" \
     --run-dir "h3_colab/runs/<run_name>" --episode EP001
   ```
   - 如接口 `POST /api/v1/clips/{clipId}/takes/import` 返回 404，提醒重启新版 `cloud/server/bin/drama-api`。
2. 经 `pipeline_state.py --role 摄影` 将本地 `clips.json` 登记为 `generated`。
3. 亲自目视检查全部 `checks/*_review.jpg` 高清 4×2 拼板，写出 `reports/成片素材自检-<EP>-v001.md` 并同步为云端文档，向用户如实汇报每段质量与可剪切点。
4. **热返工闭环（GPU 仍在线时）**：若用户指出某几段为废片，修改对应提示词/参考图后直接热重排（无需重新开机与下载权重，约 50–80s/段）：
   ```bash
   # 修改提示词后先撤掉队列里还没跑的旧任务（如有）：
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py cancel --session <session_name> Clip00006-a1
   # 热重排并自动下载质检：
   python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py retake \
     --project "<作品目录>" --episode EP001 --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" \
     --session <session_name> --run <run_name> Clip00006 Clip00012
   # 跑完后立刻再次执行 sync_takes_cloud.py（幂等，仅追加新 attempt a2/a3 到画布抽卡历史）
   ```

### 阶段 6｜用户审片全部通过 → 立即释放 Colab GPU
**仅当用户明确确认所有片段审片通过（或明确指示停机）时执行：**
```bash
python -I -X utf8 .agents/skills/nex_drama_gen/scripts/colab_batch.py stop \
  --session <session_name> --run <run_name>
```
验证输出显示 `No active sessions found on server.` 与 `Active assignments: 0`，向用户汇报本次 `CU` 实耗与剩余余额。

### 阶段 7｜定稿成片入库与经验沉淀（剪辑 + 总导演）
- 若用户使用剪映 / PR / DaVinci 完成手工精剪定稿，运行成片入库脚本（自动 `ffprobe` + `ebur128` 测响度、归档本地 `成片_<EP>.mp4`、上传绑定至 8080 画布总成片节点与「后期与成片」页）：
  ```bash
  python -I -X utf8 .agents/skills/nex_drama_gen/scripts/sync_render_cloud.py \
    --cloud-url http://127.0.0.1:8080 --project-id "<云端项目UUID>" --episode-id "<云端剧集UUID>" \
    --video "<定稿成片路径.mp4>" --project-dir "<作品目录>" --episode EP001 \
    --purpose public_release --note "手工精剪定稿成片"
  ```
- 若本轮出现新的规律性踩坑，通过 `POST /api/v1/lessons` 沉淀到云端经验库，供全团队复用。

---

## 附带脚本与参考索引
- 脚本目录：
  - [scripts/colab_batch.py](./scripts/colab_batch.py) — 多项目通用 Colab H3 批量编排（`dryrun / setup / prep / watch / retake / cancel / stop`）
  - [scripts/sync_takes_cloud.py](./scripts/sync_takes_cloud.py) — 幂等上传 MP4 + 4×2 拼板 + 尾帧 + 自检 JSON 至 8080 `/takes/import`
  - [scripts/sync_render_cloud.py](./scripts/sync_render_cloud.py) — 实测 LUFS/TruePeak 并将定稿成片归档到本地与 8080 `/renders/import`
- 参考手册：
  - [references/colab-h3-playbook.md](./references/colab-h3-playbook.md) — Colab G4/A100 算力、分辨率表、主干分组、L017 保活与热返工规程
  - [references/cloud8080-sync.md](./references/cloud8080-sync.md) — Nex Drama Cloud 8080 写操作鉴权与全套同步接口速查
  - [references/storyboard-and-pitfalls.md](./references/storyboard-and-pitfalls.md) — 3D 朝向/轴线校核、Magpie 锁脸改图与 H3 高危防雷清单
