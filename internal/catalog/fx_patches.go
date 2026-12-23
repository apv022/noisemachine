package catalog

import "strings"

// Two defining controls per patch. Unspecified controls take catalog defaults.
func init() {
	type setting struct {
		label string
		a, b  float64
	}
	bank := func(kind, tag, x, y string, values ...setting) {
		for _, v := range values {
			slug := strings.ToLower(strings.ReplaceAll(v.label, " ", "-"))
			addPreset(&Preset{Name: kind + "/" + slug, Label: v.label, Kind: kind, Tags: []string{tag, kind}, Params: map[string]float64{x: v.a, y: v.b}})
		}
	}
	bank("hall", "space", "size", "decay", setting{"Recital", 15, 1.3}, setting{"Orchestral", 36, 2.1}, setting{"Long nave", 54, 6}, setting{"Orbit", 68, 13})
	bank("room", "space", "room", "decay", setting{"Booth", 0, .21}, setting{"Drum room", 1, .48}, setting{"Club stage", 3, .9}, setting{"Landing", 5, 1.8})
	bank("plate", "vocal", "decay", "damping", setting{"Snare foil", .55, 9000}, setting{"Warm backing", 1.4, 3800}, setting{"Airy lead", 2.2, 12000}, setting{"Dark wash", 5, 2400})
	bank("spring", "guitar", "decay", "chirp", setting{"Short tank", .6, .35}, setting{"Surf splash", 2.8, .96}, setting{"Loose coil", 4, .27}, setting{"Muted spring", 1.3, .08})
	bank("shimmer", "ambient", "pitch", "decay", setting{"Silver fifth", 7, 5}, setting{"Low tide", -12, 3}, setting{"Two floors", 24, 7}, setting{"Overtone", 19, 10})
	bank("ensemble", "strings", "rate", "depth", setting{"Small section", .28, .3}, setting{"Wide strings", .65, .85}, setting{"Slow water", .12, .6}, setting{"Reed wobble", 2, .4})
	bank("tremolo", "pulse", "rate", "depth", setting{"Heartbeat", 1.4, .7}, setting{"Low ripple", 3, .18}, setting{"Fast chops", 9, 1}, setting{"Motor", 17, .55})
	bank("autopan", "stereo", "sync", "depth", setting{"Bar swing", 12, .9}, setting{"Slow drift", 13, .55}, setting{"Beat swing", 9, .75}, setting{"Nervous", 3, .4})
	bank("vibrato", "pitch", "rate", "depth", setting{"Gentle shake", 5, 12}, setting{"Worn tape", .4, 21}, setting{"Fast flutter", 10, 8}, setting{"Deep bend", 2, 100})
	bank("pitchshift", "harmony", "semitones", "fine", setting{"Low fifth", -5, -2}, setting{"Major third", 4, -14}, setting{"Minor third", 3, 16}, setting{"High double", 12, 6})
	bank("granular", "ambient", "size", "semitones", setting{"Dust", 14, 7}, setting{"Broken ice", 27, 12}, setting{"Glass drone", 115, 5}, setting{"Slow cloud", 150, -12})
	bank("comb", "resonance", "frequency", "feedback", setting{"Bass wire", 82.4, .86}, setting{"Bright wire", 660, .79}, setting{"Hollow tube", 146.8, -.82}, setting{"Tiny metal", 1760, -.74})
	bank("formant", "vocal", "vowel", "size", setting{"Open alto", 0, 2}, setting{"Dark mouth", 3, -5}, setting{"Thin reed", 2, 4}, setting{"Low whistle", 4, -7})
	bank("vocoder", "vocal", "frequency", "release", setting{"Robot bass", 55, 80}, setting{"Sung pad", 220, 245}, setting{"Quick syllables", 147, 20}, setting{"High choir", 330, 400})
	bank("talkbox", "vocal", "frequency", "width", setting{"Low speech", 82, 3}, setting{"Narrow lead", 196, 2}, setting{"Round voice", 130, 6}, setting{"Bright speech", 262, 8})
	bank("spectralblur", "ambient", "time", "diffusion", setting{"Soft edges", 55, .4}, setting{"Frost", 180, .76}, setting{"Fog bank", 720, .9}, setting{"Long mist", 1850, 1})
	bank("lofi", "drums", "bits", "hold", setting{"Old sampler", 12, 2}, setting{"Handheld", 7, 5}, setting{"Broken toy", 4, 12}, setting{"Pixel percussion", 6, 3})
	bank("radio", "speaker", "low", "high", setting{"Intercom", 500, 2800}, setting{"Shortwave", 740, 1800}, setting{"Small speaker", 180, 5500}, setting{"Phone line", 300, 3400})
	bank("amp", "guitar", "model", "drive", setting{"Clean rhythm", 0, 3}, setting{"Garage crunch", 1, 18}, setting{"Hot solo", 2, 26}, setting{"Bass stack", 3, 10})
	bank("cabinet", "guitar", "lowcut", "highcut", setting{"Open back", 105, 6200}, setting{"Bass cab", 42, 3700}, setting{"Small combo", 168, 7100}, setting{"Dark stack", 78, 2900})
}
