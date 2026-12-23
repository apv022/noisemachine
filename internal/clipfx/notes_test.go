package clipfx

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/model"
)

func TestNoteEdits(t *testing.T) {
	b := analysis.Sing(48000, 2, .004, 23, []analysis.SungNote{{Start: .25, Dur: 1.3, Pitch: 57.3, Vowel: 'a'}}).Stereo()
	note := &model.PitchEdit{Start: .25, End: 1.55, Pitch: 57.3, Target: 57.3, Vibrato: 1}
	c := &model.Clip{PitchEdits: []*model.PitchEdit{note}}
	if HasEdits(c) {
		t.Fatal("detection changed audio")
	}
	render := func() *analysis.PitchTrack {
		out, err := Transform(context.Background(), b, c, b.Frames())
		if err != nil {
			t.Fatal(err)
		}
		pt, err := analysis.TrackPitch(context.Background(), out, analysis.TrackOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return pt
	}
	note.Target = 57
	pt := render()
	sum := 0.
	for i := 0; i < 80; i++ {
		sum += pt.At(.45 + float64(i)/100)
	}
	if err := (sum/80 - 57) * 100; math.Abs(err) > 5 {
		t.Fatalf("pitch error %.1f cents", err)
	}
	note.Mute = true
	if render().At(.8) != 0 {
		t.Fatal("muted note still audible")
	}
	note.Mute = false
	note.Shift = .3
	note.Drift = .5
	note.Vibrato = 0
	note.Formant = 1
	note.Gain = -3
	pt = render()
	if pt.At(.4) != 0 || pt.At(1.7) == 0 {
		t.Fatal("timing edit lost")
	}
}
