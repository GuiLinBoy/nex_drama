# One-off: record the useful parts of 方知微's X article (2026-11-28, H3 multi-cut on local ComfyUI) in the
# workbench pitfall table via tools/lessons.py. Community claims we have not tested are set to 待验证 right after adding.
# User: "这个也加上，刚那个成片我自己剪辑就行了" (after the summary of the article's usable points).
import subprocess, sys, re
TOOLS = r'D:\ProgrammingProjects\nex_drama\short-drama-workbench\漫剧\短剧工具'
SRC = '社区：方知微 X 长文《MiniMax H3 单段多硬切深度实测》（2026-11-28，x.com/superfang119/status/2126705259137695976）'
CONFIRM = '用户 2026-11-29：看完文章评估后说"这个也加上，刚那个成片我自己剪辑就行了"（把文章里可用的做法连同对白技巧一并写入）'
EV = '作者单卡 RTX PRO 6000 + 本地 ComfyUI 实测，每组 1 次、数据自报；本工作台尚未复现'

def run(args):
    p = subprocess.run([sys.executable, '-I', '-X', 'utf8', 'tools/lessons.py', *args], cwd=TOOLS,
                       capture_output=True, text=True, encoding='utf-8', errors='replace')
    out = (p.stdout + p.stderr).strip()
    return p.returncode, out

NEW = [
 dict(phenomenon='768P 生成时写了胶片颗粒，超分后颗粒被放大成满屏干裂纹',
      cause='超分模型把粗颗粒当纹理放大（社区实测）',
      fix='生成阶段只写干净通透的画面，不写胶片颗粒；颗粒在超分之后的母带阶段统一轻度叠加（同"能后期做的不让模型做"）'),
 dict(phenomenon='4 步蒸馏跑超过 4.5 秒、含硬切的段落：切点不准、多出插镜',
      cause='社区说法：4 步蒸馏只适合约 2 秒的单镜；本工作台见过同类现象（九月的麦浪 Clip00007 多出约 1 秒插镜，Clip00004 写 5.00 秒实切 4.71 秒），因果未验证',
      fix='超过 4.5 秒且含 2 次以上硬切的段落，A/B 试 pika flex ref2va LoRA（6 步）或 fl2v turbo 8 步 LoRA（Comfy-Org/MiniMax-H3 仓库已有）；耗时约增加 50%–100%'),
 dict(phenomenon='首尾帧 FL2VA 中途偏离、结尾向尾帧跳变',
      cause='尾帧里的新状态没有入画的动作链（社区说法）',
      fix='[Shot 1] 写 preserving all positions 先登记会动会响的物体；尾帧新出现的状态逆向写出自然入画的动作；结尾写 The scene settles into the exact composition, lighting, and framing of <Picture 2>.；锚点图的昼夜、人物、机位须与对应镜头描述一致，冲突时模型会自补一刀硬切'),
 dict(phenomenon='跨硬切时台词或歌声被切断；画外音、内心独白时角色乱张嘴',
      cause='社区说法：切镜处默认断句；画外音没有锁定闭口',
      fix='跨硬切续说、续唱用 <scenetrans>（社区说法，非官方文档）；画外音/内心独白在台词后紧跟 while his/her lips remain completely closed.（官方写法）。注意与 #23"</d> 后紧跟的文字被念出来"冲突，需统一验证后再定写法'),
 dict(phenomenon='用 MiniMaxH3AddGuide 在片中任意帧钉一张图（frame_idx 可为负数，从片尾倒数）',
      cause='社区实测：中间锚点在 +1 帧内硬切到位；ComfyUI 0.46 已有该节点',
      fix='需要中途锁定画面时串联 AddGuide；采样器 latent_image 仍连上游 latent（AddGuide 只输出 CONDITIONING，连错报 400）；对嘴镜头第 0 帧的 AddGuide 只连 audio 和 audio_vae、不连 image，否则人物被钉成木偶；能否接在全参考节点后面（同时保留人物参考）待测'),
]

added = []
for r in NEW:
    rc, out = run(['pitfall', '--new-pitfall', '--phenomenon', r['phenomenon'], '--cause', r['cause'], '--fix', r['fix'],
                   '--source', SRC, '--level', '观察', '--count', '1', '--evidence', EV, '--confirm', CONFIRM])
    m = re.search(r'"pitfall_no":\s*(\d+)', out)
    print('add', rc, r['phenomenon'][:20], '->', m.group(1) if m else out[-200:])
    if rc == 0 and m:
        added.append(int(m.group(1)))

# community-only claims: status 待验证 (not 观察 — we have not reproduced them)
for no in added:
    rc, out = run(['pitfall', '--row', str(no), '--status', '待验证', '--source', SRC, '--confirm', CONFIRM])
    print('status', no, rc, '待验证' if rc == 0 else out[-200:])

# independent corroboration of our own rows #30 / #31
for no, st in [(30, '观察（3 次；社区独立佐证：锚点图与文字冲突时模型自补硬切）'),
               (31, '观察（2 次；社区独立佐证：写 no music 反而出音乐）')]:
    rc, out = run(['pitfall', '--row', str(no), '--status', st, '--source', SRC, '--confirm', CONFIRM])
    print('status', no, rc, st if rc == 0 else out[-200:])
