#!/usr/bin/env bash
# Acceptance demo B: a whole song from a blank project with the CLI only.
#
#   scripts/demo-b.sh [PROJECT_DIR] [TAKE.wav]
#
# Starts blank, records a hummed take from stdin, transcribes it, fixes a note,
# swaps the instrument, builds drums and bass, records an overdub, arranges two
# contrasting sections, automates a filter, mixes, renders a preview, reopens
# the project and exports WAV, dry + processed stems and MIDI.
# Needs: a built `noisemachine` on PATH (or NM=/path/to/noisemachine).
set -euo pipefail

NM=${NM:-noisemachine}
DIR=${1:-./demo-b-song}
TAKE=${2:-$(dirname "$0")/../testdata/hum-hook.wav}
OVERDUB=${OVERDUB:-$(dirname "$0")/../testdata/overdub-riff.wav}
if [ -e "$DIR" ]; then
  # only replace a folder that is an earlier Noise Machine project, never anything else
  if [ ! -f "$DIR/project.json" ]; then echo "demo-b: $DIR exists and is not a Noise Machine project; pick another folder" >&2; exit 2; fi
  rm -rf "$DIR"
fi

nm() { "$NM" --local -C "$DIR" "$@"; }
# jq-free JSON field reader (python3 is used only by this script, not by the app)
field() { python3 -c 'import json,sys
d=json.load(sys.stdin)
for k in sys.argv[1].split("."):
    d=d[int(k)] if k.isdigit() else d[k]
print(d)' "$1"; }

echo "== 1. blank project, tempo, key"
"$NM" init "$DIR" --name "Demo B"
nm -q project set --tempo 112 --key D --scale minor

echo "== 2. hum a hook (stdin) and transcribe it"
nm -q record --stdin --name hook --transcribe --align-start < "$TAKE"
HUMTRACK=$(nm --json state get | field result.tracks.1.id)       # the instrument track the transcription made
HUMCLIP=$(nm --json state get | field result.tracks.1.clips.0.id)
nm -q track set --track t1 --mute                                  # keep the raw take, but silent

echo "== 3. fix one note by ear: move the 4th note down a semitone"
N4=$(nm --json state get | field result.tracks.1.clips.0.notes.3.id)
nm -q note set --clip "$HUMCLIP" --notes "$N4" --semitones -1

echo "== 4. change the instrument"
nm -q instrument set --track "$HUMTRACK" --type lead --preset lead/saw-lead || nm -q instrument set --track "$HUMTRACK" --type lead
nm -q track set --track "$HUMTRACK" --name "Hook"
nm -q clip set --clip "$HUMCLIP" --length 8

echo "== 5. drums and bass"
DR=$(nm --json track add --instrument drums --name Drums | field result.id)
DC=$(nm --json clip add --track "$DR" --start 0 --length 8 --name "beat A" | field result.id)
nm -q pattern generate --clip "$DC" --style motorik --bars 2 --seed 3
BS=$(nm --json track add --instrument bass --name Bass | field result.id)
BC=$(nm --json clip add --track "$BS" --start 0 --length 8 --name "bass A" | field result.id)
nm -q pattern generate --clip "$BC" --style root-pulse --bars 2 --root D2

echo "== 6. arrange two contrasting sections"
SA=$(nm --json section add --name "A" --start 0 --length 8 | field result.id)
SB=$(nm --json section duplicate --section "$SA" --name "B" | field result.section.id)
# make B different: breakbeat drums, octave-bounce bass, hook up an octave with a ratchet variation
BDC=$(nm --json state get | python3 -c 'import json,sys
d=json.load(sys.stdin)["result"]
for t in d["tracks"]:
    for c in t["clips"]:
        if c["start"]>=8 and t["name"]=="'"Drums"'": print(c["id"])')
nm -q pattern generate --clip "$BDC" --style breakbeat --bars 2 --seed 9 --replace
BBC=$(nm --json state get | python3 -c 'import json,sys
d=json.load(sys.stdin)["result"]
for t in d["tracks"]:
    for c in t["clips"]:
        if c["start"]>=8 and t["name"]=="Bass": print(c["id"])')
nm -q pattern generate --clip "$BBC" --style octave-bounce --bars 2 --root D2 --replace
BHC=$(nm --json state get | python3 -c 'import json,sys
d=json.load(sys.stdin)["result"]
for t in d["tracks"]:
    for c in t["clips"]:
        if c["start"]>=8 and t["name"]=="Hook": print(c["id"])')
nm -q clip transpose --clip "$BHC" --semitones 12 --snap-to-key
nm -q clip vary --clip "$BHC" --kind ratchet --amount 0.3 --seed 4
nm -q marker add --name drop --beat 8

echo "== 7b. record an overdub on a new audio track (latency compensated)"
nm -q record set-latency --ms 12
nm -q record --stdin --name overdub --start 0 < "$OVERDUB"
OD=$(nm --json state get | python3 -c 'import json,sys; d=json.load(sys.stdin)["result"]; print([t["id"] for t in d["tracks"] if t["name"].startswith("Audio overdub")][0])')
nm -q track set --track "$OD" --gain -6 --pan -0.3

echo "== 8. effects, sends, automation"
nm -q fx add --track "$HUMTRACK" --type delay --preset delay/tape-echo || nm -q fx add --track "$HUMTRACK" --type delay
VB=$(nm --json track add --kind bus --name Space | field result.id)
nm -q fx add --track "$VB" --type reverb --mix 1
nm -q send add --track "$HUMTRACK" --bus "$VB" --level -9
nm -q send add --track "$OD" --bus "$VB" --level -14
FX=$(nm --json fx add --track "$BS" --type filter | field result.id)
nm -q fx param --effect "$FX" --param resonance --value 0.5
nm -q automation add-point --track "$BS" --param "fx/$FX/cutoff" --beat 0 --value 300
nm -q automation add-point --track "$BS" --param "fx/$FX/cutoff" --beat 16 --value 4000
nm -q fx add --track "$DR" --type compressor --preset compressor/glue || nm -q fx add --track "$DR" --type compressor

echo "== 9. mix: levels, pan, master limiter"
nm -q track set --track "$DR" --gain -3
nm -q track set --track "$BS" --gain -4
nm -q track set --track "$HUMTRACK" --gain -5 --pan 0.15
nm -q fx add --track master --type limiter
nm -q fx param --effect "$(nm --json state get | field result.master.inserts.0.id)" --param ceiling --value -1

echo "== 10. preview (headless render, plays locally if an output helper exists)"
nm --json preview --tail auto | python3 -c 'import json,sys; r=json.load(sys.stdin)["result"]; print("preview:", r["path"], r["durationSec"], "s, peak", r["peakDbfs"], "dBFS, rendered in", r["renderSec"], "s")'

echo "== 11. save, reopen (fresh process) and check the revision survives"
REV=$(nm --json state get | field result.revision)
REV2=$("$NM" --local -C "$DIR" --json info | field result.revision)
test "$REV" = "$REV2" && echo "reopened at revision $REV2"

echo "== 12. undo/redo round trip"
nm -q undo && nm -q redo

echo "== 13. export mix, stems (processed + dry) and MIDI"
nm --json export --name final --stems both --bits 24 --rate 48000 > "$DIR/export.json"
python3 - "$DIR/export.json" <<'PY'
import json,sys
r=json.load(open(sys.argv[1]))
assert r["ok"], r
res=r["result"]
print("export folder:", res["absFolder"])
for f in res["files"]:
    s=f["stats"]
    print(f"  {f['kind']:5} {f['path']:58} peak {s['peakDbfs']:7.2f} dBFS  true {s['truePeakDbfs']:7.2f}  LUFS {s['lufsIntegrated']:7.2f}  clipped {s['clippedFrames']}")
print("  midi:", res["midi"]["path"], res["midi"]["notes"], "notes")
print("  alignment:", res["alignment"])
print("  tail:", res["tailSec"], "s; render took", res["renderSec"], "s")
PY
echo "done: project in $DIR"
