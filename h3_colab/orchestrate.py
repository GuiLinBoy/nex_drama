# Local orchestrator: prepares H3 jobs from the workbench prompts, drives the Colab VM via the colab CLI,
# downloads results as they finish and runs the automatic self-check. Must run OUTSIDE the sandbox (colab login).
#   python -I -X utf8 orchestrate.py prep   --session ep001-g4 --run RUN            # upload refs, queue all 9 (attempt 1)
#   python -I -X utf8 orchestrate.py retake --session ep001-g4 --run RUN Clip00003 [Clip00005 ...]
#   python -I -X utf8 orchestrate.py watch  --session ep001-g4 --run RUN            # poll/download/check until all terminal
import argparse, json, os, random, shutil, subprocess, sys, tempfile, time

ROOT = os.path.dirname(os.path.abspath(__file__))
# Workbench root: env H3_WORKBENCH, else this folder's parent when it is the workbench checkout (h3_colab/ lives in
# the repo since 2026-11-29), else the original absolute path. 作品/ is git-ignored, so only a checkout that
# actually holds the project data qualifies (a fresh worktree does not).
def _workbench():
    for c in (os.environ.get('H3_WORKBENCH'), os.path.dirname(ROOT), r'D:\ProgrammingProjects\nex_drama\short-drama-workbench'):
        if c and os.path.isdir(os.path.join(c, '漫剧', '作品', '九月的麦浪')):
            return c
    raise SystemExit('workbench with 漫剧/作品/九月的麦浪 not found; set H3_WORKBENCH')
WB = _workbench()
PRJ = os.path.join(WB, '漫剧', '作品', '九月的麦浪')
H3TASK = os.path.join(WB, '漫剧', '短剧工具', 'skills', 'minimax-h3-video', 'scripts', 'h3_task.py')
COLAB = shutil.which('colab') or os.path.expanduser(r'~\.local\bin\colab.exe')
W, H = 1344, 768  # 16:9 768P (2026-11-28 restyle: landscape)
# Clip00004 wide shot as FL2VA (2026-11-29): refugees pixel-locked in both frames, empty crest in both.
FIRST_FRAME_04W = os.path.join(PRJ, '单集制作', 'EP001', '首帧', 'Clip00004-远景首帧-v2-16x9.png')
LAST_FRAME_04W = os.path.join(PRJ, '单集制作', 'EP001', '首帧', 'Clip00004-远景尾帧-v2-16x9-难民锁定.png')
EXTRA_SECONDS = {'Clip00004W': 5}  # sub-shots that are not rows in clips.json
FIRST_FRAME_08 = os.path.join(PRJ, '单集制作', 'EP001', '首帧', 'Clip00008-父子远景首帧-v4-16x9.png')  # v4 (2026-11-29): same world as S00001 v2, refugees far left, sky padded to 16:9
# clip -> (mode, [labels in <Picture N> order]); i2v uses its single label as the strict first frame
PLAN = {
    'Clip00001': ('i2v', ['S00005']),
    'Clip00002': ('r2v', ['C00001-A', 'C00002-A', 'S00006', 'S00001']),
    'Clip00003': ('r2v', ['C00001-A', 'C00002-A', 'S00006', 'S00001']),  # jug shot removed 2026-11-28
    'Clip00004': ('r2v', ['P00001', 'S00001', 'S00006', 'C00001-A', 'C00002-A']),
    'Clip00005': ('r2v', ['P00002', 'S00006', 'C00001-A', 'C00002-A', 'S00001']),
    'Clip00006': ('r2v', ['C00001-A', 'C00002-A', 'P00001', 'S00001']),
    'Clip00007': ('r2v', ['C00001-A', 'C00002-A', 'P00002', 'S00006', 'S00001']),
    'Clip00008': ('i2v', ['Clip00008-首帧参考']),
    'Clip00004W': ('flf', ['Clip00004-首帧参考', 'Clip00004-尾帧参考']),  # wide shot of Clip00004 (FL2VA); shot 2 reused from r2 a3
    'Clip00009': ('r2v', ['C00001-B', 'C00002-A', 'P00001', 'S00002']),
}

import re as _re
def log(*a):
    msg = ' '.join(str(x) for x in a)
    msg = _re.sub(r'(proxy-token=)[^&\s]+', r'<redacted>', msg)
    print(time.strftime('%H:%M:%S'), msg, flush=True)

def colab(args, timeout=600, tries=4):
    last = None
    for i in range(tries):
        try:
            r = subprocess.run([COLAB] + args, capture_output=True, text=True, encoding='utf-8', errors='replace',
                               timeout=timeout, stdin=subprocess.DEVNULL)
            out = (r.stdout or '') + (r.stderr or '')
            if r.returncode == 0 and 'ConnectTimeoutError' not in out and 'Max retries exceeded' not in out:
                return out
            last = out[-1500:]
        except subprocess.TimeoutExpired:
            last = f'timeout after {timeout}s'
        log(f'colab {args[0]} failed (try {i + 1}/{tries}): {last[-300:]}')
        time.sleep(15 * (i + 1))
    raise RuntimeError(f'colab {" ".join(args[:3])} failed: {last}')

def rundir(run):
    d = os.path.join(ROOT, 'runs', run)
    for sub in ('videos', 'checks', 'asr', 'jobs'):
        os.makedirs(os.path.join(d, sub), exist_ok=True)
    return d

def registry(run, data=None):
    p = os.path.join(rundir(run), 'registry.json')
    if data is None:
        return json.load(open(p, encoding='utf-8')) if os.path.exists(p) else {'jobs': {}}
    json.dump(data, open(p + '.tmp', 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
    os.replace(p + '.tmp', p)

def touch_progress(run, msg):
    with open(os.path.join(rundir(run), 'progress.log'), 'a', encoding='utf-8') as f:
        f.write(time.strftime('%Y-%m-%d %H:%M:%S ') + msg + '\n')

def asset_paths():
    assets = json.load(open(os.path.join(PRJ, 'assets.json'), encoding='utf-8'))
    m = {a['id']: os.path.join(PRJ, a['image']) for a in assets}
    m['Clip00008-首帧参考'] = FIRST_FRAME_08
    m['Clip00004-首帧参考'] = FIRST_FRAME_04W
    m['Clip00004-尾帧参考'] = LAST_FRAME_04W
    return m

def remote_name(label):
    special = {'Clip00008-首帧参考': 'Clip00008_ff.png', 'Clip00004-首帧参考': 'Clip00004W_first.png', 'Clip00004-尾帧参考': 'Clip00004W_last.png'}
    return special.get(label, f'{label}.png')

def clip_seconds():
    secs = {c['id'].split('/')[-1]: c['duration'] for c in json.load(open(os.path.join(PRJ, 'clips.json'), encoding='utf-8'))}
    return dict(secs, **EXTRA_SECONDS)

def prepare_prompt(clip, mode, labels, secs, paths):
    with tempfile.TemporaryDirectory() as td:
        out = os.path.join(td, 'request.json')
        cmd = [sys.executable, '-I', '-X', 'utf8', H3TASK, 'prepare', '--ratio', '16:9', '--resolution', '768P',
               '--duration', str(secs), '--output', out,
               '--prompt', os.path.join(PRJ, '单集制作', 'EP001', f'视频_{clip}.prompt.txt')]
        for i, lb in enumerate(labels):
            role = {'i2v': '@first_frame', 'flf': ('@first_frame', '@last_frame')[min(i, 1)]}.get(mode, '')
            cmd += ['--ref', f'{lb}={paths[lb]}{role}']
        r = subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')
        if r.returncode != 0:
            raise RuntimeError(f'prepare {clip} failed: {r.stdout[-800:]} {r.stderr[-800:]}')
        req = json.load(open(out, encoding='utf-8'))
    tags = [ref['tag'] for ref in req['references']]
    assert tags == [f'<Picture {i + 1}>' for i in range(len(labels))], tags
    return req['prompt'], req.get('warnings', [])

def make_job(clip, attempt, prompts):
    mode, labels = PLAN[clip]
    job = {'job_id': f'{clip}-a{attempt}', 'clip': clip, 'attempt': attempt, 'mode': mode,
           'prompt': prompts[clip], 'width': W, 'height': H, 'seconds': clip_seconds()[clip],
           'seed': random.randint(1, 2 ** 31 - 1), 'lora': True}
    if mode == 'r2v':
        job['refs'] = [remote_name(lb) for lb in labels]
    else:
        job['first_frame'] = remote_name(labels[0])
        if mode == 'flf':
            job['last_frame'] = remote_name(labels[1])
    return job

def submit(session, run, jobs, batch_name):
    d = rundir(run)
    local = os.path.join(d, 'jobs', batch_name + '.json')
    json.dump(jobs, open(local, 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
    colab(['upload', '-s', session, local, f'/content/jobs/{batch_name}.json'])
    out = colab(['exec', '-s', session, '-f', os.path.join(ROOT, 'vm_driver.py'), '--env', 'CMD=submit',
                 '--env', f'JOBS=/content/jobs/{batch_name}.json', '--timeout', '300'], timeout=900, tries=1)
    line = next((l for l in out.splitlines() if l.startswith('SUBMIT_RESULT ')), None)
    if not line:
        raise RuntimeError('submit: no result\n' + out[-2000:])
    res = json.loads(line[len('SUBMIT_RESULT '):])
    reg = registry(run)
    for job, r in zip(jobs, res):
        status = 'queued' if r['ok'] else ('held' if r.get('held') else 'submit_error')
        reg['jobs'][job['job_id']] = dict(job, prompt=None, submitted=time.time(), status=status, error=r.get('error'))
        log({'queued': 'SUBMITTED', 'held': 'HELD (model downloading)', 'submit_error': 'SUBMIT_ERROR'}[status], job['job_id'],
            json.dumps(r.get('error'))[:500] if status == 'submit_error' else '')
    registry(run, reg)
    touch_progress(run, f'submitted {[j["job_id"] for j in jobs]}')

def cmd_prep(a):
    paths = asset_paths()
    secs = clip_seconds()
    prompts = {}
    for clip, (mode, labels) in PLAN.items():
        prompts[clip], warns = prepare_prompt(clip, mode, labels, secs[clip], paths)
        log('prepared', clip, mode, labels, ('warnings: ' + '; '.join(warns)) if warns else '')
    json.dump(prompts, open(os.path.join(rundir(a.run), 'prompts.json'), 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
    # upload each distinct reference image once (ASCII remote names)
    needed = sorted({lb for _, labels in PLAN.values() for lb in labels})
    for lb in needed:
        colab(['upload', '-s', a.session, paths[lb], f'/content/ComfyUI/input/{remote_name(lb)}'])
        log('uploaded', lb, '->', remote_name(lb))
    clips = a.clips or list(PLAN)
    submit(a.session, a.run, [make_job(c, 1, prompts) for c in clips], 'batch1')

def cmd_retake(a):
    pj = os.path.join(rundir(a.run), 'prompts.json')
    prompts = json.load(open(pj, encoding='utf-8'))
    paths, secs = asset_paths(), clip_seconds()
    for clip in a.clips:  # always rebuild from the current prompt file (it may have been revised)
        mode, labels = PLAN[clip]
        prompts[clip], _ = prepare_prompt(clip, mode, labels, secs[clip], paths)
    json.dump(prompts, open(pj, 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
    reg = registry(a.run)
    jobs = []
    for clip in a.clips:
        attempt = 1 + max([j['attempt'] for j in reg['jobs'].values() if j['clip'] == clip] or [0])
        jobs.append(make_job(clip, attempt, prompts))
    submit(a.session, a.run, jobs, f'retake-{int(time.time())}')

def cmd_watch(a):
    d = rundir(a.run)
    paths = asset_paths()
    while True:
        reg = registry(a.run)
        try:
            out = colab(['exec', '-s', a.session, '-f', os.path.join(ROOT, 'vm_driver.py'), '--env', 'CMD=status',
                         '--timeout', '120'], timeout=150, tries=3)
        except RuntimeError as e:
            log('STATUS_UNAVAILABLE', str(e)[-300:]); time.sleep(60); continue
        line = next((l for l in out.splitlines() if l.startswith('STATUS_RESULT ')), None)
        if not line:
            log('STATUS_PARSE_FAIL', out[-500:]); time.sleep(60); continue
        st = json.loads(line[len('STATUS_RESULT '):])
        ready = set(st.get('ready_modes') or [])
        held = [j for j in reg['jobs'].values() if j['status'] == 'held' and j['mode'] in ready]
        if held:
            prompts = json.load(open(os.path.join(d, 'prompts.json'), encoding='utf-8'))
            skip = ('submitted', 'status', 'error', 'started')
            jobs = [dict({k: v for k, v in j.items() if k not in skip}, prompt=prompts[j['clip']]) for j in held]
            log('RELEASE_HELD', [j['job_id'] for j in jobs], 'ready modes:', sorted(ready))
            submit(a.session, a.run, jobs, f'held-{int(time.time())}')
            reg = registry(a.run)
        for row in st['jobs']:
            jid = row['job_id']
            if jid not in reg['jobs'] or reg['jobs'][jid]['status'] in ('done', 'error', 'download_error'):
                continue
            job = reg['jobs'][jid]
            if row['status'] in ('queued', 'running') and job['status'] != row['status']:
                job['status'] = row['status']; job['started'] = time.time() if row['status'] == 'running' else None
                log('RUNNING' if row['status'] == 'running' else 'QUEUED', jid); touch_progress(a.run, f'{jid} {row["status"]}')
            elif row['status'] == 'error':
                job.update(status='error', error=row.get('error')); log('ERROR', jid, (row.get('error') or '')[:800])
                touch_progress(a.run, f'{jid} error')
            elif row['status'] == 'done':
                local = os.path.join(d, 'videos', jid + '.mp4')
                try:
                    colab(['download', '-s', a.session, row['file'], local], timeout=900)
                except RuntimeError as e:
                    log('DOWNLOAD_RETRY_LATER', jid, str(e)[-200:]); continue
                asr_path = os.path.join(d, 'asr', jid + '.json')
                json.dump(row.get('asr') or {}, open(asr_path, 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
                cmd = [sys.executable, '-I', '-X', 'utf8', os.path.join(ROOT, 'selfcheck.py'), local, os.path.join(d, 'checks'),
                       '--expect-sec', str(job['seconds']), '--asr', asr_path, '--width', str(W), '--height', str(H)]
                if job['mode'] in ('i2v', 'flf'):
                    cmd += ['--first-frame', paths[PLAN[job['clip']][1][0]]]
                r = subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')
                job.update(status='done', local=local, gen_seconds=row.get('elapsed'),
                           check=os.path.join(d, 'checks', jid + '_check.json'),
                           sheet=os.path.join(d, 'checks', jid + '_sheet.png'))
                log('DONE', jid, f"gen={row.get('elapsed')}s", (r.stdout.strip().splitlines() or ['CHECK ?'])[-1])
                touch_progress(a.run, f'{jid} done')
        disk = registry(a.run)  # merge jobs added by a concurrent retake
        for k, v in disk['jobs'].items():
            reg['jobs'].setdefault(k, v)
        registry(a.run, reg)
        active = [j for j in reg['jobs'].values() if j['status'] in ('queued', 'running', 'held')]
        if not active:
            log('ALL_TERMINAL', json.dumps({k: v['status'] for k, v in reg['jobs'].items()}, ensure_ascii=False))
            return
        time.sleep(a.interval)

def cmd_setup(a):
    clips = a.clips or list(PLAN)
    modes = list(dict.fromkeys(PLAN[c][0] for c in clips))  # queue order: first mode downloads in the foreground
    log('setup modes', modes, 'for', clips)
    t0 = time.time()
    out = colab(['exec', '-s', a.session, '-f', os.path.join(ROOT, 'vm_setup.py'), '--env', 'MODES=' + ','.join(modes),
                 '--timeout', '1500'], timeout=1600, tries=1)
    for l in out.splitlines():
        if any(k in l for k in ('modes', 'pip done', 'done:', 'background', 'SETUP OK', 'highvram', 'Error', 'error')):
            touch_progress(a.run, 'setup: ' + l)
    if 'SETUP OK' not in out:
        raise RuntimeError('setup failed: ' + out[-1500:])
    out = colab(['exec', '-s', a.session, '-f', os.path.join(ROOT, 'vm_start_comfy.py'), '--timeout', '600'], timeout=700, tries=1)
    touch_progress(a.run, 'comfy: ' + ' | '.join(l for l in out.splitlines() if 'flags' in l or 'READY' in l)[:300])
    if 'READY' not in out:
        raise RuntimeError('ComfyUI start failed: ' + out[-1500:])
    log('SETUP_READY', f'{round(time.time() - t0)}s', 'modes', modes)

if __name__ == '__main__':
    ap = argparse.ArgumentParser()
    ap.add_argument('cmd', choices=['setup', 'prep', 'retake', 'watch'])
    ap.add_argument('clips', nargs='*')
    ap.add_argument('--session', required=True)
    ap.add_argument('--run', required=True)
    ap.add_argument('--interval', type=int, default=45)
    a = ap.parse_intermixed_args()
    {'setup': cmd_setup, 'prep': cmd_prep, 'retake': cmd_retake, 'watch': cmd_watch}[a.cmd](a)
