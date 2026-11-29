# Runs ON a CPU Colab VM: install ComfyUI (no weights), start it with --cpu, dump node definitions and
# any MiniMax H3 workflow templates to /content/probe for download. No GPU, no model downloads.
import os, sys, subprocess, json, time, glob, shutil, urllib.request, site

def sh(cmd):
    print('$', cmd, flush=True)
    r = subprocess.run(cmd, shell=True, text=True)
    if r.returncode: raise SystemExit(f'failed: {cmd}')

os.makedirs('/content/probe/templates', exist_ok=True)
if not os.path.exists('/content/ComfyUI/main.py'):
    sh('git clone --depth 1 https://github.com/comfyanonymous/ComfyUI /content/ComfyUI')
sh(f'{sys.executable} -m pip install -q -r /content/ComfyUI/requirements.txt')
print(subprocess.run('cd /content/ComfyUI && git log -1 --oneline && cat comfyui_version.py | tail -2',
                     shell=True, text=True, capture_output=True).stdout, flush=True)

# templates shipped as pip packages
hits = []
for sp in site.getsitepackages() + [site.getusersitepackages()]:
    for f in glob.glob(os.path.join(sp, 'comfyui_workflow_templates*', '**', '*.json'), recursive=True):
        low = os.path.basename(f).lower()
        if 'minimax' in low or 'h3' in low:
            hits.append(f)
        else:
            try:
                if 'minimax_h3' in open(f, encoding='utf-8', errors='ignore').read(200000).lower():
                    hits.append(f)
            except Exception:
                pass
hits = sorted(set(hits))
print('template hits:', len(hits), flush=True)
for f in hits:
    print('  ', f)
    shutil.copy2(f, '/content/probe/templates/' + os.path.basename(f))

# start ComfyUI on CPU just to read node definitions
def up():
    try:
        with urllib.request.urlopen('http://127.0.0.1:8188/object_info', timeout=10) as r:
            return json.load(r)
    except Exception:
        return None
info = up()
if info is None:
    log = open('/content/comfy_cpu.log', 'a')
    subprocess.Popen([sys.executable, 'main.py', '--cpu', '--listen', '127.0.0.1', '--port', '8188'],
                     cwd='/content/ComfyUI', stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
    for i in range(120):
        time.sleep(5)
        info = up()
        if info: break
        if i % 6 == 0: print(f'waiting {i*5}s', flush=True)
    else:
        print(open('/content/comfy_cpu.log').read()[-3000:]); raise SystemExit('ComfyUI did not start')
json.dump(info, open('/content/probe/object_info.json', 'w'), ensure_ascii=False)
h3 = {k: v for k, v in info.items()
      if 'minimax' in k.lower() or 'h3' in k.lower() or 'minimax' in json.dumps(v).lower()}
json.dump(h3, open('/content/probe/h3_nodes.json', 'w'), ensure_ascii=False, indent=1)
print('total nodes', len(info), '| H3-related nodes:', sorted(h3), flush=True)
sh('cd /content/probe && tar czf /content/probe.tgz . && ls -la /content/probe.tgz')
print('PROBE OK')
