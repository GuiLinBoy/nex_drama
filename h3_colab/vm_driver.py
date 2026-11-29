# Runs ON the Colab VM via:  colab exec -s <session> -f vm_driver.py --env CMD=<submit|status|free> [--env JOBS=...]
# Builds ComfyUI API workflows for MiniMax H3 (r2v = Ref2VA reference-to-video, i2v = FL2VA strict first frame),
# queues them on the local ComfyUI (127.0.0.1:8188), reports progress, collects outputs, runs a speech check (ASR).
import os, json, time, shutil, glob, urllib.request, urllib.error

API = 'http://127.0.0.1:8188'
STATE = '/content/jobs/state.json'
OUT = '/content/out'
DRIVE_OUT = '/content/drive/MyDrive/MiniMax_H3_Workspace/output/九月的麦浪_EP001'
MODELS = {
    'r2v': ('minimax_h3_ref2va_pruned_int8_convrot.safetensors', 'minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors'),
    'i2v': ('minimax_h3_fl2va_pruned_int8_convrot.safetensors',  'minimax_h3_fl2v_turbo_4step_v1.0_768p_comfyui_bf16.safetensors'),
    'flf': ('minimax_h3_fl2va_pruned_int8_convrot.safetensors',  'minimax_h3_fl2v_turbo_4step_v1.0_768p_comfyui_bf16.safetensors'),
}
TEXT_ENCODER = (json.load(open('/content/h3_config.json'))['text_encoder'] if os.path.exists('/content/h3_config.json') else 'qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors')
VIDEO_VAE = 'minimax_h3_video_vae_int8_convrot.safetensors'
AUDIO_VAE = 'minimax_h3_audio_vae_fp32.safetensors'

def http(path, data=None, timeout=30):
    req = urllib.request.Request(API + path, data=None if data is None else json.dumps(data).encode(),
                                 headers={'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            body = r.read()
            return json.loads(body) if body else {}
    except urllib.error.HTTPError as e:
        return {'_http_error': e.code, '_body': e.read().decode('utf-8', 'replace')[:4000]}

def frames_for(seconds):
    # same snapping as the official template: >= requested, on the model's 17k+5 grid; trained range starts at 124
    f = max(5, round(seconds * 24))
    f += (5 - f % 17) % 17
    return max(f, 124)

def build(job):
    unet, lora = MODELS[job['mode']]
    steps = job.get('steps', 4 if job.get('lora', True) else 20)
    p = {
        '1': {'class_type': 'UNETLoader', 'inputs': {'unet_name': unet, 'weight_dtype': 'default'}},
        '3': {'class_type': 'CLIPLoader', 'inputs': {'clip_name': TEXT_ENCODER, 'type': 'minimax', 'device': 'default'}},
        '4': {'class_type': 'VAELoader', 'inputs': {'vae_name': VIDEO_VAE}},
        '5': {'class_type': 'VAELoader', 'inputs': {'vae_name': AUDIO_VAE}},
        '12': {'class_type': 'BasicScheduler', 'inputs': {'model': ['1', 0], 'scheduler': 'simple', 'steps': steps, 'denoise': 1.0}},
        '13': {'class_type': 'KSamplerSelect', 'inputs': {'sampler_name': 'res_multistep'}},
        '14': {'class_type': 'RandomNoise', 'inputs': {'noise_seed': int(job['seed'])}},
        '15': {'class_type': 'SamplerCustomAdvanced', 'inputs': {'noise': ['14', 0], 'guider': ['11', 0], 'sampler': ['13', 0],
                                                                 'sigmas': ['12', 0], 'latent_image': ['10', 1]}},
        '16': {'class_type': 'VAEDecode', 'inputs': {'samples': ['15', 0], 'vae': ['4', 0]}},
        '17': {'class_type': 'VAEDecodeAudio', 'inputs': {'samples': ['15', 0], 'vae': ['5', 0]}},
        '18': {'class_type': 'CreateVideo', 'inputs': {'images': ['16', 0], 'audio': ['17', 0], 'fps': 24.0}},
        '19': {'class_type': 'SaveVideo', 'inputs': {'video': ['18', 0], 'filename_prefix': f"h3/{job['job_id']}",
                                                     'format': 'auto', 'codec': 'auto'}},
    }
    model_ref = ['1', 0]
    if job.get('lora', True):
        p['2'] = {'class_type': 'LoraLoaderModelOnly', 'inputs': {'model': ['1', 0], 'lora_name': lora, 'strength_model': 1.0}}
        model_ref = ['2', 0]
    p['11'] = {'class_type': 'BasicGuider', 'inputs': {'model': model_ref, 'conditioning': ['10', 0]}}
    common = {'clip': ['3', 0], 'prompt': job['prompt'], 'width': job['width'], 'height': job['height'],
              'length': frames_for(job['seconds'])}
    if job['mode'] == 'r2v':
        inp = dict(common, vae=['4', 0], audio_vae=['5', 0], ref_image_size='match')
        for i, name in enumerate(job['refs']):
            nid = str(30 + i)
            p[nid] = {'class_type': 'LoadImage', 'inputs': {'image': name}}
            inp[f'ref_images.ref_image_{i}'] = [nid, 0]
        p['10'] = {'class_type': 'MiniMaxH3ReferenceToVideo', 'inputs': inp}
    else:
        p['30'] = {'class_type': 'LoadImage', 'inputs': {'image': job['first_frame']}}
        frames = dict(first_frame=['30', 0])
        if job.get('last_frame'):  # FL2VA: first + last frame (fl2va backbone)
            p['31'] = {'class_type': 'LoadImage', 'inputs': {'image': job['last_frame']}}
            frames['last_frame'] = ['31', 0]
        p['10'] = {'class_type': 'MiniMaxH3ImageToVideo', 'inputs': dict(common, vae=['4', 0], **frames)}
    return p

def load_state():
    return json.load(open(STATE)) if os.path.exists(STATE) else {}

def save_state(s):
    os.makedirs(os.path.dirname(STATE), exist_ok=True)
    json.dump(s, open(STATE + '.tmp', 'w'), ensure_ascii=False, indent=1); os.replace(STATE + '.tmp', STATE)

def model_ready(mode):
    # backbone + LoRA for this mode are in place (vm_setup moves files in only when complete)
    unet, lora = MODELS[mode]
    return (os.path.exists(f'/content/ComfyUI/models/diffusion_models/{unet}')
            and os.path.exists(f'/content/ComfyUI/models/loras/{lora}'))

def submit():
    jobs = json.load(open(os.environ['JOBS']))
    state = load_state()
    out = []
    for job in jobs:
        if not model_ready(job['mode']):  # background download still running: orchestrator holds and resubmits
            out.append({'job_id': job['job_id'], 'ok': False, 'held': True, 'error': 'model_not_ready'}); continue
        r = http('/prompt', {'prompt': build(job), 'client_id': 'h3-orchestrator'})
        if 'prompt_id' in r:
            state[job['job_id']] = {'prompt_id': r['prompt_id'], 'job': job, 'submitted': time.time(),
                                    'frames': frames_for(job['seconds'])}
            out.append({'job_id': job['job_id'], 'prompt_id': r['prompt_id'], 'ok': True})
        else:
            out.append({'job_id': job['job_id'], 'ok': False, 'error': r})
    save_state(state)
    print('SUBMIT_RESULT ' + json.dumps(out, ensure_ascii=False))

_asr = None
def _pcm16k(path):
    # decode with ffmpeg (PyAV in this image is incompatible with faster-whisper's decode_audio)
    import subprocess, numpy as np
    raw = subprocess.run(['ffmpeg', '-v', 'error', '-i', path, '-ac', '1', '-ar', '16000', '-f', 'f32le', '-'],
                         capture_output=True, check=True).stdout
    return np.frombuffer(raw, dtype=np.float32)

def asr(path):
    global _asr
    try:
        if _asr is None:
            from faster_whisper import WhisperModel
            _asr = WhisperModel('small', device='cpu', compute_type='int8')
        segs, info = _asr.transcribe(_pcm16k(path), vad_filter=True, beam_size=1)
        segs = [{'start': round(s.start, 2), 'end': round(s.end, 2), 'text': s.text.strip(),
                 'no_speech_prob': round(s.no_speech_prob, 3), 'avg_logprob': round(s.avg_logprob, 3)} for s in segs]
        return {'language': info.language, 'language_probability': round(info.language_probability, 3), 'segments': segs}
    except Exception as e:
        return {'error': repr(e)}

def reasr():
    # recompute ASR for every collected output (used after fixing the ASR path)
    state = load_state(); out = {}
    for jid, st in state.items():
        if st.get('collected'):
            st['asr'] = asr(st['collected']); out[jid] = st['asr']
    save_state(state)
    print('REASR_RESULT ' + json.dumps(out, ensure_ascii=False))

def status():
    state = load_state()
    q = http('/queue')
    running = {item[1] for item in q.get('queue_running', [])}
    pending = {item[1] for item in q.get('queue_pending', [])}
    os.makedirs(OUT, exist_ok=True)
    report = []
    for jid, st in state.items():
        pid = st['prompt_id']
        row = {'job_id': jid}
        if st.get('cancelled'):
            row.update(status='error', error='cancelled by orchestrator (prompt revised)')
        elif st.get('collected'):
            row.update(status='done', file=st['collected'], asr=st.get('asr'), elapsed=st.get('elapsed'))
        elif pid in running:
            row['status'] = 'running'
        elif pid in pending:
            row['status'] = 'queued'
        else:
            h = http(f'/history/{pid}').get(pid)
            if not h:
                row['status'] = 'unknown'
            else:
                stt = h.get('status', {})
                if stt.get('status_str') == 'error' or not stt.get('completed', False):
                    msgs = [m for m in stt.get('messages', []) if m[0] in ('execution_error', 'execution_interrupted')]
                    row.update(status='error', error=json.dumps(msgs, ensure_ascii=False)[:3000])
                else:
                    files = []
                    for node_out in h.get('outputs', {}).values():
                        for key in ('images', 'videos', 'gifs', 'video'):
                            for f in node_out.get(key, []) or []:
                                if isinstance(f, dict) and f.get('filename'):
                                    files.append(os.path.join('/content/ComfyUI/output', f.get('subfolder', ''), f['filename']))
                    vids = [f for f in files if f.lower().endswith(('.mp4', '.mov', '.webm'))]
                    if not vids:  # fall back to newest file with our prefix
                        vids = sorted(glob.glob(f'/content/ComfyUI/output/h3/{jid}*'), key=os.path.getmtime)[-1:]
                    if not vids:
                        row.update(status='error', error='no output file; outputs=' + json.dumps(h.get('outputs'))[:1500])
                    else:
                        dst = os.path.join(OUT, f'{jid}{os.path.splitext(vids[-1])[1]}')
                        shutil.copy2(vids[-1], dst)
                        st['collected'] = dst
                        ts = [m[1].get('timestamp') for m in stt.get('messages', []) if isinstance(m[1], dict) and m[1].get('timestamp')]
                        st['elapsed'] = round((max(ts) - min(ts)) / 1000, 1) if len(ts) >= 2 else None
                        st['asr'] = None  # ASR disabled by user (2026-11-28): user listens during acceptance
                        if os.path.isdir('/content/drive/MyDrive'):
                            os.makedirs(DRIVE_OUT, exist_ok=True)
                            shutil.copy2(dst, DRIVE_OUT)
                            st['drive'] = True
                        row.update(status='done', file=dst, asr=st['asr'], elapsed=st['elapsed'])
        report.append(row)
    save_state(state)
    print('STATUS_RESULT ' + json.dumps({'jobs': report, 'queue_running': len(running), 'queue_pending': len(pending),
                                         'ready_modes': [m for m in MODELS if model_ready(m)],
                                         'time': time.time()}, ensure_ascii=False))

def cancel():
    # CMD=cancel JOBS=id1,id2 : drop queued prompts (or interrupt the running one) and mark them cancelled
    state = load_state(); q = http('/queue'); out = {}
    running = {item[1] for item in q.get('queue_running', [])}
    pending = {item[1] for item in q.get('queue_pending', [])}
    for jid in [j for j in os.environ.get('JOBS', '').split(',') if j]:
        st = state.get(jid)
        if not st:
            out[jid] = 'not found'; continue
        pid = st['prompt_id']
        if pid in pending:
            http('/queue', {'delete': [pid]}); out[jid] = 'removed from queue'
        elif pid in running:
            http('/interrupt', {}); out[jid] = 'interrupted'
        else:
            out[jid] = 'not queued (already finished?)'
        st['cancelled'] = True
    save_state(state)
    print('CANCEL_RESULT ' + json.dumps(out, ensure_ascii=False))

def free():
    print('FREE_RESULT', http('/free', {'unload_models': True, 'free_memory': True}))

{'submit': submit, 'status': status, 'free': free, 'reasr': reasr, 'cancel': cancel}[os.environ.get('CMD', 'status')]()
