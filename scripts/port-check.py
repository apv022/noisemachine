"""Run with NM=/path/to/noisemachine python3 scripts/port-check.py on a disposable host."""
import contextlib
import json
import os
import pathlib
import re
import signal
import socket
import subprocess
import tempfile
import urllib.request

nm = os.environ.get("NM", "noisemachine")


@contextlib.contextmanager
def serve(project, *args):
    process = subprocess.Popen([nm, "serve", "-C", project, "--no-open", *args],
                               stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    try:
        for line in process.stdout:
            match = re.search(r"open: (http://127.0.0.1:[0-9]+/)", line)
            if match:
                url = match.group(1)
                assert urllib.request.urlopen(url, timeout=5).status == 200
                print(args or "default", url)
                yield url
                return
        raise RuntimeError("Server did not start")
    finally:
        if process.poll() is None:
            process.send_signal(signal.SIGINT)
        process.wait(timeout=10)


with tempfile.TemporaryDirectory() as root, socket.socket() as other:
    other.bind(("127.0.0.1", 7777))
    other.listen()
    a, b = (pathlib.Path(root, name) for name in ("first", "second"))
    for p in [a, b]:
        subprocess.run([nm, "init", p], check=True, stdout=subprocess.DEVNULL)
    subprocess.run([nm, "--local", "-C", a, "project", "set", "--tempo", "97",
                    "--lyrics", "line one\nline two"], check=True, stdout=subprocess.DEVNULL)
    saved = (a / "project.json").read_bytes()
    assert json.loads(saved)["tempo"] == 97
    with serve(a) as main:
        assert main == "http://127.0.0.1:7788/"
        with serve(b) as fallback:
            assert fallback != main and ":0/" not in fallback
        result = subprocess.run([nm, "serve", "-C", b, "--no-open", "--addr=127.0.0.1:7788"],
                                timeout=5, capture_output=True, text=True)
        assert result.returncode and "address already in use" in result.stderr
    other.close()
    with serve(a, "--addr", "127.0.0.1:7777") as chosen:
        assert chosen == "http://127.0.0.1:7777/"
    with serve(a, "--addr=127.0.0.1:0") as ephemeral:
        assert ":0/" not in ephemeral
    assert saved == (a / "project.json").read_bytes()
