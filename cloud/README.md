# Nex Drama · 云端 AI 短剧导演工作台

基于 **Go 1.26 + PostgreSQL 17 + River 事务队列 + 阿里云 OSS 直连 + `nex_user` 统一管理员登录 + React 19/TypeScript** 重构的云端 AI 短剧生产服务。

## 核心能力与保留的生产护栏

- **统一管理员鉴权（`nex_user`）**：严格校验 `user.nexorai.com.cn` 的 `user_session` Cookie 且要求 `role=admin`（无过期缓存，写接口强制校验同源 `Origin` + `X-CSRF-Token`）；`/mcp` 支持独立 Bearer Token。
- **全链路可配置 AI 驱动与 AES-256-GCM 密钥保险库**：Web 设置页可视化管理 LLM（OpenAI 兼容）、生图（NexorAI / OpenAI）、生视频（MiniMax H3）、配音（IndexTTS / OpenAI TTS）与 ASR 节点，支持连通性与积分余额查询。
- **核心影视护栏全量 Go 化**：
  - MiniMax H3 13 组自动预检与 `[C00001-A]` → `<Picture N>` 标签编译；
  - 首次开口角色音色收尾审计 + 16kHz 单声道 WAV 截取台；
  - 严格比例生图解码核验（居中裁切 ≤16%，绝不拉伸）与真实尾帧自动提取；
  - PostgreSQL + River 单事务原子预占预算、全局并发名额池、不可变账本与 `unknown` 禁自动重发；
  - 变更自动降级 + 哈希链式导演审核；
  - FFmpeg 两遍 `-14 LUFS` 响度标准化、版权曲库核验、AIGC 元数据标识与完整解码验证。
- **Nex MCP v1 合规接口**：`/mcp` 内置 `mcp_list`、`projects_list`、`project_get`、`clip_preflight`。

## 本地开发启动

1. 启动 PostgreSQL 17：
   ```bash
   docker compose -f deploy/compose.yaml up -d
   ```
2. 复制环境变量：
   ```bash
   cp .env.example .env
   ```
3. 启动 Go 后端（本地开发可开启 `RUN_EMBEDDED_WORKER=true` 单进程同跑 API + Worker）：
   ```bash
   cd server
   RUN_EMBEDDED_WORKER=true go run ./cmd/drama-api
   ```
4. 启动前端：
   ```bash
   cd web
   npm install
   npm run dev
   ```
   浏览器访问 `http://127.0.0.1:5173`。

## 云端生产部署

1. 在 `nex_user` 中将站点 origin（如 `https://drama.nexorai.com.cn`）加入 `USER_SERVICE_LOGIN_RETURN_ORIGINS` 白名单，并确保已开启父域 Cookie（`.nexorai.com.cn`）与 `Secure`。
2. 配置 `.env`（设置强随机 `DRAMA_MASTER_KEY_HEX`、PostgreSQL 密码、`STORAGE_DRIVER=oss` 及 `OSS_*` 凭据、`PUBLIC_ORIGIN=https://drama.nexorai.com.cn`、`DEV_AUTH_BYPASS=false`）。
3. 启动生产集群（PostgreSQL 17 + `drama-api` + `drama-worker`）：
   ```bash
   docker compose -f deploy/compose.production.yaml up -d --build
   ```
4. 参考 `deploy/nginx/drama.nexorai.com.cn.conf` 配置 HTTPS 反向代理。
