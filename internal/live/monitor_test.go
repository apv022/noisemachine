package live

import (
	"context"
	"math"
	"testing"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/model"
)

func TestMonitorThroughAutotune(t *testing.T) {
	pr := model.New("monitor")
	k, _ := catalog.Effect("autotune")
	params := k.Defaults()
	params["fast"], params["speed"] = 1, 0
	insert := &model.Effect{ID: "f1", Type: "autotune", Mix: 1, Params: params}
	pr.Tracks = []*model.Track{{ID: "t1", Kind: "audio", Armed: true, Input: "1", Output: "master", Inserts: []*model.Effect{insert}}}
	pr.Normalize()
	p := testPlayer(t, pr)
	p.in.open(1, newInputBuffers(1, 48000))
	p.in.setRoutes(p)
	voice := analysis.Sing(48000, 2, 0.005, 3, []analysis.SungNote{{Start: .2, Dur: 1.6, Pitch: 57.32, Vowel: 'a'}})
	out := audio.NewBuffer(48000, 1, voice.Frames())
	for i := 0; i+256 <= voice.Frames(); i += 256 {
		p.block(256, voice.Channels[0][i:i+256], 1)
		copy(out.Channels[0][i:i+256], p.outL[:256])
	}
	pt, err := analysis.TrackPitch(context.Background(), out, analysis.TrackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	for i := 0; i < 100; i++ {
		sum += pt.At(.5 + float64(i)/100)
	}
	cents := sum - 5700
	t.Logf("monitor pitch error %.2f cents", cents)
	if math.Abs(cents) > 5 {
		t.Fatalf("autotune missed A3 by %.2f cents", cents)
	}
}
