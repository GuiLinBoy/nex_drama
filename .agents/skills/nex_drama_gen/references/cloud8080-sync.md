# Nex Drama Cloud (`127.0.0.1:8080`) 双端同步 API 契约

本机云端工作台默认监听 `http://127.0.0.1:8080`（开发态 `DEV_AUTH_BYPASS=true`）。

## 1. 鉴权与写操作请求头
所有 `POST` / `PATCH` / `PUT` / `DELETE` 请求必须带齐以下两个防 CSRF 头：
- `Origin: http://127.0.0.1:8080`
- `X-CSRF-Token: dev-csrf-token`

> 健康检查：`GET /healthz` 应返回 `{"status":"ok","storage":"local"}`。

## 2. 常用同步接口速查

| 阶段 | 方法与路径 | 用途与关键字段 |
|---|---|---|
| 读全量状态 | `GET /api/v1/projects/{projectId}` | 一次取回 `project`、`documents`、`episodes`、`assets`、`clips`（含 `takes` 与绑定资产）、`renders`、`reviews` |
| 同步文档 | `POST /api/v1/projects/{projectId}/documents` / `PATCH /api/v1/documents/{docId}` | 写入 Markdown 剧本、分镜报告、美术自检、预检报告、成片自检报告（前端已支持 Markdown 预览渲染） |
| 上传媒体 | `POST /api/v1/media/upload` | `multipart/form-data`：`projectId` + `file`（支持 PNG/JPG/MP4/MP3/WAV），自动 `ffprobe` 宽高与时长，返回 `{"id": "<mediaId>", "url": "/api/v1/media/..."}` |
| 绑定资产图 | `PATCH /api/v1/assets/{assetId}` | `{"imageMediaId": "<uuid>", "promptText": "..."}`；人工确认后 `POST /api/v1/assets/{assetId}/status` `{"status": "approved"}` |
| 更新片段规划 | `PATCH /api/v1/clips/{clipId}` | 更新 `durationSec`、`genMode`（`r2v`/`i2v`/`flf`）、`firstFrameMediaId`、`lastFrameMediaId`、`promptText`、`sourceStory`、`continuityReason`、`assetBindings` + `replaceAssets: true` |
| 13 组 H3 预检 | `POST /api/v1/clips/{clipId}/preflight` | 传入 `{"promptText": "..."}` 返回 `passed`、`errors`、`warnings`、`labelMapping`（`<Picture N>` 精确映射）与 `estimatePoints` |
| **导入外部视频 Take** | `POST /api/v1/clips/{clipId}/takes/import` | 接收已上传的 `mediaId`、`sheetMediaId`（4×2 拼板）、`endingFrameId`（尾帧）、`runTag`、`genMode`、`seed`、`checkJson`、`autoPass`、`note`、`select: true`；自动写入 `clip_takes`、选定至 `clips.final_media_id`、更新 `generated` 状态并生成「导演审核」待审项 |
| **导入手工剪辑成片** | `POST /api/v1/episodes/{epId}/renders/import` | 接收 `videoMediaId`、`purpose`（`public_release`/`preview`）、`measuredLufs`、`measuredTruePeak`、`actualDurationSec`、`validationReport`、`deliveryCheckPassed`、`note`；立即点亮「创作画布」总成片节点与「后期与成片」页 |
| 沉淀经验规则 | `POST /api/v1/lessons` | `category` 仅限 `video`/`image`/`post`/`storyboard`/`continuity`；`status` 仅限 `pending_verify`/`observed`/`confirmed`/`rule`/`invalid` |

## 3. 与本地工作台双写一致性注意
- 本地 `assets.json` / `clips.json` 修改后，必须同步到云端 8080，避免用户打开网页看到旧版。
- 若使用 `pipeline_state.py` 回填 `visual_summary`（编剧字段），会触发自动降级为 `planned`：务必按 **先编剧回填 → 再美术标 `generated` → 用户确认后总导演标 `approved`** 的顺序执行。
- 后端 `drama-api` 变更后若需重启，按项目私有启动脚本拉起；严禁打印或读取私有目录内密钥。
