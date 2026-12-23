"""Create tiny, original bank fixtures in a temporary test directory."""
import io
import math
from pathlib import Path
import struct
import sys
import tarfile
import wave
import zipfile

folder = Path(sys.argv[1])
pcm = b"".join(struct.pack("<h", round(10000 * math.sin(i * math.pi / 50))) for i in range(8820))
audio = io.BytesIO()
with wave.open(audio, "wb") as wav:
    wav.setparams((1, 2, 44100, 0, "NONE", ""))
    wav.writeframes(pcm)
with zipfile.ZipFile(folder / "map.zip", "w") as bank:
    bank.writestr("Keys/test.sfz", "<group> lokey=C2 hikey=C7 pitch_keycenter=A4\n"
                  "<region> sample=key.wav hivel=63\n<region> sample=key.wav lovel=64 tune=-10")
    bank.writestr("Keys/key.wav", audio.getvalue())
with zipfile.ZipFile(folder / "invalid.zip", "w") as bank:
    bank.writestr("map.sfz", "<region> key=C4 sample=../../other.wav")
with tarfile.open(folder / "kit.h2drumkit", "w:gz") as bank:
    for name, content in [("drumkit.xml", b"""<drumkit_info><name>Test</name><license>CC0</license>
      <instrumentList><instrument><midiOutNote>69</midiOutNote><instrumentComponent>
      <layer><filename>a.wav</filename></layer></instrumentComponent></instrument>
      </instrumentList></drumkit_info>"""), ("a.wav", audio.getvalue())]:
        entry = tarfile.TarInfo("Test/" + name)
        entry.size = len(content)
        bank.addfile(entry, io.BytesIO(content))


def chunk(name, data):
    return name + struct.pack("<I", len(data)) + data + bytes(len(data) % 2)


inst = struct.pack("<20sH20sH", b"Test", 0, b"EOI", 1)
gens = struct.pack("<HHHHHH", 43, 96 * 256 + 36, 53, 0, 0, 0)
samples = struct.pack("<20sIIIIIBbHH", b"Wave", 0, 8820, 100, 8700, 44100, 69, 0, 0, 1)
sdta = chunk(b"LIST", b"sdta" + chunk(b"smpl", pcm + bytes(92)))
pdta = chunk(b"LIST", b"pdta" + chunk(b"inst", inst)
             + chunk(b"ibag", struct.pack("<HHHH", 0, 0, 2, 0))
             + chunk(b"igen", gens) + chunk(b"shdr", samples + bytes(46)))
(folder / "tone.sf2").write_bytes(chunk(b"RIFF", b"sfbk" + sdta + pdta))
