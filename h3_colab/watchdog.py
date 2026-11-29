# Local watchdog: stops the Colab session when there has been no progress for IDLE minutes, or after MAX hours.
# Progress = any line appended to runs/<run>/progress.log by the orchestrator (submit / start / done / error / setup output).
# Must run OUTSIDE the sandbox. Exits once the session is confirmed gone, or when runs/<run>/WATCHDOG_OFF exists.
#   python -I -X utf8 watchdog.py --session ep001-g4 --run RUN [--idle 30] [--max-hours 5]
import argparse, os, shutil, subprocess, time

ap = argparse.ArgumentParser()
ap.add_argument('--session', required=True); ap.add_argument('--run', required=True)
ap.add_argument('--idle', type=float, default=30); ap.add_argument('--max-hours', type=float, default=5)
a = ap.parse_args()
ROOT = os.path.dirname(os.path.abspath(__file__))
RUN = os.path.join(ROOT, 'runs', a.run)
PROG = os.path.join(RUN, 'progress.log')
OFF = os.path.join(RUN, 'WATCHDOG_OFF')
COLAB = shutil.which('colab') or os.path.expanduser(r'~\.local\bin\colab.exe')
os.makedirs(RUN, exist_ok=True)
start = time.time()
if not os.path.exists(PROG):
    open(PROG, 'a').close()

def say(msg):
    line = time.strftime('%Y-%m-%d %H:%M:%S ') + 'WATCHDOG ' + msg
    print(line, flush=True)
    with open(os.path.join(RUN, 'watchdog.log'), 'a', encoding='utf-8') as f:
        f.write(line + '\n')

def colab(args):
    try:
        r = subprocess.run([COLAB] + args, capture_output=True, text=True, encoding='utf-8', errors='replace',
                           timeout=300, stdin=subprocess.DEVNULL)
        return r.returncode, (r.stdout or '') + (r.stderr or '')
    except subprocess.TimeoutExpired:
        return -1, 'timeout'

def session_gone():
    rc, out = colab(['sessions'])
    if rc != 0 or 'ConnectTimeoutError' in out or 'Max retries' in out:
        return None  # unknown (network)
    return a.session not in out

say(f'armed: session={a.session} idle={a.idle}min max={a.max_hours}h')
while True:
    if os.path.exists(OFF):
        say('disabled by WATCHDOG_OFF'); break
    idle_min = (time.time() - os.path.getmtime(PROG)) / 60
    total_h = (time.time() - start) / 3600
    if idle_min >= a.idle or total_h >= a.max_hours:
        reason = f'no progress for {idle_min:.0f} min' if idle_min >= a.idle else f'hard cap {a.max_hours}h reached'
        say(f'STOPPING session: {reason}')
        while True:
            rc, out = colab(['stop', '-s', a.session])
            gone = session_gone()
            say(f'stop rc={rc} gone={gone} {out.strip()[-200:]}')
            if gone:
                say('SESSION_STOPPED'); raise SystemExit(0)
            time.sleep(60)
    time.sleep(60)
