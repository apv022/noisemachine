package catalog

var StudioVoices = []string{"organ", "epiano", "pluck", "bell", "strings", "brass", "choir", "chip", "sub808", "mallet"}

func init() {
	for _, s := range []struct {
		id, label, desc                 string
		attack, decay, sustain, release float64
	}{
		{"organ", "Tonewheel organ", "Nine harmonic drawbars with rotating amplitude and stereo motion", .005, .18, .91, .08},
		{"epiano", "Electric piano", "Tine and body oscillators with velocity-sensitive FM attack", .003, 2.5, .08, .22},
		{"pluck", "Plucked string", "Fractional delay string with pick position and damping", .001, 2, .2, .18},
		{"bell", "Modal bell", "Six detuned modes with independent decay rates", .003, 3, .12, 1.1},
		{"strings", "String ensemble", "Three detuned saws with moving stereo spread", .26, .65, .85, .62},
		{"brass", "Brass section", "Opening harmonic spectrum and a short embouchure pitch bend", .07, .32, .7, .14},
		{"choir", "Vowel choir", "Harmonics shaped by moving vowel formants", .18, .6, .86, .45},
		{"chip", "Chip synth", "Band-limited pulse, triangle or clocked noise", .002, .24, .7, .06},
		{"sub808", "808 bass", "Decaying sine, pitch drop and saturation", .002, 1.2, .18, .13},
		{"mallet", "Mallet", "Damped bar modes and a short noise strike", .002, .84, .02, .24},
	} {
		p := []Param{lin("tone", "Brightness", "", 0, 1, .55), lin("color", "Character", "", 0, 1, .36), lin("motion", "Motion", "", 0, 1, .2), logp("attack", "Attack", "s", .001, 3, s.attack), logp("decay", "Decay", "s", .02, 10, s.decay), lin("sustain", "Sustain", "", 0, 1, s.sustain), logp("release", "Release", "s", .01, 5, s.release)}
		if s.id == "organ" {
			for i, name := range []string{"16′", "5⅓′", "8′", "4′", "2⅔′", "2′", "1⅗′", "1⅓′", "1′"} {
				p = append(p, lin("bar"+string(rune('1'+i)), name, "", 0, 8, []float64{2, 1, 8, 6, 3, 2, 1, 1, 0}[i]))
			}
		}
		if s.id == "chip" {
			p = append(p, enump("wave", "Wave", 0, "pulse", "triangle", "noise"))
		}
		p = append(p, voiceParams(24, 12, 0, .002)...)
		AddInstrument(&Kind{Type: s.id, Label: s.label, Desc: s.desc, Params: p})
	}
}

func init() {
	for _, id := range StudioVoices {
		k, _ := Instrument(id)
		defaults := k.Defaults()
		for i, c := range []struct {
			name                string
			tone, color, motion float64
		}{
			{"velvet", .25, .25, .12}, {"amber", .45, .65, .17}, {"silver", .72, .31, .3}, {"prism", .9, .8, .5}, {"drift", .61, .48, .86},
		} {
			for j, a := range []struct {
				name                            string
				attack, decay, sustain, release float64
			}{
				{"natural", defaults["attack"], defaults["decay"], defaults["sustain"], defaults["release"]},
				{"short", .003, .19, .14, .08}, {"swell", .35, 1.2, .76, .9}, {"trail", .025, 1.8, .42, 1.45},
			} {
				params := map[string]float64{"tone": c.tone, "color": c.color, "motion": c.motion, "attack": a.attack, "decay": a.decay, "sustain": a.sustain, "release": a.release}
				if id == "chip" {
					params["wave"] = float64(i % 3)
				}
				if id == "organ" {
					params["bar1"] = float64(i + 1)
					params["bar4"] = float64(8 - i)
					params["bar7"] = float64(i)
				}
				params["level"] = studioLevels[id][i*4+j]
				addPreset(&Preset{Name: id + "/" + c.name + "-" + a.name, Kind: id, Label: k.Label + " · " + c.name + " " + a.name, Params: params})
			}
		}
	}
}

// Per-patch trim in dB, measured on the same triad as the FM bank.
var studioLevels = map[string][20]float64{
	"organ":   {-16.3, -4.2, -15.2, -14.1, -17.8, -5.6, -16.7, -15.6, -17.0, -5.1, -15.9, -14.9, -18.9, -7.1, -17.8, -16.8, -18.4, -6.9, -17.2, -16.3},
	"epiano":  {-14.6, -6.2, -17.4, -16.2, -14.5, -6.4, -17.4, -16.2, -14.8, -6.6, -17.5, -16.4, -14.8, -6.8, -17.5, -16.4, -15.0, -7.1, -17.6, -16.5},
	"pluck":   {-0.3, 4.9, 3.7, 0.0, -0.4, 4.6, 5.0, 0.0, 0.8, 6.1, 5.3, 1.1, 0.4, 5.9, 4.1, 0.6, -1.4, 4.8, -0.4, -1.8},
	"bell":    {-14.5, -5.3, -15.7, -15.0, -15.3, -6.3, -16.2, -15.7, -16.4, -7.6, -17.0, -16.8, -17.1, -8.6, -17.4, -17.5, -15.5, -6.8, -16.1, -15.9},
	"strings": {-16.2, -3.2, -15.8, -14.3, -13.0, 0.4, -12.6, -11.5, -12.0, -1.1, -11.6, -10.2, -14.3, -4.0, -14.0, -12.6, -13.9, -1.2, -13.4, -12.2},
	"brass":   {-18.3, -7.8, -19.3, -18.1, -18.4, -7.8, -19.5, -18.2, -18.7, -8.1, -19.8, -18.5, -19.0, -8.1, -20.1, -18.7, -18.6, -7.9, -19.7, -18.4},
	"choir":   {-17.2, -5.2, -16.7, -15.5, -15.7, -4.2, -15.3, -14.1, -17.5, -5.6, -17.0, -15.8, -17.4, -6.6, -17.0, -16.0, -16.5, -4.6, -16.1, -14.7},
	"chip":    {-15.8, -5.7, -16.8, -15.7, -16.0, -5.6, -17.1, -15.8, -16.0, -5.9, -16.9, -15.8, -17.8, -7.4, -18.9, -17.6, -16.0, -5.6, -17.1, -15.8},
	"sub808":  {-14.1, -7.6, -17.7, -17.0, -14.8, -8.5, -18.4, -17.8, -15.3, -8.9, -18.9, -18.3, -15.5, -9.2, -19.1, -18.5, -15.2, -8.7, -18.8, -18.1},
	"mallet":  {-9.3, -5.4, -15.7, -15.0, -10.2, -6.3, -16.2, -15.7, -11.7, -7.8, -17.0, -16.8, -12.6, -8.7, -17.4, -17.4, -10.8, -7.0, -16.1, -15.9},
}
