# Offline self-test for the 2026-11-29 setup change: background-download script, MODES order, held-job release.
# Fakes every colab call; touches only runs/_selftest_held (removed at the end).
import json, os, re, shutil, sys, types
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import orchestrate as o

# 1) the background downloader script that vm_setup writes must compile
src = open(os.path.join(o.ROOT, 'vm_setup.py'), encoding='utf-8').read()
fetch = re.search(r"FETCH = r'''(.*?)'''", src, re.S).group(1)
tail = re.search(r"script = FETCH \+ f'''(.*?)'''", src, re.S).group(1)
bg_plan = [('diffusion_models/x.safetensors', 'diffusion_models'), ('loras/y.safetensors', 'loras')]
script = fetch + eval("f'''" + tail + "'''", {'bg_plan': bg_plan})
compile(script, 'bg_fetch.py', 'exec')
print('1) bg script compiles:', [l for l in script.splitlines() if l.startswith('plan =')][0])

# 2) setup passes MODES in queue order
calls = []
def fake_setup(args, timeout=600, tries=4):
    calls.append(args)
    return 'modes x\nSETUP OK in 1 s' if any('vm_setup.py' in x for x in args) else 'ComfyUI flags: []\nREADY {}'
o.colab = fake_setup
RUN = '_selftest_held'
shutil.rmtree(os.path.join(o.ROOT, 'runs', RUN), ignore_errors=True)
o.cmd_setup(types.SimpleNamespace(session='S', run=RUN, clips=['Clip00002', 'Clip00004W', 'Clip00003']))
print('2) MODES passed:', [x for x in calls[0] if x.startswith('MODES=')])

# 3) a held job is released once its mode is ready, with its prompt restored
d = o.rundir(RUN)
jobs = [{'job_id': 'Clip00002-a1', 'clip': 'Clip00002', 'attempt': 1, 'mode': 'r2v', 'prompt': 'P2', 'seconds': 6},
        {'job_id': 'Clip00004W-a1', 'clip': 'Clip00004W', 'attempt': 1, 'mode': 'flf', 'prompt': 'P4', 'seconds': 5}]
json.dump({'Clip00002': 'P2', 'Clip00004W': 'P4'}, open(os.path.join(d, 'prompts.json'), 'w', encoding='utf-8'))
first = [{'job_id': 'Clip00002-a1', 'ok': True}, {'job_id': 'Clip00004W-a1', 'ok': False, 'held': True, 'error': 'model_not_ready'}]
o.colab = lambda args, timeout=600, tries=4: ('SUBMIT_RESULT ' + json.dumps(first)) if 'CMD=submit' in args else ''
o.submit('S', RUN, jobs, 'batch1')
print('3a) after first submit:', {k: v['status'] for k, v in o.registry(RUN)['jobs'].items()})

step = {'n': 0}
def fake_watch(args, timeout=600, tries=4):
    if 'CMD=status' in args:
        step['n'] += 1
        ready = ['r2v'] if step['n'] == 1 else ['r2v', 'i2v', 'flf']
        rows = [{'job_id': 'Clip00002-a1', 'status': 'running'}]
        if step['n'] >= 3:  # end the loop: both terminal
            rows = [{'job_id': 'Clip00002-a1', 'status': 'error', 'error': 'end'},
                    {'job_id': 'Clip00004W-a1', 'status': 'error', 'error': 'end'}]
        return 'STATUS_RESULT ' + json.dumps({'jobs': rows, 'ready_modes': ready})
    if 'CMD=submit' in args:
        return 'SUBMIT_RESULT ' + json.dumps([{'job_id': 'Clip00004W-a1', 'ok': True}])
    return ''
o.colab = fake_watch
sent = []
real_submit = o.submit
def spy(session, run, js, name):
    sent.append((step['n'], [(j['job_id'], j['prompt'], 'status' in j) for j in js]))
    return real_submit(session, run, js, name)
o.submit = spy
o.cmd_watch(types.SimpleNamespace(session='S', run=RUN, interval=0))
print('3b) resubmitted at status poll #, (job, prompt, leaked status key):', sent)
print('3c) final:', {k: v['status'] for k, v in o.registry(RUN)['jobs'].items()})
shutil.rmtree(os.path.join(o.ROOT, 'runs', RUN), ignore_errors=True)
