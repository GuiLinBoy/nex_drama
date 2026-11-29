#!/usr/bin/env python3
"""Idempotently upload Colab/local H3 video takes (MP4 + 4x2 review sheet + tail frame + SelfCheckReport)
into Nex Drama Cloud (8080) via POST /api/v1/clips/{clipId}/takes/import.
"""
import argparse
import json
import mimetypes
import sys
import urllib.request
import uuid
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding='utf-8')


def api_json(base: str, method: str, path: str, body=None, csrf='dev-csrf-token'):
    data = json.dumps(body, ensure_ascii=False).encode('utf-8') if body is not None else None
    headers = {'Origin': base, 'X-CSRF-Token': csrf, 'Accept': 'application/json'}
    if data is not None:
        headers['Content-Type'] = 'application/json; charset=utf-8'
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=180) as r:
        raw = r.read().decode('utf-8')
        return json.loads(raw) if raw else {}


def upload_media(base: str, project_id: str, path: Path, csrf='dev-csrf-token') -> str:
    boundary = '----NexDramaUpload' + uuid.uuid4().hex
    ext = path.suffix.lower()
    mime = {
        '.mp4': 'video/mp4',
        '.jpg': 'image/jpeg',
        '.jpeg': 'image/jpeg',
        '.png': 'image/png',
        '.webp': 'image/webp',
    }.get(ext) or mimetypes.guess_type(path.name)[0] or 'application/octet-stream'
    file_bytes = path.read_bytes()
    body = b''.join([
        f'--{boundary}\r\nContent-Disposition: form-data; name="projectId"\r\n\r\n{project_id}\r\n'.encode('utf-8'),
        (
            f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{path.name}"\r\n'
            f'Content-Type: {mime}\r\n\r\n'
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
    with urllib.request.urlopen(req, timeout=240) as r:
        return json.loads(r.read().decode('utf-8'))['id']


def convert_check(raw: dict) -> tuple[dict, bool]:
    pr = raw.get('probe') or {}
    det = raw.get('detect') or {}
    sh = raw.get('sheet') or {}
    try:
        sr = int(pr.get('audio_rate') or 0)
    except Exception:
        sr = 0
    rep = {
        'probe': {
            'width': pr.get('width', 0),
            'height': pr.get('height', 0),
            'duration': pr.get('duration', 0),
            'sampleRate': sr,
            'channels': pr.get('audio_channels', 0),
            'videoCodec': 'h264',
            'audioCodec': 'aac' if pr.get('audio') else '',
        },
        'blackRanges': det.get('black') or [],
        'freezeStarts': det.get('freeze_starts') or [],
        'loudnessLufs': det.get('loudness_lufs'),
        'truePeakDbfs': det.get('true_peak_dbfs'),
        'firstFrameSsim': raw.get('first_frame_ssim'),
        'sheetTimes': sh.get('times') or [],
        'autoIssues': raw.get('auto_issues') or [],
        'autoPass': bool(raw.get('auto_pass', False)),
    }
    return rep, rep['autoPass']


def main():
    ap = argparse.ArgumentParser(description='Sync Colab run video takes to Nex Drama Cloud (8080)')
    ap.add_argument('--cloud-url', default='http://127.0.0.1:8080')
    ap.add_argument('--project-id', required=True)
    ap.add_argument('--run-dir', required=True, help='Path to h3_colab/runs/<run_name>')
    ap.add_argument('--episode', default='EP001')
    ap.add_argument('--clips', nargs='*', help='Optional clip short names filter (e.g. Clip00006 Clip00012)')
    ap.add_argument('--resolution', default='720P')
    ap.add_argument('--no-select', action='store_true', help='Import as candidate take without overriding selected_take_id')
    ap.add_argument('--note-prefix', default='Colab H3 生成')
    args = ap.parse_args()

    base = args.cloud_url.rstrip('/')
    run_dir = Path(args.run_dir).resolve()
    run_tag = run_dir.name
    reg = json.loads((run_dir / 'registry.json').read_text(encoding='utf-8'))
    prompts_path = run_dir / 'prompts.json'
    prompts = json.loads(prompts_path.read_text(encoding='utf-8')) if prompts_path.exists() else {}

    ws = api_json(base, 'GET', f'/api/v1/projects/{args.project_id}')
    clips_by_code = {c['code']: c for c in ws.get('clips', [])}
    wanted = set(args.clips) if args.clips else None

    jobs_sorted = sorted(
        reg.get('jobs', {}).values(),
        key=lambda j: (j.get('clip', ''), int(j.get('attempt', 0)), j.get('submitted', 0)),
    )

    imported, skipped = 0, 0
    for job in jobs_sorted:
        if job.get('status') != 'done':
            continue
        short = job['clip']
        if wanted and short not in wanted:
            continue
        code = f'{args.episode}/{short}'
        if code not in clips_by_code:
            print(f'[WARN] {code} not found on Cloud 8080, skipping')
            continue
        clip = clips_by_code[code]
        jid = job['job_id']
        existing = clip.get('takes') or []
        if any(t.get('runTag') == run_tag and t.get('providerTaskId') == jid for t in existing):
            print(f'[SKIP] {code} already has {jid} ({run_tag})')
            skipped += 1
            continue

        mp4 = run_dir / 'videos' / f'{jid}.mp4'
        if not mp4.is_file():
            print(f'[WARN] missing video {mp4}, skipping')
            continue
        sheet = run_dir / 'checks' / f'{jid}_review.jpg'
        if not sheet.is_file():
            sheet = run_dir / 'checks' / f'{jid}_sheet.png'
        tail = run_dir / 'checks' / f'{jid}_tail.png'
        chk_file = run_dir / 'checks' / f'{jid}_check.json'

        check_json, auto_pass = ({}, None)
        if chk_file.is_file():
            check_json, auto_pass = convert_check(json.loads(chk_file.read_text(encoding='utf-8')))

        vid_id = upload_media(base, args.project_id, mp4)
        sheet_id = upload_media(base, args.project_id, sheet) if sheet.is_file() else None
        tail_id = upload_media(base, args.project_id, tail) if tail.is_file() else None

        refs = job.get('refs') or []
        if not refs and job.get('first_frame'):
            refs = [job['first_frame']] + ([job['last_frame']] if job.get('last_frame') else [])

        res = api_json(base, 'POST', f"/api/v1/clips/{clip['id']}/takes/import", {
            'mediaId': vid_id,
            'sheetMediaId': sheet_id,
            'endingFrameId': tail_id,
            'runTag': run_tag,
            'genMode': job.get('mode', 'r2v'),
            'resolution': args.resolution,
            'durationSec': int(job.get('seconds', 5)),
            'seed': int(job.get('seed', 0)),
            'steps': 4,
            'useLora': bool(job.get('lora', True)),
            'genSeconds': job.get('gen_seconds'),
            'providerDriver': 'comfyui',
            'providerTaskId': jid,
            'promptSnapshot': prompts.get(short, ''),
            'refSnapshot': refs,
            'checkJson': check_json,
            'autoPass': auto_pass,
            'note': f"{args.note_prefix} · {jid} ({run_tag})",
            'select': not args.no_select,
        })
        imported += 1
        print(f"[OK] {code} ({jid}) -> take a{res['attemptNo']} ({res['takeId']})")

    print(f'DONE: imported={imported}, skipped={skipped}')


if __name__ == '__main__':
    main()
