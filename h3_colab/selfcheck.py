# Local automatic self-check for one generated clip (technical + contact sheet + first-frame match + ASR flags).
# Usage: python -I -X utf8 selfcheck.py <video.mp4> <out_dir> [--expect-sec S] [--first-frame ref.png] [--asr asr.json]
import argparse, json, os, re, subprocess, sys

def run(cmd):
    return subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')

def probe(path):
    r = run(['ffprobe', '-v', 'error', '-show_entries',
             'format=duration:stream=codec_type,width,height,r_frame_rate,nb_frames,sample_rate,channels',
             '-of', 'json', path])
    d = json.loads(r.stdout or '{}')
    v = next((s for s in d.get('streams', []) if s.get('codec_type') == 'video'), {})
    a = next((s for s in d.get('streams', []) if s.get('codec_type') == 'audio'), None)
    num, den = (v.get('r_frame_rate') or '0/1').split('/')
    return {'duration': round(float(d.get('format', {}).get('duration', 0)), 3), 'width': v.get('width'),
            'height': v.get('height'), 'fps': round(int(num) / max(int(den), 1), 3),
            'audio': bool(a), 'audio_rate': a and a.get('sample_rate'), 'audio_channels': a and a.get('channels')}

def detect(path):
    r = run(['ffmpeg', '-hide_banner', '-nostats', '-i', path, '-vf',
             'blackdetect=d=0.4:pix_th=0.10,freezedetect=n=0.003:d=1.5', '-af', 'ebur128=peak=true', '-f', 'null', '-'])
    log = r.stderr
    black = [(float(a), float(b)) for a, b in re.findall(r'black_start:([\d.]+) black_end:([\d.]+)', log)]
    freeze = re.findall(r'freeze_start: ([\d.]+)', log)
    lufs = re.findall(r'I:\s+(-?[\d.]+) LUFS', log)
    peak = re.findall(r'Peak:\s+(-?[\d.]+) dBFS', log)
    return {'black': black, 'freeze_starts': [float(x) for x in freeze],
            'loudness_lufs': float(lufs[-1]) if lufs else None, 'true_peak_dbfs': float(peak[-1]) if peak else None}

def contact_sheet(path, dur, out_png, n=8):
    # 8 frames (first frame + evenly spaced) in a 4x2 grid, each 200px wide; times listed in the check JSON
    ts = [0.0] + [round(dur * (i + 0.5) / (n - 1), 2) for i in range(n - 1)]
    inputs, filt = [], []
    for i, t in enumerate(ts):
        inputs += ['-ss', str(t), '-i', path]
        filt.append(f'[{i}:v]scale=200:-2,setsar=1[v{i}]')
    layout = '|'.join(f'{c * 200}_{0 if r == 0 else "h0"}' for r in range(2) for c in range(4))
    filt.append(''.join(f'[v{i}]' for i in range(n)) + f'xstack=inputs={n}:layout={layout}')
    r = run(['ffmpeg', '-y', '-hide_banner', '-loglevel', 'error'] + inputs +
            ['-frames:v', '1', '-filter_complex', ';'.join(filt), out_png])
    return {'sheet': out_png if r.returncode == 0 else None, 'sheet_error': r.stderr[-500:] if r.returncode else None, 'times': ts}

def first_frame_ssim(path, ref, w, h):
    r = run(['ffmpeg', '-hide_banner', '-nostats', '-i', path, '-i', ref, '-filter_complex',
             f'[0:v]trim=end_frame=1,setpts=PTS-STARTPTS,scale={w}:{h}[a];'
             f'[1:v]scale={w}:{h}:force_original_aspect_ratio=increase,crop={w}:{h}[b];[a][b]ssim', '-f', 'null', '-'])
    m = re.findall(r'All:([\d.]+)', r.stderr)
    return float(m[-1]) if m else None

def speech_flags(asr):
    if not asr or 'segments' not in asr:
        return {'asr_available': False, 'error': (asr or {}).get('error')}
    sus = [s for s in asr['segments'] if s['text'] and s['no_speech_prob'] < 0.6 and s['avg_logprob'] > -1.2]
    return {'asr_available': True, 'language': asr.get('language'), 'segments': asr['segments'], 'suspected_speech': sus}

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('video'); ap.add_argument('out_dir')
    ap.add_argument('--expect-sec', type=float); ap.add_argument('--first-frame'); ap.add_argument('--asr')
    ap.add_argument('--width', type=int, default=768); ap.add_argument('--height', type=int, default=1344)
    a = ap.parse_args()
    os.makedirs(a.out_dir, exist_ok=True)
    base = os.path.splitext(os.path.basename(a.video))[0]
    res = {'video': a.video, 'probe': probe(a.video)}
    res['detect'] = detect(a.video)
    res['sheet'] = contact_sheet(a.video, res['probe']['duration'], os.path.join(a.out_dir, base + '_sheet.png'))
    if a.first_frame:
        res['first_frame_ssim'] = first_frame_ssim(a.video, a.first_frame, a.width, a.height)
    res['speech'] = speech_flags(json.load(open(a.asr, encoding='utf-8')) if a.asr and os.path.exists(a.asr) else None)
    p, d = res['probe'], res['detect']
    issues = []
    if (p['width'], p['height']) != (a.width, a.height): issues.append(f"分辨率 {p['width']}x{p['height']} ≠ {a.width}x{a.height}")
    if a.expect_sec and p['duration'] + 0.05 < a.expect_sec: issues.append(f"时长 {p['duration']}s 短于计划 {a.expect_sec}s")
    if not p['audio']: issues.append('没有音轨')
    if d['black']: issues.append(f"黑帧 {d['black']}")
    if d['freeze_starts']: issues.append(f"冻帧起点 {d['freeze_starts']}")
    if a.first_frame and (res.get('first_frame_ssim') or 0) < 0.5: issues.append(f"首帧与参考图 SSIM={res.get('first_frame_ssim')} 偏低")
    if res['speech'].get('suspected_speech'): issues.append('疑似人声: ' + ' / '.join(s['text'] for s in res['speech']['suspected_speech'])[:200])
    res['auto_issues'] = issues
    res['auto_pass'] = not issues
    json.dump(res, open(os.path.join(a.out_dir, base + '_check.json'), 'w', encoding='utf-8'), ensure_ascii=False, indent=1)
    print('CHECK', base, 'PASS' if not issues else 'ISSUES', json.dumps(issues, ensure_ascii=False))

if __name__ == '__main__':
    main()
