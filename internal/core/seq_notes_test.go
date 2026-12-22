package core

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

func fail(t *testing.T, e *Engine, cmd string, args map[string]any) *Error {
	t.Helper()
	r := e.Exec(context.Background(), Request{Command: cmd, Args: args})
	if r.OK {
		t.Fatalf("%s %v should fail", cmd, args)
	}
	return r.Error
}

type j = map[string]any

// melody makes a keys track with one clip; each note is pitch, start, length.
func melody(t *testing.T, length float64, notes ...[3]float64) *Engine {
	e := newEngine(t)
	ex(t, e, "project.set", j{"key": "C", "scale": "major"})
	ex(t, e, "track.add", j{"instrument": "keys"})
	var ns []any
	for _, n := range notes {
		ns = append(ns, j{"pitch": n[0], "start": n[1], "length": n[2], "velocity": 0.8})
	}
	ex(t, e, "clip.add", j{"track": "t1", "start": 0.0, "length": length, "notes": ns})
	return e
}

func clipOf(e *Engine, id string) *model.Clip { c, _ := e.Project().FindClip(id); return c }

func line(e *Engine) string {
	var b strings.Builder
	for _, n := range clipOf(e, "c1").Notes {
		fmt.Fprintf(&b, "%d@%g+%g ", n.Pitch, math.Round(n.Start*1000)/1000, math.Round(n.Length*1000)/1000)
	}
	return strings.TrimSpace(b.String())
}

func TestNoteTools(t *testing.T) {
	scale := [][3]float64{{60, 0, 0.5}, {62, 1, 0.5}, {64, 2, 0.5}, {65, 3, 1}}
	cases := []struct {
		cmd  string
		args j
		in   [][3]float64
		want string
	}{
		{"note.quantize", j{"strength": 0.5}, [][3]float64{{60, 0.1, 0.5}}, "60@0.05+0.5"},
		{"note.quantize", j{"ends": true}, [][3]float64{{60, 0.1, 0.53}}, "60@0+0.75"},
		{"note.quantize", j{"swing": 0.5}, [][3]float64{{60, 0.24, 0.2}, {60, 0.52, 0.2}}, "60@0.375+0.2 60@0.5+0.2"},
		{"note.quantize", j{"grid": 1.0 / 3}, [][3]float64{{60, 0.3, 0.2}}, "60@0.333+0.2"},
		{"note.quantize", j{"window": 0.5}, [][3]float64{{60, 0.05, 0.2}, {60, 0.6, 0.2}}, "60@0+0.2 60@0.6+0.2"},
		{"note.quantize", j{"groove": "mpc-66"}, [][3]float64{{60, 0.24, 0.2}}, "60@0.33+0.2"},
		{"note.legato", nil, scale, "60@0+1 62@1+1 64@2+1 65@3+1"},
		{"note.fill-gaps", j{"max": 0.4}, [][3]float64{{60, 0, 0.7}, {62, 1, 0.5}, {64, 2, 2}}, "60@0+1 62@1+0.5 64@2+2"},
		{"note.chop", j{"grid": 0.25}, [][3]float64{{60, 0, 0.5}}, "60@0+0.25 60@0.25+0.25"},
		{"note.chop", j{"parts": 3}, [][3]float64{{60, 0, 0.75}}, "60@0+0.25 60@0.25+0.25 60@0.5+0.25"},
		{"note.limit-length", j{"max": 0.25}, scale, "60@0+0.25 62@1+0.25 64@2+0.25 65@3+0.25"},
		{"note.invert", j{"axis": "C4"}, scale, "60@0+0.5 58@1+0.5 56@2+0.5 55@3+1"},
		{"note.reverse", nil, scale, "65@0+1 64@1.5+0.5 62@2.5+0.5 60@3.5+0.5"},
		{"note.stretch", j{"factor": 2.0}, [][3]float64{{60, 1, 0.5}}, "60@2+1"},
		{"note.to-scale", nil, [][3]float64{{61, 0, 1}, {64, 1, 1}}, "60@0+1 64@1+1"},
		{"note.to-scale", j{"way": "up"}, [][3]float64{{61, 0, 1}}, "62@0+1"},
		{"note.transpose", j{"steps": 2}, [][3]float64{{60, 0, 1}, {71, 1, 1}}, "64@0+1 74@1+1"},
		{"note.duplicate", j{"count": 2, "semitones": 1}, [][3]float64{{60, 0, 1}}, "60@0+1 61@1+1 62@2+1"},
		{"note.strum", j{"time": 50}, [][3]float64{{60, 0, 1}, {64, 0, 1}, {67, 0, 1}}, "60@0+1 64@0.1+0.9 67@0.2+0.8"},
		{"note.strum", j{"time": 50, "way": "up"}, [][3]float64{{60, 0, 1}, {67, 0, 1}}, "67@0+1 60@0.1+0.9"},
	}
	for _, c := range cases {
		e := melody(t, 4, c.in...)
		a := j{"clip": "c1"}
		for k, v := range c.args {
			a[k] = v
		}
		ex(t, e, c.cmd, a)
		if got := line(e); got != c.want {
			t.Errorf("%s %v\n got %s\nwant %s", c.cmd, c.args, got, c.want)
		}
	}
	e := melody(t, 4, scale...)
	ex(t, e, "note.ramp-velocity", j{"clip": "c1", "from": 0.2, "to": 0.8})
	c := clipOf(e, "c1")
	if c.Notes[0].Velocity != 0.2 || c.Notes[1].Velocity != 0.4 || c.Notes[3].Velocity != 0.8 {
		t.Errorf("ramp: %v %v %v", c.Notes[0].Velocity, c.Notes[1].Velocity, c.Notes[3].Velocity)
	}
	ex(t, e, "note.scale-velocity", j{"clip": "c1", "factor": 0.5, "notes": "n1"})
	if c = clipOf(e, "c1"); c.Notes[0].Velocity != 0.1 || c.Notes[1].Velocity != 0.4 {
		t.Error("scale-velocity touched the wrong notes")
	}
	ex(t, e, "note.humanize", j{"clip": "c1", "timing": 20, "seed": 3})
	a := line(e)
	ex(t, e, "undo", nil)
	ex(t, e, "note.humanize", j{"clip": "c1", "timing": 20, "seed": 3})
	if line(e) != a {
		t.Error("humanise is not repeatable")
	}
	for i, n := range clipOf(e, "c1").Notes {
		if math.Abs(n.Start-scale[i][1]) > 0.0401 {
			t.Errorf("humanise moved note %d to %v", i, n.Start)
		}
	}
	ex(t, e, "note.set", j{"clip": "c1", "notes": "n1", "chance": 0.5, "micro": 0.02, "ratchet": 3, "slide": true, "mute": true, "cents": 15, "lyric": "la"})
	n, _ := clipOf(e, "c1").FindNote("n1")
	if *n.Chance != 0.5 || n.Micro != 0.02 || n.Ratchet != 3 || !n.Slide || !n.Mute || n.Cents != 15 || n.Lyric != "la" {
		t.Errorf("note.set: %+v", n)
	}
}

func TestGrooveTravelsBetweenClips(t *testing.T) {
	e := melody(t, 4, [3]float64{42, 0, 0.1}, [3]float64{42, 0.3, 0.1}, [3]float64{42, 0.5, 0.1}, [3]float64{42, 0.8, 0.1})
	ex(t, e, "note.set", j{"clip": "c1", "notes": "n1", "velocity": 1.0})
	ex(t, e, "groove.extract", j{"clip": "c1", "name": "mine", "length": 1.0})
	ex(t, e, "clip.add", j{"track": "t1", "start": 4.0, "length": 4.0, "notes": []any{j{"pitch": 60, "start": 1.25, "length": 0.2}, j{"pitch": 60, "start": 2, "length": 0.2}}})
	ex(t, e, "groove.apply", j{"clips": "c2", "groove": "mine", "velocity": 1.0})
	c := clipOf(e, "c2")
	if math.Abs(c.Notes[0].Start-1.3) > 1e-6 || c.Notes[1].Start != 2 || c.Notes[1].Velocity <= c.Notes[0].Velocity {
		t.Fatalf("groove: %+v %+v", c.Notes[0], c.Notes[1])
	}
	ex(t, e, "undo", nil)
	ex(t, e, "groove.apply", j{"clips": "c2", "groove": "c1", "micro": true})
	c = clipOf(e, "c2")
	if c.Notes[0].Start != 1.25 || math.Abs(c.Notes[0].Micro-0.05) > 1e-6 {
		t.Fatalf("micro groove: %+v", c.Notes[0])
	}
	if got := render.ClipNotes(e.Project(), c)[0].StartBeat; math.Abs(got-5.3) > 1e-6 {
		t.Fatalf("played at %v", got)
	}
	fail(t, e, "groove.apply", j{"clips": "c2", "groove": "nope"})
}

func TestControllers(t *testing.T) {
	e := melody(t, 4, [3]float64{60, 0, 4})
	ex(t, e, "control.add", j{"clip": "c1", "num": 64, "beat": 1.0, "value": 1.0})
	ex(t, e, "control.draw", j{"clip": "c1", "type": "bend", "start": 0.0, "end": 2.0, "from": 0.0, "to": 2.0, "step": 0.5})
	c := clipOf(e, "c1")
	if len(c.Controls) != 6 {
		t.Fatalf("%d events", len(c.Controls))
	}
	ex(t, e, "control.set", j{"clip": "c1", "type": "bend", "beat": 2.0, "value": -2.0, "to": 3.0})
	ex(t, e, "control.remove", j{"clip": "c1", "type": "bend", "beat": 0.0, "to": 1.0})
	c = clipOf(e, "c1")
	last := c.Controls[len(c.Controls)-1]
	if len(c.Controls) != 4 || last.Beat != 3 || last.Value != -2 {
		t.Fatalf("%+v", c.Controls)
	}
	ex(t, e, "control.draw", j{"clip": "c1", "num": 1, "shape": "sine", "cycle": 2.0})
	ex(t, e, "control.clear", j{"clip": "c1", "all": true})
	if len(clipOf(e, "c1").Controls) != 0 {
		t.Fatal("not cleared")
	}
	fail(t, e, "control.remove", j{"clip": "c1", "beat": 0.0})
}

func TestChordNames(t *testing.T) {
	for in, want := range map[string]string{"Am": "Am", "F#m7": "F#m7", "Bbmaj9": "A#maj9", "G7sus4": "G7sus4", "D/F#": "D/F#", "Cø": "Cm7b5", "Esus": "Esus4", "B": "B", "C5": "C5"} {
		root, typ, bass, err := parseChord(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := ChordName(&model.Chord{Root: root, Type: typ, Bass: bass}); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	for _, bad := range []string{"", "H", "Cfoo", "7"} {
		if _, _, _, err := parseChord(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for style, ps := range progressions {
		for _, p := range ps {
			for _, n := range strings.Fields(p.chords) {
				if _, ok := readRoman(n, 0, p.minor); !ok {
					t.Errorf("%s: %s", style, n)
				}
			}
		}
	}
}

func chordLine(e *Engine) string {
	var out []string
	for _, c := range e.Project().Chords {
		out = append(out, fmt.Sprintf("%s@%g+%g", ChordName(c), c.Start, c.Length))
	}
	return strings.Join(out, " ")
}

func TestChordTrack(t *testing.T) {
	e := melody(t, 4)
	ex(t, e, "chord.add", j{"name": "C", "start": 0.0, "length": 8.0})
	ex(t, e, "chord.add", j{"name": "G7", "start": 2.0, "length": 2.0})
	if got := chordLine(e); got != "C@0+2 G7@2+2 C@4+4" {
		t.Fatal(got)
	}
	ex(t, e, "chord.set", j{"chord": "ch2", "name": "F/A", "length": 4.0})
	if got := chordLine(e); got != "C@0+2 F/A@2+4 C@6+2" {
		t.Fatal(got)
	}
	ex(t, e, "chord.remove", j{"all": true})
	ex(t, e, "chord.generate", j{"numerals": "ii7 V7 Imaj7 bVII", "bars": 4})
	if got := chordLine(e); got != "Dm7@0+4 G7@4+4 Cmaj7@8+4 A#@12+4" {
		t.Fatal(got)
	}
	ex(t, e, "project.set", j{"key": "A", "scale": "minor"})
	ex(t, e, "chord.generate", j{"style": "trap", "mood": "sad", "bars": 8, "seed": 4})
	a := chordLine(e)
	if !strings.HasPrefix(a, "Am") && !strings.HasPrefix(a, "F") {
		t.Errorf("trap in A minor starts with %s", a)
	}
	ex(t, e, "chord.generate", j{"style": "trap", "mood": "sad", "bars": 8, "seed": 4})
	if chordLine(e) != a {
		t.Error("same seed, different chords")
	}
}

func TestChordsToNotes(t *testing.T) {
	e := melody(t, 4)
	ex(t, e, "chord.stamp", j{"clip": "c1", "pitch": "D4", "start": 0.0, "length": 1.0})
	ex(t, e, "chord.stamp", j{"clip": "c1", "name": "C/G", "start": 1.0, "length": 1.0})
	if got := line(e); got != "62@0+1 65@0+1 69@0+1 55@1+1 60@1+1 64@1+1 67@1+1" {
		t.Fatal(got)
	}
	ex(t, e, "chord.generate", j{"numerals": "I vi IV V7", "bars": 4})
	for _, style := range chordStyles {
		r := ex(t, e, "chord.to-clip", j{"track": "t1", "style": style})
		id := r.Result.(map[string]any)["clip"].(string)
		c := clipOf(e, id)
		if c.Length != 16 || len(c.Notes) < 8 {
			t.Errorf("%s: %d notes over %g beats", style, len(c.Notes), c.Length)
		}
		wrong := 0
		for _, n := range c.Notes {
			ch := e.Project().ChordAt(n.Start)
			in := false
			for _, iv := range model.ChordTypes[ch.Type] {
				in = in || mod12(n.Pitch-ch.Root) == mod12(iv)
			}
			if !in {
				wrong++
			}
			if e2 := ch.Start + ch.Length; n.Start+n.Length > e2+1e-6 {
				t.Errorf("%s: a note rings past its chord", style)
			}
		}
		if wrong > 0 && style != "walking bass" {
			t.Errorf("%s: %d notes outside the chords", style, wrong)
		}
		if style == "block" {
			// voice leading keeps the hand near the same place
			var prev float64
			for i := 0; i < 4; i++ {
				m, k := 0.0, 0.0
				for _, n := range c.Notes {
					if n.Start == float64(i*4) {
						m, k = m+float64(n.Pitch), k+1
					}
				}
				if m /= k; i > 0 && math.Abs(m-prev) > 4 {
					t.Errorf("block chords jump from %v to %v", prev, m)
				} else {
					prev = m
				}
			}
		}
		ex(t, e, "undo", nil)
	}
}

func TestGenrePatterns(t *testing.T) {
	kicks := map[string][]float64{"house": {0, 1, 2, 3}, "techno": {0, 1, 2, 3}, "reggaeton": {0, 1, 2, 3}, "trap": {0}, "waltz": {0}}
	for _, style := range genreStyles() {
		e := newEngine(t)
		ex(t, e, "project.set", j{"key": "D", "scale": "minor"})
		if style == "waltz" {
			ex(t, e, "project.set", j{"timeSigNum": 3})
		}
		ex(t, e, "track.add", j{"instrument": "drums"})
		ex(t, e, "clip.add", j{"track": "t1", "length": 4.0})
		ex(t, e, "pattern.generate", j{"clip": "c1", "style": style, "bars": 4, "seed": 5})
		c := clipOf(e, "c1")
		bar := e.Project().BeatsPerBar()
		if c.Length != 4*bar || len(c.Notes) < 6 {
			t.Fatalf("%s: %d notes, length %g", style, len(c.Notes), c.Length)
		}
		a := mustJSON(c.Notes)
		for _, n := range c.Notes {
			if n.Start >= c.Length {
				t.Errorf("%s: note after the end", style)
			}
			if genreBeats[style] == nil && !strings.HasPrefix(style, "bass-walking") && model.SnapToScale(n.Pitch, 2, "minor") != n.Pitch {
				t.Errorf("%s: %s is outside D minor", style, model.PitchName(n.Pitch))
			}
		}
		for _, k := range kicks[style] {
			hit := false
			for _, n := range c.Notes {
				hit = hit || n.Pitch == 36 && math.Abs(n.Start-k) < 0.02
			}
			if !hit {
				t.Errorf("%s has no kick on beat %g", style, k+1)
			}
		}
		e.p.NextIDs["n"] = 0
		ex(t, e, "pattern.generate", j{"clip": "c1", "style": style, "bars": 4, "seed": 5, "replace": true})
		if style != "x" && mustJSON(clipOf(e, "c1").Notes) != a {
			t.Errorf("%s is not repeatable", style)
		}
	}
}

func TestStepsAndPolymeter(t *testing.T) {
	e := melody(t, 4)
	ex(t, e, "step.set", j{"clip": "c1", "pitch": 42, "step": 2, "ratchet": 2, "micro": 0.2, "velocity": 0.5})
	ex(t, e, "step.set", j{"clip": "c1", "pitch": 42, "step": 2, "chance": 1.0})
	n := clipOf(e, "c1").Notes[0]
	if len(clipOf(e, "c1").Notes) != 1 || n.Start != 0.5 || n.Micro != 0.05 || n.Ratchet != 2 || n.Velocity != 0.5 {
		t.Fatalf("%+v", n)
	}
	if got := len(render.ClipNotes(e.Project(), clipOf(e, "c1"))); got != 2 {
		t.Fatalf("ratchet plays %d notes", got)
	}
	ex(t, e, "step.set", j{"clip": "c1", "pitch": 42, "step": 2, "on": false})
	ex(t, e, "step.set", j{"clip": "c1", "pitch": 42, "step": 0})
	ex(t, e, "step.set", j{"clip": "c1", "pitch": 36, "step": 0})
	ex(t, e, "pattern.row-length", j{"clip": "c1", "pitch": 42, "length": 0.75})
	var hats, kicks []float64
	for _, x := range render.ClipNotes(e.Project(), clipOf(e, "c1")) {
		if x.Pitch == 42 {
			hats = append(hats, x.StartBeat)
		} else {
			kicks = append(kicks, x.StartBeat)
		}
	}
	if fmt.Sprint(hats) != "[0 0.75 1.5 2.25 3 3.75]" || len(kicks) != 1 {
		t.Fatalf("hats %v kicks %v", hats, kicks)
	}
}

func TestNoteEffectCommands(t *testing.T) {
	e := melody(t, 4, [3]float64{60, 0, 1})
	id := idOfResult(t, ex(t, e, "notefx.add", j{"track": "t1", "type": "chord"}))
	ex(t, e, "notefx.add", j{"track": "t1", "type": "arp", "params": j{"octaves": 2}})
	p := e.Project()
	if n := len(render.TrackNotes(p, p.Tracks[0])); n != 4 {
		t.Fatalf("arp plays %d notes", n)
	}
	ex(t, e, "notefx.move", j{"effect": id, "index": 1})
	p = e.Project()
	if n := len(render.TrackNotes(p, p.Tracks[0])); n != 12 {
		t.Fatalf("arp before chord plays %d notes", n)
	}
	ex(t, e, "notefx.data", j{"effect": "nf2", "name": "velocity", "values": []any{1.0, 0.0}})
	ex(t, e, "notefx.param", j{"effect": "nf2", "param": "gate", "value": 0.5})
	p = e.Project()
	if n := len(render.TrackNotes(p, p.Tracks[0])); n != 6 {
		t.Fatalf("with rests: %d notes", n)
	}
	ex(t, e, "notefx.set", j{"effect": "nf2", "bypass": true})
	ex(t, e, "notefx.remove", j{"effect": id})
	p = e.Project()
	if n := len(render.TrackNotes(p, p.Tracks[0])); n != 1 {
		t.Fatalf("bypassed: %d notes", n)
	}
	fail(t, e, "notefx.param", j{"effect": "nf2", "param": "gate", "value": 99})
	fail(t, e, "notefx.data", j{"effect": "nf2", "name": "nope", "values": []any{1.0}})
}
