"""Make and verify a short song through only Noise Machine's public CLI."""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

nm = os.environ.get("NM", "noisemachine")
song = Path(tempfile.mkdtemp(prefix="nm-agent-")) / "song"
print(song, flush=True)


def output(*cmd, data=None):
    return subprocess.check_output(cmd, input=data)


def discover(*args):
    return json.loads(output(nm, "--json", *args))


commands = {c["name"] for c in discover("capabilities")["commands"]}
checked = set()


def call(name, /, **args):
    assert name in commands, name
    schema = discover("schema", name)
    assert set(schema.get("required", [])) <= args.keys() <= schema["properties"].keys(), name
    checked.add(name)
    flags = []
    for key, value in args.items():
        flags.extend(["--" + key, str(value)])
    result = output(nm, "--local", "-C", song, "--json", *name.split("."), *flags)
    return json.loads(result)["result"]


output(nm, "init", song, "--name", "Night tram")
call("project.set", tempo=112, key="D", scale="minor")
# The stdin adapter imports the WAV and runs transcription in a single invocation.
hum = Path(__file__).resolve().parents[1] / "testdata" / "hum-hook.wav"
output(nm, "--local", "-C", song, "record", "--stdin", "--name", "Window",
       "--transcribe", "--align-start", data=hum.read_bytes())
raw, keys = call("state.get")["tracks"]
lead = keys["clips"][0]
note = lead["notes"][1]
call("note.set", clip=lead["id"], notes=note["id"], semitones=2)
assert call("state.get")["tracks"][1]["clips"][0]["notes"][1]["pitch"] == note["pitch"] + 2
voice = raw["clips"][0]["id"]
call("vocal.detect", clip=voice)
call("vocal.snap", clip=voice, strength=0.85)
call("fx.add", track=keys["id"], type="delay", mix=0.18)
intro = call("section.add", name="Window", start=0, length=8)
call("section.duplicate", section=intro["id"], name="Platform")
call("mix.auto")
call("track.set", track=keys["id"], pan=-0.22)
call("master.auto", target="streaming")
call("tags.set", title="Night tram", artist="Lantern")
call("tags.set", title="Discard")
assert call("tags.get")["title"] == "Discard"
call("undo")
assert call("tags.get")["title"] == "Night tram"
call("render.export", name="station", formats="wav,flac,mp3")
for ext in ("wav", "mp3", "flac"):
    path = song / "renders" / "station" / ("mix." + ext)
    tags = json.loads(output("ffprobe", "-v", "error", "-of", "json", "-show_entries",
                             "format_tags=title,artist", path))["format"]["tags"]
    tags = {k.lower(): v for k, v in tags.items()}
    assert tags["title"] == "Night tram" and tags["artist"] == "Lantern", tags
    report = subprocess.run(["ffmpeg", "-nostdin", "-i", path, "-af", "ebur128=peak=true",
                             "-f", "null", "-"], check=True, capture_output=True, text=True)
    summary = report.stderr.split("Summary:")[-1]
    lu = float(re.search(r"I:\s+([-0-9.]+) LUFS", summary)[1])
    peak = float(re.search(r"Peak:\s+([-0-9.]+) dBFS", summary)[1])
    print(ext, tags, lu, "LUFS", peak, "dBTP")
    assert abs(lu + 14) <= 0.3 and peak <= -1
print(len(commands), "commands discovered,", len(checked), "schemas exercised, undo verified")
