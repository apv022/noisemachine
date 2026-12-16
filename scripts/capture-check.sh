#!/usr/bin/env bash
# Checks the CLI's device-capture path end to end on Linux with PulseAudio or
# PipeWire's Pulse layer: plays the hummed fixture into a virtual null sink,
# records its monitor through `noisemachine record --device`, transcribes it,
# and compares the notes with transcribing the same file from stdin.
#
#   scripts/capture-check.sh [PROJECT_DIR]
#
# This exercises the real helper (parec), the device pipe and the analysis on
# captured PCM. It is a virtual device, not a microphone: it proves the path,
# not a particular sound card. Needs: pulseaudio (or pipewire-pulse), parec,
# paplay, pactl, python3, and a built noisemachine (NM=...).
set -euo pipefail
NM=${NM:-noisemachine}
DIR=${1:-./capture-check-song}
FIX=$(dirname "$0")/../testdata/hum-hook.wav
[ -e "$DIR" ] && { echo "refusing to reuse $DIR; pass a new folder"; exit 2; }

started=""
if ! pactl info >/dev/null 2>&1; then
  pulseaudio --daemonize=yes --exit-idle-time=-1 -n \
    -L "module-native-protocol-unix auth-anonymous=1" >/dev/null 2>&1 || true
  started=1; sleep 1
fi
mod=$(pactl load-module module-null-sink sink_name=nm_check sink_properties=device.description=nm_check)
cleanup() { pactl unload-module "$mod" 2>/dev/null || true; [ -n "$started" ] && pulseaudio --kill 2>/dev/null || true; }
trap cleanup EXIT

"$NM" init "$DIR" --name "capture check" >/dev/null
"$NM" --local -C "$DIR" devices | grep -q 'pulse:nm_check.monitor' || { echo "the virtual device was not listed"; exit 1; }
( sleep 1; paplay --device=nm_check "$FIX" ) &
"$NM" --local -C "$DIR" --json record --device pulse:nm_check.monitor --seconds 8 --transcribe > "$DIR/capture.json"
wait
"$NM" --local -C "$DIR" --json record --stdin --format wav --transcribe < "$FIX" > "$DIR/file.json"
python3 - "$DIR" <<'PY'
import json, sys
d = sys.argv[1]
cap = json.load(open(d + '/capture.json'))['result']
fil = json.load(open(d + '/file.json'))['result']
def notes(r):
    if 'transcription' in r: return r['transcription']['notes']
    for x in r.get('results', []):
        x = x.get('result', x)
        if isinstance(x, dict) and 'notes' in x: return x['notes']
a, b = notes(cap), notes(fil)
pa, pb = [n['pitch'] for n in a], [n['pitch'] for n in b]
off = a[0]['start'] - b[0]['start']
worst = max(abs(x['start'] - y['start'] - off) for x, y in zip(a, b)) * 500  # ms at 120 BPM
print(f"captured {cap['stats']['durationSec']} s via parec in {cap['captureSec']:.2f} s wall, peak {cap['stats']['peakDbfs']:.1f} dBFS")
print("capture notes:", pa); print("file notes:   ", pb)
print(f"worst relative onset difference: {worst:.1f} ms")
sys.exit(0 if pa == pb and worst < 20 else 1)
PY
echo "capture check passed"
