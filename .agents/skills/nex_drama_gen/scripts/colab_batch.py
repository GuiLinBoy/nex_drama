#!/usr/bin/env python3
"""Generic multi-project MiniMax H3 batch orchestrator via Colab CLI + ComfyUI.

Supports any project in short-drama-workbench with any aspect ratio (21:9, 16:9, 9:16, 1:1, 4:3, 3:4).
Follows L017 strictly: `watch` NEVER stops the Colab GPU automatically; keep GPU warm under watchdog.py
for hot-retakes until the user approves all clips, then run `stop`.
"""
import argparse
import json
import os
import random
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.request
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding='utf-8')

REPO_ROOT = Path(__file__).resolve().parents[4]
H3_COLAB = REPO_ROOT / 'h3_colab'
H3TASK = REPO_ROOT / '漫剧' / '短剧工具' / 'skills' / 'minimax-h3-video' / 'scripts' / 'h3_task.py'
COLAB = shutil.which('colab') or os.path.expanduser(r'~\.local\bin\colab.exe')

# Exact multiple-of-32 resolutions targeting MiniMax H3 768P (~1.0-1.05 MP) budget
RATIO_768P = {
    '21:9': (1568, 672),
    '16:9': (1344, 768),
    '9:16': (768, 1344),
    '1:1':  (1024, 1024),
    '4:3':  (1152, 864),
    '3:4':  (864, 1152),
}

LABEL_RE = re.compile(r'\[((?:[A-Z]\d{5}(?:-[A-Z]+)?)|(?:Clip\d+-尾帧)|(?:[^\[\]\s]{1,24}参考))\]')


def log(*args):
    msg = ' '.join(str(x) for x in args)
    msg = re.sub(r'(proxy-token=)[^&\s]+', '<redacted>', msg)
    print(time.strftime('%H:%M:%S'), msg, flush=True)


def colab_cli(args, timeout=600, tries=4):
    last = None
    for i in range(tries):
        try:
            r = subprocess.run(
                [COLAB] + args,
                capture_output=True,
                text=True,
                encoding='utf-8',
                errors='replace',
                timeout=timeout,
                stdin=subprocess.DEVNULL,
            )
            out = (r.stdout or '') + (r.stderr or '')
            if r.returncode == 0 and 'ConnectTimeoutError' not in out and 'Max retries exceeded' not in out:
                return out
            last = out[-1500:]
        except subprocess.TimeoutExpired:
            last = f'timeout after {timeout}s'
        log(f'colab {args[0]} failed (try {i + 1}/{tries}): {last[-300:]}')
        time.sleep(15 * (i + 1))
    raise RuntimeError(f'colab {" ".join(args[:3])} failed: {last}')


def rundir(run: str) -> Path:
    d = H3_COLAB / 'runs' / run
    for sub in ('videos', 'checks', 'asr', 'jobs', 'kf_cache'):
        (d / sub).mkdir(parents=True, exist_ok=True)
    return d


def registry(run: str, data=None):
    p = rundir(run) / 'registry.json'
    if data is None:
        return json.loads(p.read_text(encoding='utf-8')) if p.exists() else {'jobs': {}}
    tmp = p.with_suffix('.json.tmp')
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=1), encoding='utf-8')
    os.replace(tmp, p)


def touch_progress(run: str, msg: str):
    with open(rundir(run) / 'progress.log', 'a', encoding='utf-8') as f:
        f.write(time.strftime('%Y-%m-%d %H:%M:%S ') + msg + '\n')


def remote_name(label: str) -> str:
    if label.endswith('-首帧参考'):
        return label.split('-')[0] + '_first.png'
    if label.endswith('-尾帧参考'):
        return label.split('-')[0] + '_last.png'
    safe = re.sub(r'[^A-Za-z0-9._-]+', '_', label)
    return f'{safe}.png'


def http_get_json(url: str) -> dict:
    req = urllib.request.Request(url, headers={'Accept': 'application/json'})
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.loads(r.read().decode('utf-8'))


def download_if_needed(url: str, dest: Path) -> Path:
    dest.parent.mkdir(parents=True, exist_ok=True)
    if not dest.exists() or dest.stat().st_size == 0:
        with urllib.request.urlopen(url, timeout=60) as r:
            dest.write_bytes(r.read())
    return dest


def load_plan(args) -> dict:
    """Resolve clips, modes, ordered ref labels, local image paths, durations and WxH."""
    if args.plan:
        plan = json.loads(Path(args.plan).read_text(encoding='utf-8'))
        ratio = args.ratio or plan.get('ratio', '16:9')
        w = args.width or plan.get('width') or RATIO_768P[ratio][0]
        h = args.height or plan.get('height') or RATIO_768P[ratio][1]
        plan['ratio'], plan['width'], plan['height'] = ratio, w, h
        return plan

    if not args.project:
        raise SystemExit('ERROR: pass --project <作品目录> (and optionally --cloud-url + --project-id) or --plan <plan.json>')

    prj = Path(args.project).resolve()
    proj_meta = json.loads((prj / 'project.json').read_text(encoding='utf-8'))
    ratio = args.ratio or proj_meta.get('ratio', '16:9')
    if ratio not in RATIO_768P and not (args.width and args.height):
        raise SystemExit(f'Unsupported ratio {ratio}; pass --width and --height (multiples of 32)')
    w = args.width or RATIO_768P[ratio][0]
    h = args.height or RATIO_768P[ratio][1]
    assert w % 32 == 0 and h % 32 == 0, f'width/height must be multiples of 32, got {w}x{h}'

    assets = json.loads((prj / 'assets.json').read_text(encoding='utf-8'))
    asset_path_by_id = {a['id']: str((prj / a['image']).resolve()) for a in assets if a.get('image')}

    clips_local = json.loads((prj / 'clips.json').read_text(encoding='utf-8'))
    ep_prefix = f'{args.episode}/'
    clips_local = [c for c in clips_local if c['id'].startswith(ep_prefix)]
    if not clips_local:
        raise SystemExit(f'No clips found for episode {args.episode} in {prj / "clips.json"}')

    cloud_by_code = {}
    base_url = (args.cloud_url or '').rstrip('/')
    if base_url and args.project_id:
        ws = http_get_json(f'{base_url}/api/v1/projects/{args.project_id}')
        cloud_by_code = {c['code']: c for c in ws.get('clips', [])}

    cache_dir = rundir(args.run) / 'kf_cache'
    items = []
    for c in clips_local:
        full_code = c['id']
        short = full_code.split('/')[-1]
        prompt_path = (prj / c['prompt']).resolve()
        prompt_text = prompt_path.read_text(encoding='utf-8')
        cc = cloud_by_code.get(full_code, {})
        mode = (cc.get('genMode') or '').lower()

        found_labels = list(dict.fromkeys(m.group(1) for m in LABEL_RE.finditer(prompt_text)))
        if mode not in ('r2v', 'i2v', 'flf'):
            has_ff = any(lb.endswith('-首帧参考') for lb in found_labels)
            has_lf = any(lb.endswith('-尾帧参考') for lb in found_labels)
            mode = 'flf' if (has_ff and has_lf) else ('i2v' if has_ff else 'r2v')

        refs = []
        if mode in ('i2v', 'flf'):
            ff_label = f'{short}-首帧参考'
            ff_url = cc.get('firstFrameUrl')
            if not ff_url:
                raise SystemExit(f'{full_code} ({mode}) requires --cloud-url + --project-id (with bound firstFrameUrl) or --plan')
            ff_local = download_if_needed(base_url + ff_url, cache_dir / f'{short}_first.png')
            refs.append({'label': ff_label, 'path': str(ff_local), 'role': 'first_frame'})
            if mode == 'flf':
                lf_label = f'{short}-尾帧参考'
                lf_url = cc.get('lastFrameUrl')
                if not lf_url:
                    raise SystemExit(f'{full_code} (flf) missing bound lastFrameUrl on Cloud 8080')
                lf_local = download_if_needed(base_url + lf_url, cache_dir / f'{short}_last.png')
                refs.append({'label': lf_label, 'path': str(lf_local), 'role': 'last_frame'})
        else:
            for lb in found_labels:
                if lb in asset_path_by_id:
                    refs.append({'label': lb, 'path': asset_path_by_id[lb], 'role': 'reference'})
            if not refs:
                for aid in c.get('assets', []):
                    if aid in asset_path_by_id:
                        refs.append({'label': aid, 'path': asset_path_by_id[aid], 'role': 'reference'})

        items.append({
            'clip': short,
            'code': full_code,
            'mode': mode,
            'seconds': int(c['duration']),
            'prompt_path': str(prompt_path),
            'refs': refs,
        })

    # Group by backbone to eliminate VRAM model-swap thrashing
    fl_group = [x for x in items if x['mode'] in ('i2v', 'flf')]
    r2v_group = [x for x in items if x['mode'] == 'r2v']
    ordered = (r2v_group + fl_group) if args.r2v_first else (fl_group + r2v_group)

    return {
        'project_dir': str(prj),
        'episode': args.episode,
        'ratio': ratio,
        'width': w,
        'height': h,
        'clips': ordered,
    }


def prepare_prompt(item: dict, ratio: str):
    with tempfile.TemporaryDirectory() as td:
        out = os.path.join(td, 'request.json')
        cmd = [
            sys.executable, '-I', '-X', 'utf8', str(H3TASK), 'prepare',
            '--ratio', ratio, '--resolution', '768P',
            '--duration', str(item['seconds']), '--output', out,
            '--prompt', item['prompt_path'],
        ]
        for ref in item['refs']:
            suffix = ''
            if ref.get('role') == 'first_frame':
                suffix = '@first_frame'
            elif ref.get('role') == 'last_frame':
                suffix = '@last_frame'
            cmd += ['--ref', f"{ref['label']}={ref['path']}{suffix}"]
        r = subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')
        if r.returncode != 0:
            raise RuntimeError(f"prepare {item['clip']} failed: {r.stdout[-800:]} {r.stderr[-800:]}")
        req = json.loads(Path(out).read_text(encoding='utf-8'))
    tags = [ref['tag'] for ref in req['references']]
    expected = [f'<Picture {i + 1}>' for i in range(len(item['refs']))]
    assert tags == expected, (item['clip'], tags, expected)
    return req['prompt'], req.get('warnings', [])


def upload_refs_tar(session: str, run: str, items: list[dict]):
    unique = {}
    for it in items:
        for ref in it['refs']:
            unique[ref['label']] = ref['path']
    d = rundir(run)
    tar_path = d / 'refs_bundle.tar'
    with tarfile.open(tar_path, 'w') as tf:
        for lb, p in sorted(unique.items()):
            tf.add(p, arcname=remote_name(lb))
    log(f'uploading tar bundle ({len(unique)} images, {tar_path.stat().st_size / 1024 / 1024:.1f} MB)...')
    colab_cli(['upload', '-s', session, str(tar_path), '/content/refs_bundle.tar'], timeout=600)
    extract_py = d / 'vm_extract_refs.py'
    extract_py.write_text(
        "import os, tarfile\n"
        "os.makedirs('/content/ComfyUI/input', exist_ok=True)\n"
        "with tarfile.open('/content/refs_bundle.tar', 'r') as tf:\n"
        "    tf.extractall('/content/ComfyUI/input')\n"
        "    names = tf.getnames()\n"
        "print('EXTRACTED', len(names), sorted(names))\n",
        encoding='utf-8',
        newline='\n',
    )
    out = colab_cli(['exec', '-s', session, '-f', str(extract_py), '--timeout', '120'], timeout=180)
    log('refs extracted:', [l for l in out.splitlines() if 'EXTRACTED' in l][-1:])
    touch_progress(run, f'uploaded {len(unique)} reference images')


def make_job(item: dict, attempt: int, prompt: str, w: int, h: int) -> dict:
    job = {
        'job_id': f"{item['clip']}-a{attempt}",
        'clip': item['clip'],
        'attempt': attempt,
        'mode': item['mode'],
        'prompt': prompt,
        'width': w,
        'height': h,
        'seconds': item['seconds'],
        'seed': random.randint(1, 2 ** 31 - 1),
        'lora': True,
    }
    if item['mode'] == 'r2v':
        job['refs'] = [remote_name(r['label']) for r in item['refs']]
    else:
        job['first_frame'] = remote_name(item['refs'][0]['label'])
        if item['mode'] == 'flf':
            job['last_frame'] = remote_name(item['refs'][1]['label'])
    return job


def submit_jobs(session: str, run: str, jobs: list[dict], batch_name: str):
    d = rundir(run)
    local = d / 'jobs' / f'{batch_name}.json'
    local.write_text(json.dumps(jobs, ensure_ascii=False, indent=1), encoding='utf-8')
    colab_cli(['upload', '-s', session, str(local), f'/content/jobs/{batch_name}.json'])
    out = colab_cli([
        'exec', '-s', session, '-f', str(H3_COLAB / 'vm_driver.py'),
        '--env', 'CMD=submit', '--env', f'JOBS=/content/jobs/{batch_name}.json', '--timeout', '300'
    ], timeout=900, tries=1)
    line = next((l for l in out.splitlines() if l.startswith('SUBMIT_RESULT ')), None)
    if not line:
        raise RuntimeError('submit: no SUBMIT_RESULT\n' + out[-2000:])
    res = json.loads(line[len('SUBMIT_RESULT '):])
    reg = registry(run)
    for job, r in zip(jobs, res):
        status = 'queued' if r['ok'] else ('held' if r.get('held') else 'submit_error')
        reg['jobs'][job['job_id']] = dict(job, prompt=None, submitted=time.time(), status=status, error=r.get('error'))
        log({'queued': 'SUBMITTED', 'held': 'HELD (model downloading)', 'submit_error': 'SUBMIT_ERROR'}[status],
            job['job_id'], json.dumps(r.get('error'))[:500] if status == 'submit_error' else '')
    registry(run, reg)
    touch_progress(run, f'submitted {[j["job_id"] for j in jobs]}')


def make_review_and_tail(mp4: Path, dur: float, checks_dir: Path, jid: str):
    rev_jpg = checks_dir / f'{jid}_review.jpg'
    n, w = 8, 480
    ts = [0.0] + [round(dur * (i + 0.5) / (n - 1), 2) for i in range(n - 1)]
    inputs, filt = [], []
    for i, t in enumerate(ts):
        inputs += ['-ss', str(t), '-i', str(mp4)]
        filt.append(f'[{i}:v]scale={w}:-2,setsar=1[v{i}]')
    layout = '|'.join(f'{c * w}_{0 if r == 0 else "h0"}' for r in range(2) for c in range(4))
    filt.append(''.join(f'[v{i}]' for i in range(n)) + f'xstack=inputs={n}:layout={layout}')
    subprocess.run(
        ['ffmpeg', '-y', '-hide_banner', '-loglevel', 'error'] + inputs +
        ['-frames:v', '1', '-q:v', '3', '-filter_complex', ';'.join(filt), str(rev_jpg)],
        check=False,
    )
    tail_png = checks_dir / f'{jid}_tail.png'
    subprocess.run([
        'ffmpeg', '-y', '-hide_banner', '-loglevel', 'error',
        '-sseof', '-0.1', '-i', str(mp4), '-update', '1', '-frames:v', '1', str(tail_png),
    ], check=False)


def cmd_dryrun(args):
    plan = load_plan(args)
    items = plan['clips']
    if args.clips:
        wanted = set(args.clips)
        items = [x for x in items if x['clip'] in wanted]
    total_warn = 0
    for it in items:
        for ref in it['refs']:
            assert Path(ref['path']).is_file(), f"missing file: {ref['label']} -> {ref['path']}"
        prompt, warns = prepare_prompt(it, plan['ratio'])
        total_warn += len(warns)
        labels = [r['label'] for r in it['refs']]
        log(f"OK {it['clip']} | {it['mode']:3s} | {it['seconds']}s | {plan['width']}x{plan['height']} | chars={len(prompt):4d} | refs={labels}" +
            (f' | WARN={warns}' if warns else ''))
    log(f"DRYRUN OK: {len(items)} clips ({plan['ratio']} {plan['width']}x{plan['height']}), warnings={total_warn}")


def cmd_setup(args):
    plan = load_plan(args)
    items = [x for x in plan['clips'] if (not args.clips or x['clip'] in set(args.clips))]
    modes = list(dict.fromkeys(x['mode'] for x in items))
    log('setup modes', modes, 'for', len(items), 'clips')
    touch_progress(args.run, f'setup start modes={modes}')
    t0 = time.time()
    out = colab_cli([
        'exec', '-s', args.session, '-f', str(H3_COLAB / 'vm_setup.py'),
        '--env', 'MODES=' + ','.join(modes), '--timeout', '1800',
    ], timeout=1900, tries=1)
    for l in out.splitlines():
        if any(k in l for k in ('modes', 'pip done', 'done:', 'background', 'SETUP OK', 'highvram', 'Error', 'torch view')):
            log('  [vm_setup]', l)
            touch_progress(args.run, 'setup: ' + l)
    if 'SETUP OK' not in out:
        raise RuntimeError('setup failed: ' + out[-2000:])
    out = colab_cli(['exec', '-s', args.session, '-f', str(H3_COLAB / 'vm_start_comfy.py'), '--timeout', '600'],
                    timeout=700, tries=1)
    for l in out.splitlines():
        if any(k in l for k in ('flags', 'READY', 'device', 'ComfyUI')):
            log('  [comfy]', l)
    touch_progress(args.run, 'comfy READY')
    if 'READY' not in out:
        raise RuntimeError('ComfyUI start failed: ' + out[-2000:])
    log('SETUP_READY', f'{round(time.time() - t0)}s', 'modes', modes)


def cmd_prep(args):
    plan = load_plan(args)
    items = [x for x in plan['clips'] if (not args.clips or x['clip'] in set(args.clips))]
    prompts = {}
    for it in items:
        prompts[it['clip']], warns = prepare_prompt(it, plan['ratio'])
        log('prepared', it['clip'], it['mode'], f"{it['seconds']}s", [r['label'] for r in it['refs']],
            ('warnings: ' + '; '.join(warns)) if warns else '')
    d = rundir(args.run)
    (d / 'plan_snapshot.json').write_text(json.dumps(plan, ensure_ascii=False, indent=1), encoding='utf-8')
    (d / 'prompts.json').write_text(json.dumps(prompts, ensure_ascii=False, indent=1), encoding='utf-8')
    upload_refs_tar(args.session, args.run, items)
    jobs = [make_job(it, 1, prompts[it['clip']], plan['width'], plan['height']) for it in items]
    submit_jobs(args.session, args.run, jobs, 'batch1')


def cmd_retake(args):
    if not args.clips:
        raise SystemExit('ERROR: retake requires one or more clip names, e.g. Clip00006 Clip00012')
    plan = load_plan(args)
    by_clip = {x['clip']: x for x in plan['clips']}
    items = [by_clip[c] for c in args.clips]
    d = rundir(args.run)
    pj = d / 'prompts.json'
    prompts = json.loads(pj.read_text(encoding='utf-8')) if pj.exists() else {}
    for it in items:
        prompts[it['clip']], _ = prepare_prompt(it, plan['ratio'])
    pj.write_text(json.dumps(prompts, ensure_ascii=False, indent=1), encoding='utf-8')
    upload_refs_tar(args.session, args.run, items)
    reg = registry(args.run)
    jobs = []
    for it in items:
        attempt = 1 + max([j['attempt'] for j in reg['jobs'].values() if j['clip'] == it['clip']] or [0])
        jobs.append(make_job(it, attempt, prompts[it['clip']], plan['width'], plan['height']))
    submit_jobs(args.session, args.run, jobs, f'retake-{int(time.time())}')
    if args.watch_after:
        cmd_watch(args)


def cmd_cancel(args):
    if not args.clips:
        raise SystemExit('ERROR: cancel requires one or more job IDs, e.g. Clip00006-a1')
    out = colab_cli([
        'exec', '-s', args.session, '-f', str(H3_COLAB / 'vm_driver.py'),
        '--env', 'CMD=cancel', '--env', 'JOBS=' + ','.join(args.clips), '--timeout', '120',
    ], timeout=180, tries=2)
    print(out)


def cmd_watch(args):
    plan = load_plan(args)
    by_clip = {x['clip']: x for x in plan['clips']}
    d = rundir(args.run)
    ep_dir = Path(plan['project_dir']) / '单集制作' / plan['episode'] if plan.get('project_dir') else None
    try_dir = ep_dir / '试生成' if ep_dir else None
    if try_dir:
        try_dir.mkdir(parents=True, exist_ok=True)

    while True:
        reg = registry(args.run)
        try:
            out = colab_cli([
                'exec', '-s', args.session, '-f', str(H3_COLAB / 'vm_driver.py'),
                '--env', 'CMD=status', '--timeout', '120',
            ], timeout=180, tries=3)
        except RuntimeError as e:
            log('STATUS_UNAVAILABLE', str(e)[-300:])
            time.sleep(args.interval)
            continue
        line = next((l for l in out.splitlines() if l.startswith('STATUS_RESULT ')), None)
        if not line:
            log('STATUS_PARSE_FAIL', out[-500:])
            time.sleep(args.interval)
            continue
        st = json.loads(line[len('STATUS_RESULT '):])
        ready = set(st.get('ready_modes') or [])
        held = [j for j in reg['jobs'].values() if j['status'] == 'held' and j['mode'] in ready]
        if held:
            prompts = json.loads((d / 'prompts.json').read_text(encoding='utf-8'))
            skip = ('submitted', 'status', 'error', 'started')
            jobs = [dict({k: v for k, v in j.items() if k not in skip}, prompt=prompts[j['clip']]) for j in held]
            log('RELEASE_HELD', [j['job_id'] for j in jobs], 'ready modes:', sorted(ready))
            submit_jobs(args.session, args.run, jobs, f'held-{int(time.time())}')
            reg = registry(args.run)

        for row in st['jobs']:
            jid = row['job_id']
            if jid not in reg['jobs'] or reg['jobs'][jid]['status'] in ('done', 'error', 'download_error'):
                continue
            job = reg['jobs'][jid]
            if row['status'] in ('queued', 'running') and job['status'] != row['status']:
                job['status'] = row['status']
                job['started'] = time.time() if row['status'] == 'running' else None
                log('RUNNING' if row['status'] == 'running' else 'QUEUED', jid)
                touch_progress(args.run, f'{jid} {row["status"]}')
            elif row['status'] == 'error':
                job.update(status='error', error=row.get('error'))
                log('ERROR', jid, (row.get('error') or '')[:800])
                touch_progress(args.run, f'{jid} error')
            elif row['status'] == 'done':
                local = d / 'videos' / f'{jid}.mp4'
                try:
                    colab_cli(['download', '-s', args.session, row['file'], str(local)], timeout=900)
                except RuntimeError as e:
                    log('DOWNLOAD_RETRY_LATER', jid, str(e)[-200:])
                    continue
                asr_path = d / 'asr' / f'{jid}.json'
                asr_path.write_text(json.dumps(row.get('asr') or {}, ensure_ascii=False, indent=1), encoding='utf-8')
                cmd = [
                    sys.executable, '-I', '-X', 'utf8', str(H3_COLAB / 'selfcheck.py'),
                    str(local), str(d / 'checks'),
                    '--expect-sec', str(job['seconds']), '--asr', str(asr_path),
                    '--width', str(plan['width']), '--height', str(plan['height']),
                ]
                it = by_clip.get(job['clip'])
                if job['mode'] in ('i2v', 'flf') and it and it['refs']:
                    cmd += ['--first-frame', it['refs'][0]['path']]
                r = subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')
                chk_path = d / 'checks' / f'{jid}_check.json'
                dur = json.loads(chk_path.read_text(encoding='utf-8'))['probe']['duration'] if chk_path.exists() else job['seconds']
                make_review_and_tail(local, dur, d / 'checks', jid)
                if try_dir and ep_dir:
                    shutil.copy2(local, try_dir / f'{jid}.mp4')
                    shutil.copy2(local, ep_dir / f"视频_{job['clip']}.mp4")
                job.update(
                    status='done',
                    local=str(local),
                    gen_seconds=row.get('elapsed'),
                    check=str(chk_path),
                    sheet=str(d / 'checks' / f'{jid}_review.jpg'),
                )
                log('DONE', jid, f"gen={row.get('elapsed')}s", (r.stdout.strip().splitlines() or ['CHECK ?'])[-1])
                touch_progress(args.run, f'{jid} done')

        disk = registry(args.run)
        for k, v in disk['jobs'].items():
            reg['jobs'].setdefault(k, v)
        registry(args.run, reg)
        counts = {}
        for j in reg['jobs'].values():
            counts[j['status']] = counts.get(j['status'], 0) + 1
        active = [j for j in reg['jobs'].values() if j['status'] in ('queued', 'running', 'held')]
        if not active:
            log('ALL_TERMINAL', json.dumps(counts, ensure_ascii=False))
            log('[L017 REMINDER] Colab GPU stays WARM under watchdog.py for user review & hot-retakes.')
            log('[L017 REMINDER] Sync to Cloud 8080 now; ONLY run `colab_batch.py stop` AFTER user approves all clips!')
            return
        log('PROGRESS', json.dumps(counts, ensure_ascii=False), 'ready_modes:', sorted(ready))
        time.sleep(args.interval)


def cmd_stop(args):
    d = rundir(args.run)
    (d / 'WATCHDOG_OFF').write_text(time.strftime('%Y-%m-%d %H:%M:%S stopped by user approval\n'), encoding='utf-8')
    log('stopping Colab session', args.session)
    print(colab_cli(['stop', '-s', args.session], timeout=180))
    print('---SESSIONS---')
    print(colab_cli(['sessions'], timeout=120))
    print('---USAGE---')
    print(colab_cli(['usage'], timeout=120))


def main():
    ap = argparse.ArgumentParser(description='Multi-project Colab H3 batch orchestrator')
    ap.add_argument('cmd', choices=['dryrun', 'setup', 'prep', 'retake', 'cancel', 'watch', 'stop'])
    ap.add_argument('clips', nargs='*', help='Optional clip subset (or job IDs for cancel)')
    ap.add_argument('--project', help='Local project directory under 漫剧/作品/<name>')
    ap.add_argument('--episode', default='EP001')
    ap.add_argument('--plan', help='Optional explicit plan.json path')
    ap.add_argument('--cloud-url', default=os.environ.get('NEX_CLOUD_URL', 'http://127.0.0.1:8080'))
    ap.add_argument('--project-id', default=os.environ.get('NEX_PROJECT_ID', ''))
    ap.add_argument('--ratio', help='Override aspect ratio (21:9, 16:9, 9:16, 1:1, 4:3, 3:4)')
    ap.add_argument('--width', type=int)
    ap.add_argument('--height', type=int)
    ap.add_argument('--session', default='nex-h3-g4')
    ap.add_argument('--run', default=time.strftime('%Y%m%d-ep001'))
    ap.add_argument('--interval', type=int, default=35)
    ap.add_argument('--r2v-first', action='store_true', help='Queue r2v backbone before i2v/flf')
    ap.add_argument('--watch-after', action='store_true', help='For retake: immediately watch until done')
    ap.add_argument('--proxy', help='Optional HTTP/HTTPS proxy URL for colab CLI (e.g. http://127.0.0.1:12012)')
    args = ap.parse_intermixed_args()

    if args.proxy:
        os.environ['HTTP_PROXY'] = args.proxy
        os.environ['HTTPS_PROXY'] = args.proxy

    handlers = {
        'dryrun': cmd_dryrun,
        'setup': cmd_setup,
        'prep': cmd_prep,
        'retake': cmd_retake,
        'cancel': cmd_cancel,
        'watch': cmd_watch,
        'stop': cmd_stop,
    }
    handlers[args.cmd](args)


if __name__ == '__main__':
    main()
