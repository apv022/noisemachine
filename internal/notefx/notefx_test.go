package notefx

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

type nt struct {
	pitch      int
	start, len float64
}

func fixture(typ string, set map[string]float64, data map[string][]float64, notes ...nt) (*model.Project, *model.Track) {
	p := model.New("t")
	p.Scale = "major"
	c := &model.Clip{ID: "c1", Kind: "midi", Length: 16, Swing: -1}
	for i, n := range notes {
		c.Notes = append(c.Notes, &model.Note{ID: fmt.Sprintf("n%d", i+1), Pitch: n.pitch, Start: n.start, Length: n.len, Velocity: 0.8})
	}
	for k, v := range set {
		kd, ok := catalog.NoteEffect(typ)
		if !ok {
			panic(typ)
		}
		prm, ok := kd.Param(k)
		if !ok || prm.Check(v) != nil {
			panic(typ + " " + k)
		}
	}
	t := &model.Track{ID: "t1", Kind: "instrument", Output: "master", Clips: []*model.Clip{c},
		Instrument: &model.Instrument{Type: "keys", Params: map[string]float64{}},
		NoteFX:     []*model.Effect{{ID: "nf1", Type: typ, Mix: 1, Params: set, Data: data}}}
	p.Tracks = append(p.Tracks, t)
	if err := p.Validate(); err != nil {
		panic(err)
	}
	return p, t
}

func rate(s string) float64 { return float64(catalog.RateIndex(s)) }

func show(ns []render.NoteEvent) string {
	sort.SliceStable(ns, func(i, j int) bool {
		if math.Abs(ns[i].StartBeat-ns[j].StartBeat) > 1e-9 {
			return ns[i].StartBeat < ns[j].StartBeat
		}
		return ns[i].Pitch < ns[j].Pitch
	})
	var b strings.Builder
	for _, n := range ns {
		fmt.Fprintf(&b, "%d@%g ", n.Pitch, math.Round(n.StartBeat*1000)/1000)
	}
	return strings.TrimSpace(b.String())
}

func play(typ string, set map[string]float64, data map[string][]float64, notes ...nt) []render.NoteEvent {
	return render.TrackNotes(fixture(typ, set, data, notes...))
}

var triad = []nt{{60, 0, 1}, {64, 0, 1}, {67, 0, 1}}

func TestCatalogListsMatchTheModel(t *testing.T) {
	if len(catalog.ChordNames) != len(model.ChordTypes) || len(catalog.ScaleNames) != len(model.Scales) {
		t.Fatal("list lengths differ")
	}
	for _, n := range catalog.ChordNames {
		if model.ChordTypes[n] == nil {
			t.Fatal(n)
		}
	}
	for _, n := range catalog.ScaleNames {
		if model.Scales[n] == nil {
			t.Fatal(n)
		}
	}
	for _, k := range catalog.NoteEffects() {
		if offline[k.Type] == nil {
			t.Fatalf("%s has no code", k.Type)
		}
	}
}

func TestArpOrders(t *testing.T) {
	want := map[string]string{
		"up": "60@0 64@0.25 67@0.5 60@0.75", "down": "67@0 64@0.25 60@0.5 67@0.75", "up-down": "60@0 64@0.25 67@0.5 64@0.75",
		"down-up": "67@0 64@0.25 60@0.5 64@0.75", "converge": "60@0 67@0.25 64@0.5 60@0.75", "diverge": "64@0 67@0.25 60@0.5 64@0.75",
		"chord": "60@0 64@0 67@0 60@0.25 64@0.25 67@0.25 60@0.5 64@0.5 67@0.5 60@0.75 64@0.75 67@0.75",
	}
	for i, m := range catalog.ArpModes {
		if w, ok := want[m]; ok {
			if got := show(play("arp", map[string]float64{"mode": float64(i)}, nil, triad...)); got != w {
				t.Errorf("%s: %s, want %s", m, got, w)
			}
		}
	}
	// as played keeps the entry order, two octaves
	got := show(play("arp", map[string]float64{"mode": 4, "octaves": 2}, nil, nt{67, 0, 2}, nt{60, 0.01, 2}))
	if !strings.HasPrefix(got, "67@0 60@0.25 79@0.5 72@0.75 67@1") {
		t.Errorf("as played: %s", got)
	}
	a, b := show(play("arp", map[string]float64{"mode": 5}, nil, triad...)), show(play("arp", map[string]float64{"mode": 5}, nil, triad...))
	if a != b {
		t.Error("random order is not repeatable")
	}
}

func TestArpTiming(t *testing.T) {
	ns := play("arp", map[string]float64{"rate": rate("1/8t"), "gate": 0.5}, nil, nt{60, 2, 1})
	if got := show(ns); got != "60@2 60@2.333 60@2.667" {
		t.Errorf("triplets: %s", got)
	}
	if l := ns[0].EndBeat - ns[0].StartBeat; math.Abs(l-1.0/6) > 1e-9 {
		t.Errorf("gate length %v", l)
	}
	if got := show(play("arp", map[string]float64{"swing": 0.5}, nil, nt{60, 0, 1})); got != "60@0 60@0.375 60@0.5 60@0.875" {
		t.Errorf("swing: %s", got)
	}
	if got := show(play("arp", map[string]float64{"sync": 1}, nil, nt{60, 0.1, 0.8})); got != "60@0.25 60@0.5 60@0.75" {
		t.Errorf("song grid: %s", got)
	}
	// a rest in the pattern, and transposed steps
	ns = play("arp", nil, map[string][]float64{"velocity": {1, 0, 0.5, 1}, "transpose": {0, 0, 12, 7}}, nt{60, 0, 1})
	if got := show(ns); got != "60@0 72@0.5 67@0.75" || math.Abs(ns[1].Velocity-0.4) > 1e-9 {
		t.Errorf("pattern: %s", got)
	}
	// latch runs on to the next chord and stops at the end of the clip
	ns = play("arp", map[string]float64{"latch": 1, "rate": rate("1/4")}, nil, nt{60, 0, 0.5}, nt{72, 4, 0.5})
	if len(ns) != 16 || ns[3].Pitch != 60 || ns[4].Pitch != 72 || ns[15].Pitch != 72 {
		t.Errorf("latch: %s", show(ns))
	}
}

func TestPitchEffects(t *testing.T) {
	cases := []struct {
		typ  string
		set  map[string]float64
		in   []nt
		want string
	}{
		{"chord", map[string]float64{"type": 0}, []nt{{62, 0, 1}}, "62@0 65@0 69@0"}, // D minor from C major
		{"chord", map[string]float64{"type": 1}, []nt{{67, 0, 1}}, "67@0 71@0 74@0 77@0"},
		{"chord", map[string]float64{"type": 2, "inversion": 1}, []nt{{60, 0, 1}}, "64@0 67@0 72@0"},
		{"chord", map[string]float64{"type": 12, "voicing": 2}, []nt{{60, 0, 1}}, "55@0 60@0 64@0 71@0"},
		{"scale", nil, []nt{{61, 0, 1}, {66, 1, 1}}, "60@0 65@1"},
		{"scale", map[string]float64{"snap": 1}, []nt{{61, 0, 1}}, "62@0"},
		{"scale", map[string]float64{"snap": 3}, []nt{{61, 0, 1}, {64, 1, 1}}, "64@1"},
		{"scale", map[string]float64{"source": 1, "root": 2, "scale": 2}, []nt{{61, 0, 1}}, "60@0"},
		{"transpose", map[string]float64{"semitones": 3, "octaves": -1}, []nt{{60, 0, 1}}, "51@0"},
		{"transpose", map[string]float64{"steps": 2}, []nt{{64, 0, 1}, {71, 1, 1}}, "67@0 74@1"},
		{"transpose", map[string]float64{"steps": -1}, []nt{{60, 0, 1}}, "59@0"},
		{"octave", map[string]float64{"up": 1, "down": 1}, []nt{{60, 0, 1}}, "48@0 60@0 72@0"},
		{"echo", map[string]float64{"repeats": 2, "pitch": 12}, []nt{{60, 0, 0.5}}, "60@0 72@0.5 84@1"},
		{"ratchet", map[string]float64{"rate": rate("1/16")}, []nt{{60, 0, 1}}, "60@0 60@0.25 60@0.5 60@0.75"},
		{"euclid", map[string]float64{"hits": 3, "steps": 8}, []nt{{60, 0, 2}}, "60@0 60@0.75 60@1.5"},
		{"euclid", map[string]float64{"hits": 3, "steps": 8, "rotate": 1}, []nt{{60, 0, 2}}, "60@0.25 60@1 60@1.75"},
	}
	for _, c := range cases {
		if got := show(play(c.typ, c.set, nil, c.in...)); got != c.want {
			t.Errorf("%s %v: %s, want %s", c.typ, c.set, got, c.want)
		}
	}
}

func TestFollowChords(t *testing.T) {
	p, tr := fixture("follow-chords", nil, nil, nt{64, 0, 8}, nt{60, 9, 1})
	p.Chords = []*model.Chord{{ID: "ch1", Start: 0, Length: 4, Root: 0, Type: "maj"}, {ID: "ch2", Start: 4, Length: 4, Root: 5, Type: "maj"}}
	if got := show(render.TrackNotes(p, tr)); got != "64@0 65@4 60@9" {
		t.Errorf("nearest: %s", got)
	}
	tr.NoteFX[0].Params = map[string]float64{"mode": 2, "outside": 1}
	bass := 9
	p.Chords[1].Bass = &bass
	if got := show(render.TrackNotes(p, tr)); got != "60@0 69@4" {
		t.Errorf("bass: %s", got)
	}
}

func TestFeelEffects(t *testing.T) {
	ns := play("strum", map[string]float64{"time": 50, "tilt": 0}, nil, triad...) // 50 ms = 0.1 beats at 120
	if got := show(ns); got != "60@0 64@0.1 67@0.2" {
		t.Errorf("strum down: %s", got)
	}
	if got := show(play("strum", map[string]float64{"time": 50, "way": 1}, nil, triad...)); got != "67@0 64@0.1 60@0.2" {
		t.Errorf("strum up: %s", got)
	}
	ns = play("glide", nil, nil, nt{60, 0, 0.5}, nt{64, 1, 0.5}, nt{67, 4, 1})
	if math.Abs(ns[0].EndBeat-1.03) > 1e-9 || !ns[1].Slide || ns[1].EndBeat != 1.5 || ns[2].Slide {
		t.Errorf("glide: %+v", ns)
	}
	if ns = play("length", map[string]float64{"mode": 1, "factor": 0.5}, nil, nt{60, 0, 1}); ns[0].EndBeat != 0.5 {
		t.Errorf("length: %+v", ns)
	}
	if ns = play("velocity", map[string]float64{"fixed": 1, "target": 0.6}, nil, triad...); ns[0].Velocity != 0.6 {
		t.Errorf("fixed velocity: %+v", ns)
	}
	hard := play("velocity", map[string]float64{"curve": 1}, nil, triad...)[0].Velocity
	soft := play("velocity", map[string]float64{"curve": -1}, nil, triad...)[0].Velocity
	if !(hard > 0.8 && soft < 0.8) {
		t.Errorf("curve: %v %v", hard, soft)
	}
	var many []nt
	for i := 0; i < 64; i++ {
		many = append(many, nt{60, 1 + float64(i)*0.2, 0.1})
	}
	for _, n := range play("humanize", map[string]float64{"timing": 20}, nil, many...) {
		var i int
		fmt.Sscanf(n.Note, "n%d", &i)
		if d := math.Abs(n.StartBeat - many[i-1].start); d > 0.0401 { // 20 ms at 120 BPM
			t.Errorf("humanise moved a note %v beats", d)
		}
	}
	if n := len(play("randomize", map[string]float64{"chance": 0.5}, nil, many...)); n < 18 || n > 46 {
		t.Errorf("half chance kept %d of 64", n)
	}
	for _, n := range play("randomize", map[string]float64{"pitch": 12}, nil, many...) {
		if model.SnapToScale(n.Pitch, 0, "major") != n.Pitch {
			t.Errorf("random pitch %d is outside the key", n.Pitch)
		}
	}
}

func TestBypassAndIDs(t *testing.T) {
	p, tr := fixture("chord", nil, nil, triad...)
	tr.NoteFX = append(tr.NoteFX, &model.Effect{ID: "nf2", Type: "echo"}, &model.Effect{ID: "nf3", Type: "arp"})
	seen := map[string]bool{}
	for _, n := range render.TrackNotes(p, tr) {
		if seen[n.Note] {
			t.Fatalf("two notes share the id %s", n.Note)
		}
		seen[n.Note] = true
	}
	for _, e := range tr.NoteFX {
		e.Bypass = true
	}
	if got := show(render.TrackNotes(p, tr)); got != "60@0 64@0 67@0" {
		t.Errorf("bypass: %s", got)
	}
}

const fs = 48000

type liveNote struct {
	Event
	at float64 // seconds
}

func drive(l *Live, block int, sec float64, acts map[int]func()) (ons, offs []liveNote) {
	total := int(sec * fs)
	for f := 0; f < total; f += block {
		for at, a := range acts {
			if at >= f && at < f+block {
				a()
			}
		}
		for _, e := range l.Process(block) {
			x := liveNote{e, float64(f+e.Frame) / fs}
			if e.On {
				ons = append(ons, x)
			} else {
				offs = append(offs, x)
			}
		}
	}
	return
}

func TestLiveArpKeepsTime(t *testing.T) {
	p, tr := fixture("arp", map[string]float64{"rate": rate("1/16")}, nil)
	for _, block := range []int{1, 64, 100, 480} {
		l := NewLive(p, tr, fs)
		ons, offs := drive(l, block, 1.2, map[int]func(){
			0:     func() { l.NoteOn(1, 60, 0.8); l.NoteOn(2, 64, 0.8); l.NoteOn(3, 67, 0.8) },
			48000: func() { l.NoteOff(1); l.NoteOff(2); l.NoteOff(3) }})
		if len(ons) != 8 || len(offs) != 8 { // 125 ms steps for one second
			t.Fatalf("block %d: %d ons, %d offs", block, len(ons), len(offs))
		}
		for i, e := range ons {
			if want := []int{60, 64, 67}[i%3]; e.Pitch != want || math.Abs(e.at-float64(i)*0.125) > 2.0/fs {
				t.Fatalf("block %d step %d: %d at %v", block, i, e.Pitch, e.at)
			}
		}
	}
	// on the song grid, a chord played between steps waits for the next one
	tr.NoteFX[0].Params["sync"] = 1
	l := NewLive(p, tr, fs)
	l.SetTransport(8.1, 120, true)
	l.NoteOn(1, 60, 0.8)
	first := -1.0
	for f := 0; f < fs && first < 0; f += 64 {
		l.SetTransport(8.1+float64(f)/fs*2, 120, true)
		for _, e := range l.Process(64) {
			if e.On && first < 0 {
				first = float64(f+e.Frame) / fs
			}
		}
	}
	if math.Abs(first-0.075) > 3.0/fs {
		t.Fatalf("grid start at %v s, want 0.075", first)
	}
}

func TestLiveMatchesOfflineForMappedEffects(t *testing.T) {
	for _, c := range []struct {
		typ string
		set map[string]float64
	}{{"chord", map[string]float64{"type": 0, "spread": 20}}, {"scale", nil}, {"transpose", map[string]float64{"steps": 2}}, {"echo", map[string]float64{"pitch": 5}},
		{"octave", map[string]float64{"down": 1}}, {"ratchet", nil}, {"euclid", nil}, {"length", nil}, {"arp", map[string]float64{"octaves": 3}}} {
		p, tr := fixture(c.typ, c.set, nil, nt{62, 0, 2})
		want := show(render.TrackNotes(p, tr))
		l := NewLive(p, tr, fs)
		ons, offs := drive(l, 64, 6, map[int]func(){0: func() { l.NoteOn(1, 62, 0.8) }, fs - 1: func() { l.NoteOff(1) }})
		var got []render.NoteEvent
		for _, e := range ons {
			got = append(got, render.NoteEvent{Pitch: e.Pitch, StartBeat: e.at * 2})
		}
		if show(got) != want {
			t.Errorf("%s: live %s\noffline %s", c.typ, show(got), want)
		}
		ended := map[int]bool{}
		for _, e := range offs {
			ended[e.ID] = true
		}
		for _, e := range ons {
			if !ended[e.ID] || e.ID >= 0 {
				t.Errorf("%s: note %d never ends", c.typ, e.ID)
			}
		}
	}
}

func TestLiveFuzzEndsEveryNoteAndDoesNotAllocate(t *testing.T) {
	r := dsp.NewRand(3)
	for _, k := range catalog.NoteEffects() {
		for round := 0; round < 6; round++ {
			p, tr := fixture(k.Type, nil, nil)
			p.Chords = []*model.Chord{{ID: "ch1", Length: 64, Root: 7, Type: "7"}}
			set := map[string]float64{}
			for _, prm := range k.Params {
				v := prm.Min + r.Float()*(prm.Max-prm.Min)
				if prm.Scale != "lin" {
					v = math.Round(v)
				}
				set[prm.Name] = v
			}
			set["latch"] = 0
			tr.NoteFX[0].Params = set
			tr.NoteFX = append(tr.NoteFX, &model.Effect{ID: "nf2", Type: "chord"})
			l := NewLive(p, tr, fs)
			open := map[int]bool{}
			step := func(n int) {
				for _, e := range l.Process(n) {
					if e.Frame < 0 || e.Frame >= n {
						t.Fatalf("%s: frame %d in a block of %d", k.Type, e.Frame, n)
					}
					if e.On {
						if open[e.ID] {
							t.Fatalf("%s: id reused", k.Type)
						}
						open[e.ID] = true
					} else {
						delete(open, e.ID)
					}
				}
			}
			for i := 0; i < 400; i++ {
				l.NoteOn(i+1, 40+int(r.Float()*40), r.Float())
				step(1 + int(r.Float()*64))
				if i >= 5 {
					l.NoteOff(i - 4)
				}
			}
			for i := 0; i < 5; i++ {
				l.NoteOff(396 + i)
			}
			l.AllOff()
			for i := 0; i < 6000; i++ {
				step(64)
			}
			if len(open) > 0 {
				t.Errorf("%s %v: %d notes hang", k.Type, set, len(open))
			}
			id := 1000
			if a := testing.AllocsPerRun(200, func() {
				id++
				l.NoteOn(id, 60, 0.5)
				l.Process(64)
				l.NoteOff(id)
				l.Process(64)
			}); a > 0 {
				t.Errorf("%s allocates %v per block", k.Type, a)
			}
		}
	}
}

func BenchmarkLiveArpBlock(b *testing.B) {
	p, tr := fixture("arp", nil, nil)
	l := NewLive(p, tr, fs)
	for i := 0; i < 5; i++ {
		l.NoteOn(i+1, 60+i, 0.8)
	}
	for i := 0; i < b.N; i++ {
		l.Process(64)
	}
}
