# One-off: add the 2026-11-29 《九月的麦浪》 EP001 H3 lessons to the workbench pitfall table via tools/lessons.py
# (user: "全部写入"). Runs each add separately so a dedup refusal on one row does not block the others.
import subprocess, sys, json
TOOLS = r'D:\ProgrammingProjects\nex_drama\short-drama-workbench\漫剧\短剧工具'
SRC = '九月的麦浪 EP001（2026-11-29）'
CONFIRM = '用户 2026-11-29："全部写入"（确认把本次生成复盘的 9 条 H3 规律写入坑表）'
ROWS = [
 dict(phenomenon='全参考里文字写明"坡顶没有战车""人站着不动"，画面照样出现，改三次提示词都去不掉',
      cause='参考生视频照搬参考图的构图和动作：战车参考图本身就是坡面铺满战车、难民沿路走；文字压不过参考图',
      fix='参考图要画成"这一刻该有的样子"；图和文字冲突时改图不改字，或改用首尾帧锁定构图',
      level='观察', count=3, evidence='Clip00004 第 2/3/4 版（runs/20261129-ep001-r2 a1–a3），参考图 P00001 v5'),
 dict(phenomenon='否定描述无效甚至起反作用："没有天线"画出旋翼状大天线，"坡顶没有战车"反而冒出一排',
      cause='推测：否定句里的名词仍被当成要画的内容',
      fix='只写正面描述（"坡顶线干干净净"等）；要排除的东西从参考图或首帧里拿掉',
      level='观察', count=2, evidence='Clip00004 首批 a1（天线变旋翼）；第 2–4 版坡顶战车'),
 dict(phenomenon='大远景里十来像素高的人物"滑行"：腿不动，整体沿路漂移',
      cause='尺度太小画不出迈腿；被画面里同方向运动的战车和尘土带着漂',
      fix='改用 FL2VA，首尾帧里人物用同一块像素锁定；或给人物明确的原地动作',
      level='观察', count=3, evidence='Clip00004 首批 a2、第 2 版、第 4 版（裁切逐帧对比，4 秒漂约 50 像素）'),
 dict(phenomenon='用 FL2VA 首尾帧 + 人物像素锁定，一次解决静止群像滑行和多余物体',
      cause='首尾两帧位置相同，模型只能在中间插值',
      fix='尾帧以首帧为底图改图，只动该动的物体；把首帧人物区域像素贴回尾帧并羽化边缘；用差值图核对；首尾帧裁成准确 16:9',
      level='观察', count=1, evidence='Clip00004W-a1（runs/20261129-ep001-r3），用户"就这一版了"'),
 dict(phenomenon='近景、中景的飞机和坦克被补画标志：机身白十字、棋盘格、条纹，车身乱码字母',
      cause='模型对二战载具的先验；提示词写"素净无标志"不够',
      fix='载具保持远景、剪影或运动模糊，不做机腹或车身特写；出现即重跑或后期遮挡',
      level='规则', count=5, evidence='首批竖版飞机特写 3 次（条纹/棋盘格/十字）；Clip00007 a1 白十字；Clip00009 a1 车身乱码字母'),
 dict(phenomenon='纯天空或大面积天空的镜头里长出漂浮物：半透明人影、篷布、箱子',
      cause='推测：人群参考图里的人和行李渗进天空',
      fix='天空镜头写明"天空干净，只有飞机"；该镜头不需要人群时压低天空占比或不传人群图',
      level='观察', count=2, evidence='Clip00005 a1（天空人影）、a3（马车上方飘篷布和箱子）'),
 dict(phenomenon='一个中景里塞进战车、马车、马和两个人，物体互相粘连：马头长在坦克上、镰刀变扫帚',
      cause='主体太多、彼此重叠',
      fix='一个镜头的主要物体不超过 2–3 个，写明彼此之间隔开的距离',
      level='观察', count=1, evidence='Clip00004 首批 a1 镜头 2'),
 dict(phenomenon='写"帽子被风卷走"这类状态变化，模型直接从结果开场（一开始就没帽子）',
      cause='retention 里写了"之后不再戴帽"，模型提前执行',
      fix='写明"镜头开始时还戴着……"，再写变化的时刻和过程',
      level='观察', count=1, evidence='Clip00007 a1 镜头 2；a3 加开场状态后正常'),
 dict(phenomenon='惊飞的鸟群画成尖翅剪影，在有飞机的片子里被看成飞机',
      cause='小尺度剪影和飞机形状相近',
      fix='有飞机的片子不用鸟群做预兆，改用尘土、声音和人物反应',
      level='观察', count=1, evidence='Clip00003 a1（用户："第二张图片飞的是鸟吗"）'),
]
results = []
for r in ROWS:
    cmd = [sys.executable, '-I', '-X', 'utf8', 'tools/lessons.py', 'pitfall', '--new-pitfall',
           '--phenomenon', r['phenomenon'], '--cause', r['cause'], '--fix', r['fix'],
           '--source', SRC, '--level', r['level'], '--count', str(r['count']),
           '--evidence', r['evidence'], '--confirm', CONFIRM]
    p = subprocess.run(cmd, cwd=TOOLS, capture_output=True, text=True, encoding='utf-8', errors='replace')
    tail = (p.stdout.strip() or p.stderr.strip()).splitlines()[-1:] or ['']
    results.append((p.returncode, r['phenomenon'][:24], tail[0][:200]))
for rc, ph, msg in results:
    print(rc, ph, '|', msg)
