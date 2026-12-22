package core

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/apv022/noisemachine/internal/catalog"
	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/notefx"
)

// chordSuffix maps the usual spellings to chord types, longest first when parsing.
var chordSuffix = map[string]string{"": "maj", "M": "maj", "maj": "maj", "m": "min", "-": "min", "min": "min", "dim": "dim", "°": "dim", "o": "dim", "aug": "aug", "+": "aug",
	"sus2": "sus2", "sus4": "sus4", "sus": "sus4", "5": "5", "6": "6", "m6": "min6", "min6": "min6", "7": "7", "maj7": "maj7", "M7": "maj7", "Δ": "maj7", "Δ7": "maj7",
	"m7": "min7", "min7": "min7", "-7": "min7", "mmaj7": "minmaj7", "mM7": "minmaj7", "m(maj7)": "minmaj7", "minmaj7": "minmaj7", "dim7": "dim7", "°7": "dim7", "o7": "dim7", "m7b5": "m7b5", "ø": "m7b5", "ø7": "m7b5",
	"aug7": "aug7", "+7": "aug7", "7sus4": "7sus4", "add9": "add9", "madd9": "minadd9", "m(add9)": "minadd9", "minadd9": "minadd9", "9": "9", "maj9": "maj9", "M9": "maj9", "m9": "min9", "min9": "min9",
	"11": "11", "m11": "min11", "min11": "min11", "13": "13"}

var chordShow = map[string]string{"maj": "", "min": "m", "dim": "dim", "aug": "aug", "min6": "m6", "min7": "m7", "minmaj7": "m(maj7)", "minadd9": "m(add9)", "min9": "m9", "min11": "m11"}

// ChordName writes a chord the way musicians do, such as F#m7/C#.
func ChordName(c *model.Chord) string {
	s, ok := chordShow[c.Type]
	if !ok {
		s = c.Type
	}
	s = model.NoteNames[c.Root] + s
	if c.Bass != nil && *c.Bass != c.Root {
		s += "/" + model.NoteNames[*c.Bass]
	}
	return s
}

func parsePitchClass(s string) (pc int, rest string, ok bool) {
	if s == "" {
		return
	}
	i := strings.IndexByte("C D EF G A B", s[0])
	if i < 0 || s[0] == ' ' {
		return
	}
	pc, rest = i, s[1:]
	if strings.HasPrefix(rest, "#") || strings.HasPrefix(rest, "♯") {
		pc, rest = pc+1, strings.TrimPrefix(strings.TrimPrefix(rest, "#"), "♯")
	} else if strings.HasPrefix(rest, "b") || strings.HasPrefix(rest, "♭") {
		pc, rest = pc+11, strings.TrimPrefix(strings.TrimPrefix(rest, "b"), "♭")
	}
	return pc % 12, rest, true
}

// parseChord reads names such as Am, F#maj7 or C7/G.
func parseChord(s string) (root int, typ string, bass *int, err error) {
	root, rest, ok := parsePitchClass(strings.TrimSpace(s))
	if ok {
		name := rest
		if i := strings.LastIndex(rest, "/"); i >= 0 {
			b, tail, bok := parsePitchClass(rest[i+1:])
			if bok && tail == "" {
				bass, name = &b, rest[:i]
			}
		}
		if t, found := chordSuffix[name]; found {
			return root, t, bass, nil
		}
		if _, found := model.ChordTypes[name]; found {
			return root, name, bass, nil
		}
	}
	return 0, "", nil, Errf("invalid", "%q is not a chord name", s).WithHint("examples: C, Am, F#m7, Bbmaj9, G7sus4, D/F#")
}

func sortChords(p *model.Project) {
	sort.SliceStable(p.Chords, func(i, j int) bool { return p.Chords[i].Start < p.Chords[j].Start })
}

// placeChord puts a chord on the track; whatever it covers makes room.
func placeChord(p *model.Project, ch *model.Chord) {
	a, b := ch.Start, ch.Start+ch.Length
	var keep []*model.Chord
	for _, x := range p.Chords {
		if x == ch {
			continue
		}
		xa, xb := x.Start, x.Start+x.Length
		if xa < a-1e-9 && xb > a+1e-9 {
			if xb > b+1e-9 {
				right := *x
				right.ID, right.Start, right.Length = p.NewID("ch"), b, r6(xb-b)
				keep = append(keep, &right)
			}
			x.Length = r6(a - xa)
		} else if xa >= a-1e-9 && xb <= b+1e-9 {
			continue
		} else if xa >= a-1e-9 && xa < b-1e-9 {
			x.Start, x.Length = b, r6(xb-b)
		}
		keep = append(keep, x)
	}
	p.Chords = append(keep, ch)
	sortChords(p)
}

func chordArg(c *Ctx) (*model.Chord, error) {
	for _, ch := range c.P.Chords {
		if ch.ID == c.Args.String("chord") {
			return ch, nil
		}
	}
	return nil, Errf("not_found", "no chord %q", c.Args.String("chord")).WithParam("chord")
}

// readChord fills root, type and bass from a name or the separate arguments.
func readChord(c *Ctx, ch *model.Chord) error {
	if n := c.Args.String("name"); n != "" {
		root, typ, bass, err := parseChord(n)
		if err != nil {
			return AsError(err).WithParam("name")
		}
		ch.Root, ch.Type, ch.Bass = root, typ, bass
	}
	if n := c.Args.String("root"); n != "" {
		ch.Root, _, _ = parsePitchClass(n)
	}
	if t := c.Args.String("type"); t != "" {
		ch.Type = t
	}
	if n := c.Args.String("bass"); n == "none" {
		ch.Bass = nil
	} else if n != "" {
		b, _, _ := parsePitchClass(n)
		ch.Bass = &b
	}
	return nil
}

func chordView(ch *model.Chord) map[string]any {
	return map[string]any{"id": ch.ID, "name": ChordName(ch), "start": ch.Start, "length": ch.Length, "root": ch.Root, "type": ch.Type, "bass": ch.Bass}
}

func isMinorScale(scale string) bool {
	switch scale {
	case "minor", "dorian", "phrygian", "harmonic-minor", "pentatonic-minor", "blues":
		return true
	}
	return false
}

type progression struct {
	minor  bool
	moods  string
	chords string // roman numerals, one per bar unless a number follows a colon (beats)
}

// progressions are common patterns, written from general music theory.
var progressions = map[string][]progression{
	"pop":       {{false, "happy hopeful", "I V vi IV"}, {false, "hopeful sad", "vi IV I V"}, {false, "happy", "I IV V IV"}, {false, "dreamy", "I iii IV V"}, {true, "sad", "i VI III VII"}, {true, "dark tense", "i iv VI V"}},
	"rock":      {{false, "happy", "I bVII IV I"}, {false, "hopeful", "I IV I V"}, {true, "dark", "i VII VI VII"}, {true, "tense", "i III VII iv"}},
	"house":     {{true, "dark", "i VI VII v"}, {true, "dreamy hopeful", "i7 VImaj7 IIImaj7 VII"}, {false, "happy", "IVmaj7 V iii7 vi7"}, {false, "hopeful dreamy", "ii7 V7sus4 Imaj7 vi7"}},
	"techno":    {{true, "dark tense", "i i i VI"}, {true, "tense", "i bII i VII"}, {true, "dreamy", "i7 iv7 i7 v7"}, {false, "hopeful", "I I IV I"}},
	"trap":      {{true, "dark sad", "i VI v VI"}, {true, "tense dark", "i i bII i"}, {true, "sad", "i iv VI V"}, {false, "hopeful", "vi IV vi V"}},
	"boom-bap":  {{true, "dark", "i7 iv7 i7 V7"}, {true, "sad dreamy", "iv7 VII7 IIImaj7 VImaj7"}, {false, "happy", "ii7 V9 Imaj7 vi7"}},
	"lo-fi":     {{false, "dreamy happy", "ii9 V13 Imaj9 vi9"}, {false, "sad dreamy", "IVmaj7 iii7 vi7 Imaj7"}, {true, "sad", "i9 iv9 VImaj7 V7"}, {true, "dreamy", "VImaj7 VII i7 i7"}},
	"jazz":      {{false, "happy", "ii7 V7 Imaj7 VI7"}, {false, "dreamy", "Imaj7 vi7 ii7 V9"}, {false, "sad", "iii7 VI7 ii7 V7"}, {true, "sad dark", "iim7b5 V7 imin6 imin6"}, {true, "tense", "i7 iv7 iim7b5 V7"}},
	"funk":      {{true, "happy", "i7 i7 i7 IV9"}, {false, "happy", "I9 I9 IV9 I9"}, {true, "dark tense", "i7 bII7 i7 V7"}},
	"rnb":       {{false, "dreamy sad", "IVmaj9 iii7 vi9 vi9"}, {true, "sad dark", "i9 VImaj7 iv9 V7"}, {false, "happy hopeful", "Imaj9 iii7 ii9 V7sus4"}},
	"ambient":   {{false, "dreamy hopeful", "Iadd9 IVmaj7 Iadd9 vi7"}, {true, "dark", "i VI i iv"}, {true, "dreamy sad", "iadd9 VImaj7 IIImaj7 VII"}, {false, "sad", "IVmaj7 Iadd9 iii7 vi7"}},
	"synthwave": {{true, "dark", "i VI III VII"}, {true, "hopeful", "VI VII i i"}, {true, "tense", "i iv VI VII"}, {false, "happy", "I vi IV V"}},
	"dnb":       {{true, "dark", "i VI VII i"}, {true, "sad dreamy", "i9 VImaj7 IIImaj7 VII"}, {false, "hopeful", "vi IV I V"}},
	"reggaeton": {{true, "sad dark", "i VI III VII"}, {true, "tense", "i iv V V"}, {false, "happy", "vi IV I V"}},
	"afrobeat":  {{true, "happy hopeful", "i7 VII VI VII"}, {false, "happy", "I IV V IV"}, {true, "dreamy", "i7 iv7 VII IIImaj7"}},
	"folk":      {{false, "happy", "I IV I V"}, {false, "sad hopeful", "I V vi IV"}, {true, "sad dark", "i VII VI V"}},
	"cinematic": {{true, "dark tense", "i VI iv V"}, {true, "hopeful", "VI III VII i"}, {false, "hopeful", "I V/7 vi IV"}, {true, "sad", "i v VI iv"}},
	"waltz":     {{false, "happy dreamy", "I vi ii V7"}, {true, "sad", "i iv V7 i"}, {false, "sad", "I iii IV iv"}},
}

func progressionNames() []string {
	var out []string
	for k := range progressions {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var romans = map[string]int{"I": 0, "II": 1, "III": 2, "IV": 3, "V": 4, "VI": 5, "VII": 6}

// readRoman turns a numeral such as bII7 or V/7 (seventh in the bass) into a chord.
func readRoman(s string, key int, minor bool) (*model.Chord, bool) {
	scale := model.Scales["major"]
	if minor {
		scale = model.Scales["minor"]
	}
	shift := 0
	if strings.HasPrefix(s, "b") {
		shift, s = -1, s[1:]
	}
	end := 0
	for end < len(s) && strings.ContainsRune("IViv", rune(s[end])) {
		end++
	}
	num, suffix := s[:end], s[end:]
	deg, ok := romans[strings.ToUpper(num)]
	if !ok {
		return nil, false
	}
	var bass *int
	if i := strings.Index(suffix, "/"); i >= 0 {
		d, err := strconv.Atoi(suffix[i+1:])
		if err != nil || d < 1 || d > 7 {
			return nil, false
		}
		b := (key + scale[d-1]) % 12
		bass, suffix = &b, suffix[:i]
	}
	lower := num == strings.ToLower(num)
	typ := suffix
	if lower && !strings.HasPrefix(suffix, "m") {
		typ = "m" + suffix
	}
	t, ok := chordSuffix[typ]
	if !ok {
		return nil, false
	}
	root := (key + scale[deg] + shift + 24) % 12
	return &model.Chord{Root: root, Type: t, Bass: bass}, true
}

func chooseProgression(style, mood string, minor bool, r *dsp.Rand) progression {
	var best []progression
	score := -1
	for _, p := range progressions[style] {
		s := 0
		if p.minor == minor {
			s += 2
		}
		if mood != "" && strings.Contains(p.moods, mood) {
			s++
		}
		if s > score {
			best, score = nil, s
		}
		if s == score {
			best = append(best, p)
		}
	}
	return best[int(r.Float()*float64(len(best)))]
}

// stampNotes adds a chord to a clip and returns the note ids.
func stampNotes(p *model.Project, cl *model.Clip, pitches []int, start, length, vel, strum float64) []string {
	var ids []string
	for i, pitch := range pitches {
		if pitch < 0 || pitch > 127 {
			continue
		}
		d := math.Min(float64(i)*strum, length-0.02)
		n := &model.Note{ID: p.NewID("n"), Pitch: pitch, Start: r6(start + d), Length: r6(length - d), Velocity: r6(vel)}
		cl.Notes = append(cl.Notes, n)
		ids = append(ids, n.ID)
	}
	return ids
}

// voiceLead picks the inversion and octave closest to the last chord.
func voiceLead(ch *model.Chord, center int, last []int, voicing int) []int {
	var best []int
	bestCost := math.Inf(1)
	for oct := -1; oct <= 1; oct++ {
		for inv := 0; inv < len(model.ChordTypes[ch.Type]); inv++ {
			root := center - mod12(center-ch.Root) + 12*oct
			ps := notefx.ChordPitches(root, ch.Type, inv, voicing)
			mean := 0.0
			for _, x := range ps {
				mean += float64(x) / float64(len(ps))
			}
			cost := math.Abs(mean-float64(center)-2) * 1.5
			if len(last) > 0 {
				cost *= 0.4
				for _, x := range ps {
					d := math.Inf(1)
					for _, y := range last {
						d = math.Min(d, math.Abs(float64(x-y)))
					}
					cost += d
				}
			}
			if cost < bestCost-1e-9 {
				best, bestCost = ps, cost
			}
		}
	}
	return best
}

func mod12(x int) int { return ((x % 12) + 12) % 12 }

var chordStyles = []string{"block", "stabs", "broken", "arpeggio", "strum", "pulse", "offbeat", "bassline", "walking bass"}

// writeChords plays the chord track into a clip in a style.
func writeChords(p *model.Project, cl *model.Clip, chords []*model.Chord, style string, center int, voicing int, vel float64) int {
	before := len(cl.Notes)
	var last []int
	for i, ch := range chords {
		a, b := math.Max(ch.Start, cl.Start), math.Min(ch.Start+ch.Length, cl.End())
		if b-a < 0.02 {
			continue
		}
		s, l := a-cl.Start, b-a
		note := func(pitch int, at, length, v float64) {
			if at < l-1e-6 && pitch >= 0 && pitch <= 127 {
				cl.Notes = append(cl.Notes, &model.Note{ID: p.NewID("n"), Pitch: pitch, Start: r6(s + at), Length: r6(math.Min(length, l-at)), Velocity: r6(clampF(v, 0.02, 1))})
			}
		}
		if style == "bassline" || style == "walking bass" {
			pc := ch.Root
			if ch.Bass != nil {
				pc = *ch.Bass
			}
			low := center - mod12(center-pc)
			iv := model.ChordTypes[ch.Type]
			fifth := low + 7
			if len(iv) > 2 {
				fifth = low + iv[2]
			}
			if style == "bassline" {
				for at := 0.0; at < l-1e-6; at += 2 {
					note(low, at, 0.9, vel)
					note(low, at+1.5, 0.45, vel*0.85)
					if at+2 >= l-1e-6 {
						note(fifth, at+1, 0.45, vel*0.8)
					}
				}
				continue
			}
			target := low
			if i+1 < len(chords) {
				nx := chords[i+1]
				target = low - mod12(low-nx.Root)
				if low-target > 6 {
					target += 12
				}
			}
			line := []int{low, low + iv[1], fifth, low + 12}
			steps := int(math.Ceil(l - 1e-6))
			for k := 0; k < steps; k++ {
				pitch := line[k%4]
				if k == steps-1 && steps > 1 && target != low {
					pitch = target - 1 // approach the next root from a half step below
					if pitch <= low {
						pitch = target + 1
					}
				}
				note(pitch, float64(k), 0.9, vel*(0.9+0.1*float64((k+1)%2)))
			}
			continue
		}
		ps := voiceLead(ch, center, last, voicing)
		last = ps
		if ch.Bass != nil {
			ps = append([]int{ps[0] - 1 - mod12(ps[0]-1-*ch.Bass)}, ps...)
		}
		n := len(ps)
		switch style {
		case "block":
			for _, x := range ps {
				note(x, 0, l, vel)
			}
		case "strum":
			step := 0.018 * p.TempoAt(a) / 60
			for at, k := 0.0, 0; at < l-1e-6; at, k = at+1, k+1 {
				for j, x := range ps {
					d := float64(j) * step
					v := vel
					if k%2 == 1 {
						d, v = float64(n-1-j)*step, vel*0.75
					}
					note(x, at+d, 0.95-d, v)
				}
			}
		case "stabs":
			for bar := 0.0; bar < l-1e-6; bar += 4 {
				for _, at := range []float64{0, 1.5, 2.5} {
					for _, x := range ps {
						note(x, bar+at, 0.3, vel)
					}
				}
			}
		case "offbeat":
			for at := 0.5; at < l-1e-6; at++ {
				for _, x := range ps {
					note(x, at, 0.35, vel)
				}
			}
		case "pulse":
			for at, k := 0.0, 0; at < l-1e-6; at, k = at+0.5, k+1 {
				for _, x := range ps {
					note(x, at, 0.45, vel*(1-0.25*float64(k%2)))
				}
			}
		case "broken":
			order := []int{0, n - 1, n / 2, n - 1}
			for at, k := 0.0, 0; at < l-1e-6; at, k = at+0.5, k+1 {
				note(ps[order[k%4]], at, 0.5, vel*(1-0.2*float64(k%2)))
			}
		case "arpeggio":
			for at, k := 0.0, 0; at < l-1e-6; at, k = at+0.25, k+1 {
				j := k % max(1, 2*n-2)
				if j >= n {
					j = 2*n - 2 - j
				}
				v := vel
				if k%4 != 0 {
					v *= 0.8
				}
				note(ps[j], at, 0.25, v)
			}
		}
	}
	cl.SortNotes()
	return len(cl.Notes) - before
}

func init() {
	types := append([]string{}, catalog.ChordNames...)
	parts := []Param{pStr("name", "Chord name such as Am, F#m7 or C/G"), pEnum("root", "Or the root", model.NoteNames...), pEnum("type", "and type", types...), pEnum("bass", "Different bass note", append([]string{"none"}, model.NoteNames...)...)}
	Register(&Command{Name: "chord.add", Summary: "Put a chord on the chord track", Mutates: true, Example: "noisemachine chord add --name Am7 --start 0 --length 4",
		Params: append(append([]Param{}, parts...), req(pBeats("start", "Start beat")), pBeats("length", "Length in beats (default: one bar)")),
		Run: func(c *Ctx) (any, error) {
			ch := &model.Chord{ID: c.P.NewID("ch"), Type: "maj", Start: r6(c.Args.Float("start"))}
			if !c.Args.Has("name") && !c.Args.Has("root") {
				return nil, Errf("invalid", "give a chord name or a root").WithParam("name")
			}
			if err := readChord(c, ch); err != nil {
				return nil, err
			}
			_, ch.Length = c.P.BarStart(ch.Start)
			if c.Args.Has("length") {
				ch.Length = r6(c.Args.Float("length"))
			}
			if ch.Length <= 0 {
				return nil, Errf("invalid", "length must be positive").WithParam("length")
			}
			placeChord(c.P, ch)
			c.Label("Add chord " + ChordName(ch))
			return chordView(ch), nil
		}})
	Register(&Command{Name: "chord.set", Summary: "Change, move or resize a chord", Mutates: true, Example: "noisemachine chord set --chord ch1 --name Dm9",
		Params: append(append([]Param{req(pID("chord", "Chord id"))}, parts...), pBeats("start", "Start beat"), pBeats("length", "Length in beats")),
		Run: func(c *Ctx) (any, error) {
			ch, err := chordArg(c)
			if err != nil {
				return nil, err
			}
			if err := readChord(c, ch); err != nil {
				return nil, err
			}
			if c.Args.Has("start") {
				ch.Start = r6(c.Args.Float("start"))
			}
			if c.Args.Has("length") {
				ch.Length = r6(c.Args.Float("length"))
			}
			if ch.Length <= 0 {
				return nil, Errf("invalid", "length must be positive").WithParam("length")
			}
			placeChord(c.P, ch)
			return chordView(ch), nil
		}})
	Register(&Command{Name: "chord.remove", Summary: "Remove chords", Mutates: true, Example: "noisemachine chord remove --chords ch1,ch2",
		Params: []Param{pIDs("chords", "Chord ids"), pBool("all", "Clear the chord track")},
		Run: func(c *Ctx) (any, error) {
			if c.Args.Bool("all") {
				n := len(c.P.Chords)
				c.P.Chords = nil
				return map[string]any{"removed": n}, nil
			}
			if !c.Args.Has("chords") {
				return nil, Errf("invalid", "name the chords to remove, or use all").WithParam("chords")
			}
			for _, id := range c.Args.IDs("chords") {
				c.Args["chord"] = id
				ch, err := chordArg(c)
				if err != nil {
					return nil, err
				}
				for i, x := range c.P.Chords {
					if x == ch {
						c.P.Chords = removeAt(c.P.Chords, i)
						break
					}
				}
			}
			return map[string]any{"removed": c.Args.IDs("chords")}, nil
		}})
	Register(&Command{Name: "chord.list", Summary: "List the chord track with chord names", Example: "noisemachine chord list",
		Run: func(c *Ctx) (any, error) {
			out := []map[string]any{}
			for _, ch := range c.P.Chords {
				out = append(out, chordView(ch))
			}
			return out, nil
		}})
	Register(&Command{Name: "chord.generate", Summary: "Write a chord progression in the song's key, by genre and mood", Mutates: true, Example: "noisemachine chord generate --style lo-fi --mood dreamy --bars 8",
		Params: []Param{def(pEnum("style", "Genre", progressionNames()...), "pop"), pEnum("mood", "Mood", "happy", "sad", "dark", "dreamy", "hopeful", "tense"), def(pInt("bars", "Bars to fill", 1, 256), 4.0),
			def(pInt("barsPerChord", "Bars per chord", 1, 8), 1.0), def(pBeats("start", "Start beat"), 0.0), pStr("numerals", "Your own progression in roman numerals, e.g. ii7 V7 Imaj7"),
			def(pInt("seed", "Seed (change it for another progression)", 0, 1e9), 1.0)},
		Run: func(c *Ctx) (any, error) {
			minor := isMinorScale(c.P.Scale)
			r := dsp.NewRand(dsp.Hash(uint64(c.Args.Int("seed")), 0xc0))
			pr := progression{minor: minor, chords: c.Args.String("numerals")}
			if pr.chords == "" {
				pr = chooseProgression(c.Args.String("style"), c.Args.String("mood"), minor, r)
			}
			nums := strings.Fields(pr.chords)
			if len(nums) == 0 {
				return nil, Errf("invalid", "no numerals given").WithParam("numerals")
			}
			key := c.P.KeyRoot
			if pr.minor && !minor && len(model.Scales[c.P.Scale]) < 12 {
				key = (key + 9) % 12 // relative minor keeps the notes of the key
			} else if !pr.minor && minor {
				key = (key + 3) % 12
			}
			at := r6(c.Args.Float("start"))
			end := at
			for i := 0; i < c.Args.Int("bars"); i++ {
				_, bar := c.P.BarStart(end)
				end += bar
			}
			out := []map[string]any{}
			for i := 0; at < end-1e-9; i++ {
				ch, ok := readRoman(nums[i%len(nums)], key, pr.minor)
				if !ok {
					return nil, Errf("invalid", "%q is not a roman numeral chord", nums[i%len(nums)]).WithParam("numerals")
				}
				ch.ID, ch.Start = c.P.NewID("ch"), r6(at)
				for k := 0; k < c.Args.Int("barsPerChord"); k++ {
					_, bar := c.P.BarStart(at)
					at += bar
				}
				ch.Length = r6(math.Min(at, end) - ch.Start)
				placeChord(c.P, ch)
				out = append(out, chordView(ch))
			}
			c.Label("Generate chords")
			return map[string]any{"numerals": strings.Join(nums, " "), "key": model.NoteNames[key], "minor": pr.minor, "chords": out}, nil
		}})
	voicing := def(pEnum("voicing", "How the notes are spread", catalog.Voicings...), "close")
	voiceIdx := func(c *Ctx) int {
		for i, v := range catalog.Voicings {
			if v == c.Args.String("voicing") {
				return i
			}
		}
		return 0
	}
	Register(&Command{Name: "chord.stamp", Summary: "Write one chord into a clip as notes", Mutates: true, Example: "noisemachine chord stamp --clip c1 --pitch C4 --type maj7 --start 0 --length 2",
		Params: []Param{req(pID("clip", "MIDI clip")), pPitch("pitch", "Root note"), pEnum("type", "Chord type (default: built from the scale)", types...), pStr("name", "Or a chord name such as Am7, placed near middle C"),
			req(pBeats("start", "Start beat within the clip")), def(pBeats("length", "Length in beats"), 1.0), def(pNum("velocity", "Level", 0.01, 1), 0.8), def(pInt("inversion", "Inversion", 0, 5), 0.0), voicing, def(pNum("strum", "Strum time per note in ms", 0, 200), 0.0)},
		Run: func(c *Ctx) (any, error) {
			cl, _, err := midiClip(c, "clip")
			if err != nil {
				return nil, err
			}
			root, typ := c.Args.Int("pitch"), c.Args.String("type")
			var bass *int
			if n := c.Args.String("name"); n != "" {
				pc, t, b, err := parseChord(n)
				if err != nil {
					return nil, AsError(err).WithParam("name")
				}
				typ, bass = t, b
				if !c.Args.Has("pitch") {
					root = 60 + pc
					if pc > 6 {
						root -= 12
					}
				}
			} else if !c.Args.Has("pitch") {
				return nil, Errf("invalid", "give a root pitch or a chord name").WithParam("pitch")
			}
			if typ == "" {
				typ = scaleTriad(c.P, root)
			}
			ps := notefx.ChordPitches(root, typ, c.Args.Int("inversion"), voiceIdx(c))
			if bass != nil {
				ps = append([]int{ps[0] - 1 - mod12(ps[0]-1-*bass)}, ps...)
			}
			l := c.Args.Float("length")
			if l < 0.03 {
				return nil, Errf("invalid", "length is too short").WithParam("length")
			}
			ids := stampNotes(c.P, cl, ps, c.Args.Float("start"), l, c.Args.Float("velocity"), clipBeats(c, cl, c.Args.Float("strum")))
			cl.SortNotes()
			return map[string]any{"notes": ids, "pitches": ps, "type": typ}, nil
		}})
	Register(&Command{Name: "chord.to-clip", Summary: "Play the chord track into a clip: block chords, broken, arpeggio, strums or a bassline", Mutates: true, Example: "noisemachine chord to-clip --track t1 --style arpeggio",
		Params: []Param{pID("track", "Instrument track for a new clip"), pID("clip", "Or an existing MIDI clip to fill"), def(pEnum("style", "How to play the chords", chordStyles...), "block"),
			pBeats("start", "Start beat (default: first chord)"), pBeats("end", "End beat (default: last chord)"), pPitch("center", "Middle of the range (default: C4, or C2 for basslines)"), voicing, def(pNum("velocity", "Level", 0.01, 1), 0.75), pBool("replace", "Clear the clip's notes first")},
		Run: func(c *Ctx) (any, error) {
			p, style := c.P, c.Args.String("style")
			if len(p.Chords) == 0 {
				return nil, Errf("invalid", "the chord track is empty").WithHint("add chords with chord.add or chord.generate")
			}
			var cl *model.Clip
			var err error
			if c.Args.Has("clip") {
				if cl, _, err = midiClip(c, "clip"); err != nil {
					return nil, err
				}
				if c.Args.Bool("replace") {
					cl.Notes = []*model.Note{}
				}
			} else {
				t, err := track(c, "track")
				if err != nil {
					return nil, err
				}
				if t.Kind != "instrument" {
					return nil, Errf("invalid", "chords need an instrument track").WithParam("track")
				}
				last := p.Chords[len(p.Chords)-1]
				a, b := p.Chords[0].Start, last.Start+last.Length
				if c.Args.Has("start") {
					a = c.Args.Float("start")
				}
				if c.Args.Has("end") {
					b = c.Args.Float("end")
				}
				if b <= a {
					return nil, Errf("invalid", "end must be after start").WithParam("end")
				}
				cl = &model.Clip{ID: p.NewID("c"), Name: strings.ToUpper(style[:1]) + style[1:], Kind: "midi", Start: r6(a), Length: r6(b - a), Swing: -1, Notes: []*model.Note{}}
				t.Clips = append(t.Clips, cl)
				sortClips(t)
			}
			center := 60
			if strings.Contains(style, "bass") {
				center = 40
			}
			if c.Args.Has("center") {
				center = c.Args.Int("center")
			}
			n := writeChords(p, cl, p.Chords, style, center, voiceIdx(c), c.Args.Float("velocity"))
			if n == 0 {
				return nil, Errf("invalid", "no chords in that range")
			}
			return map[string]any{"clip": cl.ID, "notes": n}, nil
		}})
}

// scaleTriad names the chord the scale gives on a root.
func scaleTriad(p *model.Project, root int) string {
	scale := p.Scale
	if n := len(model.Scales[scale]); n == 0 || n == 12 {
		return "maj"
	}
	a, b := notefx.ScaleStep(root, p.KeyRoot, scale, 2), notefx.ScaleStep(root, p.KeyRoot, scale, 4)
	base := model.SnapToScale(root, p.KeyRoot, scale)
	for _, t := range []string{"maj", "min", "dim", "aug", "sus4", "sus2"} {
		if iv := model.ChordTypes[t]; iv[1] == a-base && iv[2] == b-base {
			return t
		}
	}
	return "maj"
}
