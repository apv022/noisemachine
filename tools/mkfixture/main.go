// Command mkfixture writes the synthetic test takes in testdata/.
//
//	go run ./tools/mkfixture testdata
//
// The takes are generated (a voice-like source with breath, vibrato and room
// noise), so they are original and CC0. They stand in for human takes in the
// automated demos; real microphone takes are tested separately.
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/apv022/noisemachine/internal/analysis"
	"github.com/apv022/noisemachine/internal/audio"
)

func write(path string, b *audio.Buffer) {
	var bb bytes.Buffer
	if _, err := audio.EncodeWAV(&bb, b, audio.EncodeOptions{BitDepth: 16, Dither: true, Seed: 1}); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, bb.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote", path)
}

func main() {
	dir := "testdata"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	os.MkdirAll(dir, 0o755)
	// "hum-hook": D minor phrase at 112 BPM (one beat = 0.5357 s), two bars
	beat := 60.0 / 112
	hook := []analysis.FixtureNote{
		{Start: 0, Dur: 0.9, Pitch: 62}, {Start: 1, Dur: 0.9, Pitch: 65}, {Start: 2, Dur: 1.8, Pitch: 69, VibratoCts: 35},
		{Start: 4, Dur: 0.9, Pitch: 67}, {Start: 5, Dur: 0.45, Pitch: 65}, {Start: 5.5, Dur: 0.45, Pitch: 64}, {Start: 6, Dur: 1.7, Pitch: 62, VibratoCts: 25},
	}
	for i := range hook {
		hook[i].Start = 0.3 + hook[i].Start*beat
		hook[i].Dur *= beat
		hook[i].Amp = 0.45
	}
	write(filepath.Join(dir, "hum-hook.wav"), analysis.MakeFixture(analysis.FixtureSpec{Rate: 48000, Length: 0.3 + 8*beat + 0.4, Seed: 11, NoiseDB: -58, Breaths: [][2]float64{{0.3 + 3.85*beat, 0.12}}, Notes: hook}))
	// "overdub-riff": a higher answering line, four bars
	riff := []analysis.FixtureNote{}
	pitches := []float64{74, 72, 69, 72, 74, 77, 76, 74}
	for i, p := range pitches {
		riff = append(riff, analysis.FixtureNote{Start: float64(i) * 2 * beat, Dur: 1.6 * beat, Pitch: p, Amp: 0.35, VibratoCts: 20})
	}
	write(filepath.Join(dir, "overdub-riff.wav"), analysis.MakeFixture(analysis.FixtureSpec{Rate: 48000, Length: 16*beat + 0.5, Seed: 12, NoiseDB: -60, Notes: riff}))
}
