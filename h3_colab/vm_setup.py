# Runs ON the Colab VM via: colab exec -s <session> -f vm_setup.py --timeout 0
# Installs ComfyUI + deps and downloads MiniMax H3 weights (pruned INT8) for the modes in env MODES (queue order,
# e.g. MODES=r2v,flf): the first mode's backbone downloads in the foreground, the others in the background.
# Normally called via `orchestrate.py setup <clips>`, which computes MODES from the clips.
# Idempotent: re-running skips finished steps.
import os, sys, subprocess, shutil, threading, time

def sh(cmd, **kw):
    print('$', cmd if isinstance(cmd, str) else ' '.join(cmd), flush=True)
    r = subprocess.run(cmd, shell=isinstance(cmd, str), text=True, **kw)
    if r.returncode != 0:
        raise SystemExit(f'command failed ({r.returncode}): {cmd}')
    return r

def out(cmd):
    return subprocess.run(cmd, shell=True, text=True, capture_output=True).stdout.strip()

t0 = time.time()
print('=== GPU ===', flush=True)
print(out('nvidia-smi --query-gpu=name,memory.total,driver_version,compute_cap --format=csv'), flush=True)
info = out(f'{sys.executable} -c "import torch;p=torch.cuda.get_device_properties(0);'
           f'print(p.name,round(p.total_memory/1024**3,1),p.major,p.minor,torch.__version__,torch.version.cuda)"')
print('torch view:', info, flush=True)
name_vram = info.split()
vram = float(name_vram[-5]); major, minor = int(name_vram[-4]), int(name_vram[-3]); tcuda = name_vram[-1]
assert vram >= 75, f'VRAM only {vram} GB'
BLACKWELL = (major, minor) >= (12, 0)
TE = 'qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors' if BLACKWELL else 'qwen3vl_32b_minimax_h3_int8_convrot.safetensors'
import json as _json
_json.dump({'text_encoder': TE, 'highvram': False, 'gpu': info}, open('/content/h3_config.json', 'w'))
print('arch', (major, minor), '| text encoder:', TE, '| highvram:', False, flush=True)
print(out('df -h /content | tail -1'), flush=True)

# --- ComfyUI ---
if not os.path.exists('/content/ComfyUI/main.py'):
    sh('git clone --depth 1 https://github.com/comfyanonymous/ComfyUI /content/ComfyUI')
print('ComfyUI commit:', out('cd /content/ComfyUI && git log -1 --oneline'), flush=True)

cmaj, cmin = (int(x) for x in tcuda.split('.')[:2])
if (cmaj, cmin) < (12, 8):
    sh([sys.executable, '-m', 'pip', 'install', '-q', '--upgrade', 'torch', 'torchvision', 'torchaudio',
        '--index-url', 'https://download.pytorch.org/whl/cu130'])
else:
    print(f'torch CUDA {tcuda} ok, keep preinstalled torch', flush=True)
sh([sys.executable, '-m', 'pip', 'install', '-q', '-r', '/content/ComfyUI/requirements.txt'])
sh([sys.executable, '-m', 'pip', 'install', '-q', 'huggingface_hub', 'hf_transfer'])  # faster-whisper dropped: ASR off (user)
print('pip done', round(time.time() - t0), 's', flush=True)

# --- weights (2026-11-29: download only what this batch needs; first mode blocks, the rest goes to background) ---
# MODES env, in queue order, e.g. "r2v,flf". r2v -> Ref2VA backbone + LoRA; i2v/flf -> FL2VA backbone + LoRA.
# Measured: ~310-325 MB/s aggregate, so skipping one 19.5 GB backbone saves ~65 s. Files land in place only when
# complete (download dir -> move), so ComfyUI never sees a partial file; vm_driver holds jobs whose model is missing.
os.environ['HF_HUB_ENABLE_HF_TRANSFER'] = '1'
from huggingface_hub import HfApi
MAIN = 'Comfy-Org/MiniMax-H3'
COMMON = [
    ('text_encoders/' + TE,                                              'text_encoders'),
    ('vae/minimax_h3_video_vae_int8_convrot.safetensors',                  'vae'),
    ('vae/minimax_h3_audio_vae_fp32.safetensors',                          'vae'),
]
GROUPS = {
    'ref': [('diffusion_models/minimax_h3_ref2va_pruned_int8_convrot.safetensors', 'diffusion_models'),
            ('loras/minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors',   'loras')],
    'fl':  [('diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors',  'diffusion_models'),
            ('loras/minimax_h3_fl2v_turbo_4step_v1.0_768p_comfyui_bf16.safetensors', 'loras')],
}
MODE_GROUP = {'r2v': 'ref', 'i2v': 'fl', 'flf': 'fl'}
modes = [m.strip() for m in os.environ.get('MODES', 'r2v,i2v').split(',') if m.strip()]
order = list(dict.fromkeys(MODE_GROUP[m] for m in modes))
assert order, 'MODES is empty'
files = set(HfApi().list_repo_files(MAIN))
for p, _ in COMMON + [x for g in order for x in GROUPS[g]]:
    assert p in files, f'missing in repo: {p}'

FETCH = r'''
import os, shutil, sys, json, threading
os.environ['HF_HUB_ENABLE_HF_TRANSFER'] = '1'
from huggingface_hub import hf_hub_download
errors = []
def fetch(path, sub, tag):
    final = f'/content/ComfyUI/models/{sub}/{os.path.basename(path)}'
    if os.path.exists(final):
        print('skip (exists):', final, flush=True); return
    try:
        local = hf_hub_download(repo_id='Comfy-Org/MiniMax-H3', filename=path, local_dir=f'/content/hf_dl_{tag}')
        os.makedirs(os.path.dirname(final), exist_ok=True)
        shutil.move(local, final)
        print(f'done: {final} {os.path.getsize(final)/1024**3:.2f} GB', flush=True)
    except Exception as e:
        errors.append((path, repr(e)))
'''
exec(FETCH)

def run_phase(plan, tag):
    threads = [threading.Thread(target=fetch, args=(p, s, tag), daemon=True) for p, s in plan]
    for t in threads: t.start()
    while any(t.is_alive() for t in threads):
        time.sleep(20)
        print(f'[{round(time.time()-t0)}s] downloading {tag}... disk:', out('df -h /content | tail -1'), flush=True)
    shutil.rmtree(f'/content/hf_dl_{tag}', ignore_errors=True)

print('modes', modes, '| foreground:', order[0], '| background:', order[1:], flush=True)
run_phase(COMMON + GROUPS[order[0]], 'fg')
assert not errors, f'download errors: {errors}'

if order[1:]:  # remaining backbone(s) keep downloading while the first jobs generate
    bg_plan = [x for g in order[1:] for x in GROUPS[g]]
    script = FETCH + f'''
plan = {bg_plan!r}
threads = [threading.Thread(target=fetch, args=(p, s, 'bg'), daemon=True) for p, s in plan]
for t in threads: t.start()
for t in threads: t.join()
shutil.rmtree('/content/hf_dl_bg', ignore_errors=True)
print('BG DONE', 'errors:', errors, flush=True)
'''
    open('/content/bg_fetch.py', 'w').write(script)
    subprocess.Popen([sys.executable, '/content/bg_fetch.py'], stdout=open('/content/bg_fetch.log', 'a'),
                     stderr=subprocess.STDOUT, start_new_session=True)
    print('background download started for', order[1:], '-> /content/bg_fetch.log', flush=True)

print(out("find /content/ComfyUI/models -name '*.safetensors' -exec ls -lh {} \\; | awk '{print $5, $9}'"), flush=True)
print('SETUP OK in', round(time.time() - t0), 's', flush=True)
