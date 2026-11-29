# h3_colab：用 Colab CLI 在 G4 上跑 MiniMax H3（ComfyUI）

工作台的 Colab 对接工具。2026-11-28 建在仓库外（当时约定"不改工作台仓库"），2026-11-29 按用户要求放进工作台仓库 `h3_colab/`（feature 分支 `feature/h3-colab`）。生成的视频、运行记录、日志和备份不入库，见 `.gitignore`。`orchestrate.py` 自动找工作台根目录（环境变量 `H3_WORKBENCH` → 上一级目录 → 原绝对路径），只认真正有作品数据的那份。

## 前提
- 本机装了官方 `colab` CLI（v0.8.0），已用用户 Google 账号登录。
- **所有 colab 命令都要在沙箱外跑，并且走本机代理**：
  ```bash
  export HTTPS_PROXY=http://127.0.0.1:12012 HTTP_PROXY=http://127.0.0.1:12012
  ```
  不加代理时 CLI 直连 Google 会超时。
- Git Bash 下传远端路径要加 `MSYS_NO_PATHCONV=1`，否则 `/content/...` 会被改写成本机路径。脚本里用 Python 调用不受影响。

## 文件
| 文件 | 在哪跑 | 作用 |
|---|---|---|
| `vm_cpu_probe.py` | CPU 实例 | 装 ComfyUI（不下权重）、`--cpu` 启动，导出节点定义和 H3 模板到 `probe/` |
| `vm_setup.py` | GPU 实例 | 装依赖（含 faster-whisper）、按显卡选文本编码器（Blackwell 用 NVFP4，其他用 INT8）、下载约 60GB 权重，写 `/content/h3_config.json` |
| `vm_start_comfy.py` | GPU 实例 | 只在机器内部 127.0.0.1:8188 启动 ComfyUI，不对外暴露 |
| `vm_driver.py` | GPU 实例 | `CMD=submit` 把任务按 API 格式排进 ComfyUI 队列；`CMD=status` 查进度、收集输出、跑语音识别（查乱语）；`CMD=free` 卸载模型 |
| `orchestrate.py` | 本机 | `prep` 用工作台 `h3_task.py prepare` 生成最终提示词、上传参考图、9 段一次排队；`watch` 边生成边下载、边跑自检；`retake` 返工重排 |
| `selfcheck.py` | 本机 | 自动自检：分辨率/时长/帧率/音轨、黑帧、冻帧、响度、首帧 SSIM（图生视频段）、疑似人声，输出 4×2 缩略图拼板 |
| `watchdog.py` | 本机 | 30 分钟没进展或满 5 小时，自动 `colab stop` 并用 `colab sessions` 确认释放 |

## 工作流要点（已在 CPU 实例上验证提交链路）
- 全参考：`MiniMaxH3ReferenceToVideo`，参考图按 `ref_images.ref_image_0…N` 依次对应提示词里的 `<Picture 1…N>`。
- 严格首帧：`MiniMaxH3ImageToVideo`，`first_frame` 直接接 LoadImage。
- 采样：`UNETLoader → LoraLoaderModelOnly(turbo 4-step) → BasicGuider`，`res_multistep` + `simple`，4 步（不开 LoRA 用 20 步），24fps。
- 帧数按官方模板取整：`max(5, round(秒×24))` 向上对齐到 17k+5，且不少于 124 帧（训练区间下限）。6 秒→158 帧（6.58 秒），4 秒→124 帧（5.17 秒），成片剪辑再截到计划时长。
- 分辨率：9:16 768P = 768×1344。

## 运行记录
`runs/<run>/`：`registry.json`（每个任务的种子、状态、文件）、`videos/`、`checks/`（自检 JSON 与拼板）、`asr/`、`progress.log`（看门狗心跳）、`watchdog.log`。

## 实测
- G4（RTX PRO 6000 96GB）消耗 11.20 CU/小时（2026-11-28 `colab usage`）。
- 2026-11-28 第一次开 G4 返回 503 Service Unavailable（暂时没有空闲机器），稍后重试成功。

## 速度优化方案评估（2026-11-28）

依据：首轮 G4 实测 + ComfyUI 0.46 自带模板/节点定义（`probe/`）。
- 实测（Turbo 4 步 LoRA，pruned INT8 主干，NVFP4 文本编码器）：全参考 158 帧约 80 秒、192 帧约 104 秒，首帧图生视频 124 帧约 45 秒；采样约 16.5 秒/步。15 次生成共 1115 秒，约占 44 分钟会话的 42%；本轮共 7.49 CU。
- FastH3 V2/Trim：模板注明只蒸馏了 t2va/fl2va，**Ref2VA 未蒸馏**，只能用于我们的 2 段图生视频；8 步，与现在 4 步 LoRA 相比每段最多省约 8 秒。不值得换。
- FastH3 OmniRef（同一家的参考生视频蒸馏版，`fasth3_omniref_8step_pruned_int8_convrot`，22.2GB，模板 `video_fasth3_ominiref_r2v`）：8 步、euler、SigmaShift 12/3，不会更快；可能画质/参考保真更好，只值得做画质 A/B。
- SGLang + NVFP4 + Sage（whn09/minimax_h3_g7e）：要换整套推理栈；其 768p/20 步 114 秒比我们现在慢。不用。
- "pruned NVFP4 主干"：Comfy-Org/MiniMax-H3 仓库只有 bf16/fp8/int8_convrot/w6a8 主干，NVFP4 只有文本编码器（我们已在用）。
- Sol-Attn / VSA 稀疏注意力：ComfyUI 已内置（`BlockSparseAttention`），官方注明短序列通常 dense 更快，我们每段 4–8 秒，收益有限，可顺手测。
- EasyCache/LazyCache：内置，跳步复用有损画质，现阶段不用。
- "96GB 可全驻留、几乎不用 offload"：对两主干流程不成立，实测 `--highvram` 两主干常驻 OOM（92.75 GiB）。

## 2026-11-29 补充
- `vm_setup.py` 写配置时 `highvram` 一律为 False（两主干常驻会 OOM）。机器上已有旧配置时跑 `vm_fix_highvram.py`：改配置并停掉带 `--highvram` 的 ComfyUI，再跑 `vm_start_comfy.py`。
- `vm_driver.py` 新增 `CMD=cancel JOBS=id1,id2`：把还在排队的任务从 ComfyUI 队列里删掉（正在跑的会中断），本地 watch 会把它记为 error "cancelled"。提示词改了、旧任务还没跑时用它，免得白烧 GPU。
- `review_sheet.sh <run> <job>`：8 帧 480 宽的大拼板，人工查方向、帽子、道具和标志用（自检的 200 宽太小）。
- colab CLI 是 Windows 程序，`/tmp/...` 这类 Git Bash 路径它读不到，要传的脚本放在本目录。
- 第一批实测：G4 11.20 CU/h，开机到关机约 33 分钟、18 个任务（含 2 个撤单），共 5.83 CU。

## 2026-11-29 装机提速（按需下载、先下先开工）
- 一条命令装机并启动 ComfyUI：`python -X utf8 orchestrate.py setup Clip00002 Clip00004W ... --session <s> --run <r>`（在沙箱外、走代理）。它按片段算出本批用到的模式（`MODES`，按排队顺序），只下这些模式要的主干和 LoRA。
- 第一种模式的主干在前台下完就返回、可以开始排队；其他模式的主干在后台接着下（日志 `/content/bg_fetch.log`）。模型文件只在下完后才移进 ComfyUI 目录，不会读到半截文件。
- 任务要的模型还没到位时，`vm_driver` 不提交，返回 `held`；`watch` 每次查状态看 `ready_modes`，到位后自动把暂存任务带原提示词补交（日志 `HELD` / `RELEASE_HELD`）。
- 依赖里去掉了 faster-whisper（用户不用 ASR）。
- 预计：只有一种模式的批次少下约 21GB（约 65 秒）；两种模式的批次开工前等待约 2.5 分钟，第二个主干在第一批生成时下完。实测速度约 310–325 MB/s，换 aria2 帮助不大（截图里 42GB/150 秒约 280 MB/s）。
- 离线自测：`python -X utf8 selftest_setup_held.py`（假的 colab 返回值，验证后台下载脚本、MODES 顺序和暂存任务补交）。还没在真机上跑过，下次开机第一次用时要盯一下。
