# Runs ON the Colab VM: force highvram off (both backbones resident OOMs at ~92.75 GiB on 96 GB)
# and stop a ComfyUI that was started with --highvram, so vm_start_comfy.py can start it again.
import json, os, signal, subprocess, time
p = '/content/h3_config.json'
c = json.load(open(p)); c['highvram'] = False; json.dump(c, open(p, 'w'))
print('CFG text_encoder', c['text_encoder'], 'highvram', c['highvram'])
out = subprocess.run(['pgrep', '-f', 'main.py.*--port 8188'], capture_output=True, text=True).stdout.split()
for pid in out:
    cmd = open(f'/proc/{pid}/cmdline').read().replace('\0', ' ')
    print('running:', pid, cmd)
    if '--highvram' in cmd:
        os.killpg(os.getpgid(int(pid)), signal.SIGTERM); print('stopped', pid)
time.sleep(8)
print('left:', subprocess.run(['pgrep', '-af', 'main.py'], capture_output=True, text=True).stdout.strip() or 'none')
