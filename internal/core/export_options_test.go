package core

import (
	"testing"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/model"
)

func TestExportEdges(t *testing.T) {
	b := audio.NewBuffer(10, 2, 8)
	copy(b.Channels[0], []float32{0, 0, 1, 1, 1, 1, 1, 0})
	b.Channels[1][1] = .5
	a := Args{"trimDb": -30.0, "padStart": .1, "padEnd": .2, "fadeIn": .2, "fadeOut": .2}
	w, err := exportBounds(b, a)
	if err != nil {
		t.Fatal(err)
	}
	out := w.apply(b)
	if out.Frames() != 9 || out.Channels[0][2] != .5 || out.Channels[0][3] != 1 || out.Channels[0][5] != .5 || out.Channels[0][6] != 0 {
		t.Fatal(out.Channels)
	}
	silent := audio.NewBuffer(10, 2, 8)
	if w.apply(silent).Frames() != 9 {
		t.Fatal("short stem")
	}
	if _, err := exportBounds(silent, a); err == nil {
		t.Fatal("accepted silent mix")
	}
}

func TestPresetOverride(t *testing.T) {
	a := Args{"preset": "streaming", "formats": "ogg", "lufs": -18.0}
	if err := exportSettings(a, &model.Project{}); err != nil {
		t.Fatal(err)
	}
	if a.String("formats") != "ogg" || a.Float("lufs") != -18 || a.Int("rate") != 48000 || a.Int("bits") != 24 {
		t.Fatal(a)
	}
}
