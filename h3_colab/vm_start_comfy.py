# Runs ON the Colab VM: starts ComfyUI (127.0.0.1:8188, no public exposure) in the background and waits until ready.
import os, subprocess, time, urllib.request, json
os.makedirs('/content/jobs', exist_ok=True)  # upload target for job files

def up():
    try:
        with urllib.request.urlopen('http://127.0.0.1:8188/system_stats', timeout=3) as r:
            return json.load(r)
    except Exception:
        return None

if up():
    print('ComfyUI already running');
else:
    env = dict(os.environ, PYTORCH_CUDA_ALLOC_CONF='expandable_segments:True')
    log = open('/content/comfyui_server.log', 'a')
    cfg = json.load(open('/content/h3_config.json'))
    flags = ['--highvram'] if cfg.get('highvram') else []
    print('ComfyUI flags:', flags, '| TE:', cfg.get('text_encoder'), flush=True)
    p = subprocess.Popen(['python', 'main.py', *flags, '--listen', '127.0.0.1', '--port', '8188'],
                         cwd='/content/ComfyUI', stdout=log, stderr=subprocess.STDOUT, env=env,
                         start_new_session=True)
    print('started pid', p.pid, flush=True)
    for i in range(180):
        time.sleep(5)
        if up():
            break
        if p.poll() is not None:
            print(open('/content/comfyui_server.log').read()[-4000:]); raise SystemExit('ComfyUI exited')
        if i % 6 == 0:
            print(f'waiting {i*5}s ...', flush=True)
    else:
        print(open('/content/comfyui_server.log').read()[-4000:]); raise SystemExit('timeout')
s = up()
print('READY', json.dumps(s.get('system', {}), ensure_ascii=False)[:400])
for d in s.get('devices', []):
    print('device', d.get('name'), round(d.get('vram_total', 0)/1024**3, 1), 'GB')
