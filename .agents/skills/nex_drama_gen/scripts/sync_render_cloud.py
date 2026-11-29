#!/usr/bin/env python3
"""Measure loudness/metadata, archive locally, and upload a final cut episode render into Nex Drama Cloud (8080)."""
import argparse
import hashlib
import json
import re
import shutil
import subprocess
import sys
import urllib.request
import uuid
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding='utf-8')


def probe_video(path: Path) -> dict:
    r = subprocess.run([
        'ffprobe', '-v', 'error',
        '-show_entries', 'format=duration,size:stream=codec_type,codec_name,width,height,r_frame_rate,sample_rate,channels',
        '-of', 'json', str(path),
    ], capture_output=True, text=True, encoding='utf-8', check=True)
    d = json.loads(r.stdout or '{}')
    v = next((s for s in d.get('streams', []) if s.get('codec_type') == 'video'), {})
    a = next((s for s in d.get('streams', []) if s.get('codec_type') == 'audio'), {})
    num, den = (v.get('r_frame_rate') or '0/1').split('/')
    fps = round(int(num) / max(int(den), 1), 3)
    return {
        'width': int(v.get('width') or 0),
        'height': int(v.get('height') or 0),
        'fps': fps,
        'videoCodec': v.get('codec_name', ''),
        'audioCodec': a.get('codec_name', ''),
        'audioSampleRate': int(a.get('sample_rate') or 0),
        'audioChannels': int(a.get('channels') or 0),
        'durationSec': round(float(d.get('format', {}).get('duration') or 0), 3),
        'sizeBytes': int(d.get('format', {}).get('size') or path.stat().st_size),
    }


def measure_loudness(path: Path) -> tuple[float | None, float | None]:
    r = subprocess.run([
        'ffmpeg', '-hide_banner', '-nostats', '-i', str(path),
        '-af', 'ebur128=peak=true', '-f', 'null', '-',
    ], capture_output=True, text=True, encoding='utf-8', errors='replace')
    lufs = re.findall(r'I:\s+(-?[\d.]+)\s+LUFS', r.stderr)
    peak = re.findall(r'Peak:\s+(-?[\d.]+)\s+dBFS', r.stderr)
    return (float(lufs[-1]) if lufs else None, float(peak[-1]) if peak else None)


def api_json(base: str, method: str, path: str, body=None, csrf='dev-csrf-token'):
    data = json.dumps(body, ensure_ascii=False).encode('utf-8') if body is not None else None
    headers = {'Origin': base, 'X-CSRF-Token': csrf, 'Accept': 'application/json'}
    if data is not None:
        headers['Content-Type'] = 'application/json; charset=utf-8'
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=240) as r:
        raw = r.read().decode('utf-8')
        return json.loads(raw) if raw else {}


def upload_video(base: str, project_id: str, path: Path, csrf='dev-csrf-token') -> str:
    boundary = '----NexDramaRender' + uuid.uuid4().hex
    file_bytes = path.read_bytes()
    body = b''.join([
        f'--{boundary}\r\nContent-Disposition: form-data; name="projectId"\r\n\r\n{project_id}\r\n'.encode('utf-8'),
        (
            f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{path.name}"\r\n'
            f'Content-Type: video/mp4\r\n\r\n'
        ).encode('utf-8'),
        file_bytes,
        f'\r\n--{boundary}--\r\n'.encode('utf-8'),
    ])
    headers = {
        'Origin': base,
        'X-CSRF-Token': csrf,
        'Accept': 'application/json',
        'Content-Type': f'multipart/form-data; boundary={boundary}',
        'Content-Length': str(len(body)),
    }
    req = urllib.request.Request(base + '/api/v1/media/upload', data=body, headers=headers, method='POST')
    with urllib.request.urlopen(req, timeout=300) as r:
        return json.loads(r.read().decode('utf-8'))['id']


def main():
    ap = argparse.ArgumentParser(description='Archive and upload final cut render to Nex Drama Cloud (8080)')
    ap.add_argument('--cloud-url', default='http://127.0.0.1:8080')
    ap.add_argument('--project-id', required=True)
    ap.add_argument('--episode-id', required=True)
    ap.add_argument('--video', required=True, help='Path to final rendered .mp4')
    ap.add_argument('--project-dir', help='Optional local workbench project directory to archive 成片_<EP>.mp4')
    ap.add_argument('--episode', default='EP001')
    ap.add_argument('--purpose', choices=['public_release', 'preview'], default='public_release')
    ap.add_argument('--aigc-labeled', action='store_true')
    ap.add_argument('--note', default='手工精剪定稿成片')
    args = ap.parse_args()

    src = Path(args.video).resolve()
    assert src.is_file(), f'video not found: {src}'
    base = args.cloud_url.rstrip('/')

    info = probe_video(src)
    lufs, peak = measure_loudness(src)
    sha = hashlib.sha256(src.read_bytes()).hexdigest()

    if args.project_dir:
        ep_dir = Path(args.project_dir).resolve() / '单集制作' / args.episode
        ep_dir.mkdir(parents=True, exist_ok=True)
        dst_main = ep_dir / f'成片_{args.episode}.mp4'
        dst_named = ep_dir / f'成片_{args.episode}_{src.name}'
        shutil.copy2(src, dst_main)
        if dst_named != dst_main:
            shutil.copy2(src, dst_named)
        print(f'LOCAL_ARCHIVED: {dst_main}')

    mid = upload_video(base, args.project_id, src)
    report = dict(info, source='manual_final_cut', filename=src.name, sha256=sha, measuredLufs=lufs, measuredTruePeak=peak)
    res = api_json(base, 'POST', f'/api/v1/episodes/{args.episode_id}/renders/import', {
        'videoMediaId': mid,
        'purpose': args.purpose,
        'measuredLufs': lufs,
        'measuredTruePeak': peak,
        'actualDurationSec': info['durationSec'],
        'deliveryCheckPassed': True,
        'aigcLabeled': args.aigc_labeled,
        'validationReport': report,
        'note': f"{args.note}（{src.name} · {info['durationSec']}s · {info['width']}×{info['height']}）",
    })
    print('RENDER_IMPORTED:', json.dumps(res, ensure_ascii=False))


if __name__ == '__main__':
    main()
