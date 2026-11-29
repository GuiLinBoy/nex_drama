# Colab CLI + MiniMax H3 批量生成作战手册

## 1. 环境与代理前提
- 安装官方 CLI：`uv tool install google-colab-cli`（验证 `colab version`、`colab sessions`、`colab usage`）。
- 网络受限环境需在所有 `colab` 调用前设置代理（例如本机 Clash/代理端口）：
  ```powershell
  $env:HTTP_PROXY='http://127.0.0.1:<端口>'; $env:HTTPS_PROXY='http://127.0.0.1:<端口>'
  ```
- 若使用 Git Bash 传远端 Linux 路径，需加 `MSYS_NO_PATHCONV=1`；通过 `scripts/colab_batch.py` 用 Python 调用不受路径转换影响。
- GPU 选型：首选 **`--gpu G4`**（RTX PRO 6000 Blackwell 95GB，实测 11.20 CU/h，支持 NVFP4 文本编码器，16 段全套含装机约 3.7 CU）；若 G4 持续 503，可换 `--gpu A100` 或 `--gpu H100`（80GB 同样满足 `vm_setup.py` 的 `vram >= 75GB` 校验，自动切换 INT8 文本编码器）。

## 2. 768P 多画幅精确分辨率表（32 像素步长，~1.0 MP 预算）
MiniMax H3 的 ComfyUI 节点 `width` / `height` 步长均为 **32**，且 768P 4-step Turbo LoRA 训练面积预算约 `1.0–1.05 MP`：

| 项目画幅 | 推荐生成分辨率 (`W×H`) | 像素面积 | 说明 |
|---|---|---:|---|
| `21:9` | **`1568 × 672`** | 1.054 MP | 精确 `7:3 = 21:9`，与 `1792×768` 关键帧零裁切比例一致；后期可无损精裁 `2.39:1` |
| `16:9` | **`1344 × 768`** | 1.032 MP | 官方标准 16:9 768P |
| `9:16` | **`768 × 1344`** | 1.032 MP | 官方标准 9:16 768P 竖屏 |
| `1:1` | **`1024 × 1024`** | 1.049 MP | 方形 |
| `4:3` | **`1152 × 864`** | 0.995 MP | 4:3 横屏 |
| `3:4` | **`864 × 1152`** | 0.995 MP | 3:4 竖屏 |

> 帧数由 `vm_driver.py` 按 `max(124, snap_17k+5(round(seconds * 24)))` 自动对齐（4–5s→124 帧≈5.17s，6s→158 帧≈6.58s，9s→226 帧≈9.42s），均落于模型原生训练区间（124–362 帧）。

## 3. 主干分组与显存防 OOM 原则
- `vm_setup.py` 强制设置 `highvram = False`（95GB 显存同时常驻 FL2VA + Ref2VA 两套主干会 OOM）。
- **`colab_batch.py` 自动按主干分两波排队**：
  - Wave 1：全部 `i2v` + `flf`（共用 `FL2VA` 主干 + `fl2v_turbo_4step` LoRA）
  - Wave 2：全部 `r2v`（共用 `Ref2VA` 主干 + `ref2v_turbo_4step` LoRA）
- 收益：第一组主干在前台下完即开工，第二组主干在后台边跑边下（通常在第一批未结束前即落盘）；全程只切换一次主干，省去 6–8 次 20GB 权重重载。
- 参考图上传：`colab_batch.py prep` 将本批全部去重参考图打包为单个 `.tar` 一次上传并远端解压，比逐张 `colab upload` 快 3–4 倍。

## 4. 【L017】看门狗保活与审后关机规程
1. **开机即挂看门狗**：拿到 session 后立刻在后台运行 `h3_colab/watchdog.py --session <S> --run <R> --idle 30 --max-hours 4`。每次提交/进展/下载都会刷新 `progress.log` 心跳。
2. **跑完严禁自动停机**：`watch` 达到 `ALL_TERMINAL` 后只负责把视频拉回本地、跑 `selfcheck.py`、切出 480px 高清 4×2 拼板（`*_review.jpg`）与真实尾帧（`*_tail.png`），**绝不调用 `colab stop`**。
3. **立即上云审片**：立刻运行 `sync_takes_cloud.py` 导入 8080 画布并向用户汇报；用户在浏览器看片期间 GPU 保持热待命（如看片超过 25 分钟尚未决定，提醒用户是否延长或先停机；若遗忘则 30 分钟后看门狗自动安全释放）。
4. **热返工**：用户指出废片 → 修改本地提示词与 8080 提示词 → 若需换参考图会自动重新打包上传 → 执行 `colab_batch.py retake ... <Clip1> <Clip2>` → 约 50–80s/段即可产出 `a2/a3` 并自动同步 8080 抽卡历史。
5. **全过再关机**：用户明确确认全部片段通过后，执行 `colab_batch.py stop --session <S> --run <R>`，自动写入 `WATCHDOG_OFF`、终止远端 VM、核验 `colab sessions` 为空并打印 `colab usage`。
