package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
)

func TestMoveHitGuards(t *testing.T) {
	e := newEngine(t)
	ex(t, e, "project.set", map[string]any{"tempo": 120})
	const sr = 44100
	b := audio.NewBuffer(sr, 2, 2*sr)
	// Right channel only, first impulse at clip time 400 ms after trimming.
	b.Channels[1][sr/2] = .75
	b.Channels[1][sr] = .25
	path := filepath.Join(t.TempDir(), "stereo.wav")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = audio.EncodeWAV(f, b, audio.EncodeOptions{BitDepth: 24})
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	asset := idOfResult(t, ex(t, e, "asset.import", map[string]any{"path": path}))
	track := idOfResult(t, ex(t, e, "track.add", map[string]any{"kind": "audio"}))
	id := idOfResult(t, ex(t, e, "clip.add", map[string]any{"asset": asset, "track": track, "offset": .1, "start": 2, "length": 3}))
	move := func(from, to, shift int) map[string]any {
		return map[string]any{"clip": id, "fromMs": from, "toMs": to, "shiftMs": shift}
	}
	reject := func(cmd string, args map[string]any) {
		t.Helper()
		rev := e.Revision()
		if e.Exec(context.Background(), Request{Command: cmd, Args: args}).OK || rev != e.Revision() {
			t.Fatalf("expected atomic refusal: %s %v", cmd, args)
		}
	}
	reject("clip.move-hit", move(400, 450, 50))  // cut through the transient
	reject("clip.move-hit", move(350, 450, 500)) // crosses the next hit
	reject("clip.move-hit", move(350, 450, -351))
	reject("clip.move-hit", move(350, 450, 1051))
	reject("clip.move-hit", move(450, 350, 10))
	ex(t, e, "clip.move-hit", move(350, 450, 101))
	for k, v := range map[string]any{"reverse": true, "pitch": 1, "loopLength": 1, "offset": .2, "fadeIn": .4, "length": 1} {
		reject("clip.set", map[string]any{"clip": id, k: v})
	}
	reject("clip.split", map[string]any{"ids": []string{id}, "at": 3})
	reject("clip.trim", map[string]any{"clip": id, "start": 2.1})
	reject("project.set", map[string]any{"tempo": 360})
	ex(t, e, "clip.move-hit", move(350, 450, -25))
	if e.Project().Tracks[0].Clips[0].HitMove.ShiftMs != -25 {
		t.Fatal("replacement must use original time")
	}
	ex(t, e, "undo", nil)
	if e.Project().Tracks[0].Clips[0].HitMove.ShiftMs != 101 {
		t.Fatal("undo lost the first move")
	}
}
