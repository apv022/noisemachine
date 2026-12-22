package core

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/apv022/noisemachine/internal/dsp"
	"github.com/apv022/noisemachine/internal/model"
)

// The JSON-based diff is kept here as the reference for the fast one.

// Diff compares two projects structurally, keyed by stable ids where present.
// It walks the two JSON encodings lazily: a subtree whose bytes match is skipped
// without decoding, so one edit in a large song costs little.
func jsonDiff(a, b *model.Project) []Change {
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return []Change{{Path: "", Op: "change"}}
	}
	var out []Change
	diffRaw("", ja, jb, &out)
	filtered := out[:0]
	for _, c := range out {
		if c.Path == "/revision" {
			continue
		}
		filtered = append(filtered, c)
	}
	if len(filtered) > 500 {
		n := len(filtered)
		filtered = append(filtered[:500], Change{Path: "…", Op: "truncated", To: n - 500})
	}
	return filtered
}

func rawKind(r json.RawMessage) byte {
	for _, c := range r {
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		}
		return c
	}
	return 0
}

func rawValue(r json.RawMessage) any {
	var v any
	json.Unmarshal(r, &v)
	return v
}

// rawIDs returns each element's "id" when every element is an object with one.
func rawIDs(list []json.RawMessage) ([]string, bool) {
	ids := make([]string, len(list))
	for i, x := range list {
		if rawKind(x) != '{' {
			return nil, false
		}
		var h struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(x, &h) != nil || h.ID == "" {
			return nil, false
		}
		ids[i] = h.ID
	}
	return ids, true
}

func diffRaw(path string, a, b json.RawMessage, out *[]Change) {
	if bytes.Equal(a, b) {
		return
	}
	ka, kb := rawKind(a), rawKind(b)
	change := func() { *out = append(*out, Change{Path: path, Op: "change", From: rawValue(a), To: rawValue(b)}) }
	if ka != kb || (ka != '{' && ka != '[') {
		change()
		return
	}
	if ka == '{' {
		var am, bm map[string]json.RawMessage
		if json.Unmarshal(a, &am) != nil || json.Unmarshal(b, &bm) != nil {
			change()
			return
		}
		ks := make([]string, 0, len(am)+len(bm))
		for k := range am {
			ks = append(ks, k)
		}
		for k := range bm {
			if _, ok := am[k]; !ok {
				ks = append(ks, k)
			}
		}
		sort.Strings(ks)
		for _, k := range ks {
			x, xok := am[k]
			y, yok := bm[k]
			p := path + "/" + k
			switch {
			case xok && !yok:
				*out = append(*out, Change{Path: p, Op: "remove", From: rawValue(x)})
			case !xok && yok:
				*out = append(*out, Change{Path: p, Op: "add", To: rawValue(y)})
			default:
				diffRaw(p, x, y, out)
			}
		}
		return
	}
	var av, bv []json.RawMessage
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		change()
		return
	}
	aids, aok := rawIDs(av)
	bids, bok := rawIDs(bv)
	if !aok || !bok || len(av)+len(bv) == 0 {
		change() // unkeyed lists are compared whole
		return
	}
	am := map[string]json.RawMessage{}
	var order []string
	for i, x := range av {
		am[aids[i]] = x
		order = append(order, aids[i])
	}
	bm := map[string]json.RawMessage{}
	for i, x := range bv {
		bm[bids[i]] = x
		if _, ok := am[bids[i]]; !ok {
			order = append(order, bids[i])
		}
	}
	for _, id := range order {
		x, xok := am[id]
		y, yok := bm[id]
		p := path + "/" + id
		switch {
		case xok && !yok:
			*out = append(*out, Change{Path: p, Op: "remove", From: rawValue(x)})
		case !xok && yok:
			*out = append(*out, Change{Path: p, Op: "add", To: rawValue(y)})
		default:
			diffRaw(p, x, y, out)
		}
	}
	var ao, bo []string
	for _, id := range aids {
		if _, ok := bm[id]; ok {
			ao = append(ao, id)
		}
	}
	for _, id := range bids {
		if _, ok := am[id]; ok {
			bo = append(bo, id)
		}
	}
	if !reflect.DeepEqual(ao, bo) {
		*out = append(*out, Change{Path: path, Op: "reorder", From: ao, To: bo})
	}
}

func TestFastDiffMatchesJSONDiff(t *testing.T) {
	e := bigEngine(t)
	e.p.Tracks = e.p.Tracks[:4]
	base := e.p
	base.Chords = []*model.Chord{{ID: "ch1", Length: 4, Type: "maj"}}
	base.LyricLines = []*model.LyricLine{{ID: "ly1", Text: "a"}}
	base.TempoPoints = []model.TempoPoint{{ID: "tp1", Beat: 4, BPM: 90}}
	rng := dsp.NewRand(7)
	pick := func(n int) int { return int(rng.Next() % uint64(n)) }
	half := 0.5
	edits := []func(p *model.Project){
		func(p *model.Project) { p.Tempo++ },
		func(p *model.Project) { p.Tracks[pick(len(p.Tracks))].Gain = -float64(pick(20)) },
		func(p *model.Project) { t := p.Tracks[0]; t.Clips = t.Clips[1:] },
		func(p *model.Project) { p.Tracks = p.Tracks[1:] },
		func(p *model.Project) { p.Tracks[0], p.Tracks[1] = p.Tracks[1], p.Tracks[0] },
		func(p *model.Project) { c := p.Tracks[0].Clips[2]; c.Notes[pick(8)].Chance = &half },
		func(p *model.Project) { c := p.Tracks[0].Clips[2]; c.Notes[pick(8)].Pitch++ },
		func(p *model.Project) { c := p.Tracks[0].Clips[3]; c.Notes = nil },
		func(p *model.Project) { c := p.Tracks[0].Clips[4]; c.Notes = []*model.Note{} },
		func(p *model.Project) { c := p.Tracks[0].Clips[1]; c.PolyRows = map[string]float64{"36": 3} },
		func(p *model.Project) {
			c := p.Tracks[0].Clips[1]
			c.Controls = append(c.Controls, &model.Control{Type: "cc", Num: 1})
		},
		func(p *model.Project) { p.Tracks[0].Instrument.Params["level"] = rng.Float() },
		func(p *model.Project) { delete(p.Tracks[0].Instrument.Params, "tune") },
		func(p *model.Project) {
			p.Chords = append(p.Chords, &model.Chord{ID: "ch2", Start: 4, Length: 4, Type: "min"})
		},
		func(p *model.Project) { p.Chords = nil },
		func(p *model.Project) { p.TempoPoints[0].BPM++ },
		func(p *model.Project) { p.Tags = &model.Tags{Title: "x"} },
		func(p *model.Project) { p.Lyrics = "la" },
		func(p *model.Project) { p.UserPresets = append(p.UserPresets, &model.UserPreset{Name: "u"}) },
		func(p *model.Project) { p.Tracks[0].Width = &half },
		func(p *model.Project) {
			p.Tracks[0].Inserts = append(p.Tracks[0].Inserts, &model.Effect{ID: p.NewID("fx"), Type: "eq"})
		},
	}
	prev := base
	for i := 0; i < 200; i++ {
		next := prev.Clone()
		if len(next.Tracks) < 3 {
			next = base.Clone()
		}
		for k := 0; k < 1+pick(3); k++ {
			func() {
				defer func() { recover() }() // an earlier edit removed the target
				edits[pick(len(edits))](next)
			}()
		}
		a, _ := json.Marshal(toGeneric(jsonDiff(prev, next)))
		b, _ := json.Marshal(toGeneric(Diff(prev, next)))
		if !bytes.Equal(a, b) {
			t.Fatalf("round %d\nwant %.2000s\ngot  %.2000s", i, a, b)
		}
		prev = next
	}
	if d := Diff(base, base.Clone()); len(d) != 0 {
		t.Fatalf("clone differs: %v", d)
	}
	if !reflect.DeepEqual(base, base.Clone()) {
		t.Fatal("clone is not equal")
	}
}
