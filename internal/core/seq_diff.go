package core

import (
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/apv022/noisemachine/internal/model"
)

// Diff compares two projects structurally, keyed by stable ids where present,
// using the names and omit rules of the JSON format. It walks the structs
// directly, so one edit in a large song costs little.
func Diff(a, b *model.Project) []Change {
	var out []Change
	diffStruct(nil, reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem(), &out)
	filtered := out[:0]
	for _, c := range out {
		if c.Path != "/revision" {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) > 500 {
		n := len(filtered)
		filtered = append(filtered[:500], Change{Path: "…", Op: "truncated", To: n - 500})
	}
	return filtered
}

// step is one element of a path; the string is only built for a change.
type step struct {
	up   *step
	name string
}

func (s *step) String() string {
	if s == nil {
		return ""
	}
	return s.up.String() + "/" + s.name
}

type jsonField struct {
	i    int
	name string
	omit bool
}

var jsonFields sync.Map // reflect.Type -> []jsonField sorted by name

func fieldsOf(t reflect.Type) []jsonField {
	if v, ok := jsonFields.Load(t); ok {
		return v.([]jsonField)
	}
	var out []jsonField
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		if tag == "-" || !t.Field(i).IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "" {
			name = t.Field(i).Name
		}
		out = append(out, jsonField{i, name, strings.Contains(opts, "omitempty")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	jsonFields.Store(t, out)
	return out
}

func emptyJSON(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Map, reflect.Slice, reflect.String, reflect.Array:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return v.IsZero()
}

func plain(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Float64, reflect.Float32:
		return v.Float()
	case reflect.Int, reflect.Int64, reflect.Int32:
		return float64(v.Int())
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return v.Bool()
	}
	return toGeneric(v.Interface())
}

func diffStruct(at *step, a, b reflect.Value, out *[]Change) {
	for _, f := range fieldsOf(a.Type()) {
		x, y := a.Field(f.i), b.Field(f.i)
		if f.omit {
			ex, ey := emptyJSON(x), emptyJSON(y)
			if ex && ey {
				continue
			}
			if ex {
				*out = append(*out, Change{Path: at.String() + "/" + f.name, Op: "add", To: plain(y)})
				continue
			}
			if ey {
				*out = append(*out, Change{Path: at.String() + "/" + f.name, Op: "remove", From: plain(x)})
				continue
			}
		}
		switch x.Kind() {
		case reflect.Float64:
			if x.Float() == y.Float() {
				continue
			}
		case reflect.String:
			if x.String() == y.String() {
				continue
			}
		case reflect.Bool:
			if x.Bool() == y.Bool() {
				continue
			}
		case reflect.Int, reflect.Int64:
			if x.Int() == y.Int() {
				continue
			}
		}
		diffValue(&step{at, f.name}, x, y, out)
	}
}

func diffValue(at *step, a, b reflect.Value, out *[]Change) {
	change := func() { *out = append(*out, Change{Path: at.String(), Op: "change", From: plain(a), To: plain(b)}) }
	switch a.Kind() {
	case reflect.Pointer:
		switch {
		case a.IsNil() && b.IsNil():
		case a.IsNil() || b.IsNil():
			change()
		default:
			diffValue(at, a.Elem(), b.Elem(), out)
		}
	case reflect.Struct:
		diffStruct(at, a, b, out)
	case reflect.Map:
		if a.IsNil() != b.IsNil() {
			change()
			return
		}
		var ks []string
		for _, k := range a.MapKeys() {
			ks = append(ks, k.String())
		}
		for _, k := range b.MapKeys() {
			if !a.MapIndex(k).IsValid() {
				ks = append(ks, k.String())
			}
		}
		sort.Strings(ks)
		for _, k := range ks {
			key := reflect.ValueOf(k)
			x, y := a.MapIndex(key), b.MapIndex(key)
			p := &step{at, k}
			switch {
			case !y.IsValid():
				*out = append(*out, Change{Path: p.String(), Op: "remove", From: plain(x)})
			case !x.IsValid():
				*out = append(*out, Change{Path: p.String(), Op: "add", To: plain(y)})
			default:
				diffValue(p, x, y, out)
			}
		}
	case reflect.Slice:
		diffSlice(at, a, b, out)
	default:
		if !a.Equal(b) {
			change()
		}
	}
}

// idOf returns the element's "id" field, or "" when it has none.
func idOf(v reflect.Value) string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return ""
	}
	for _, f := range fieldsOf(v.Type()) {
		if f.name == "id" {
			return v.Field(f.i).String()
		}
	}
	return ""
}

func idsOf(v reflect.Value) ([]string, bool) {
	ids := make([]string, v.Len())
	for i := range ids {
		if ids[i] = idOf(v.Index(i)); ids[i] == "" {
			return nil, false
		}
	}
	return ids, true
}

func diffSlice(at *step, a, b reflect.Value, out *[]Change) {
	if a.IsNil() && b.IsNil() || a.Len() == 0 && b.Len() == 0 && !a.IsNil() && !b.IsNil() {
		return
	}
	if na, ok := a.Interface().([]*model.Note); ok {
		// notes are most of a song: compare them as plain values first
		nb := b.Interface().([]*model.Note)
		same := len(na) == len(nb)
		for i := 0; same && i < len(na); i++ {
			same = *na[i] == *nb[i]
		}
		if same {
			return
		}
	}
	whole := func() { *out = append(*out, Change{Path: at.String(), Op: "change", From: plain(a), To: plain(b)}) }
	if a.IsNil() || b.IsNil() {
		whole()
		return
	}
	aids, aok := idsOf(a)
	bids, bok := idsOf(b)
	if !aok || !bok {
		if !reflect.DeepEqual(a.Interface(), b.Interface()) {
			whole() // unkeyed lists are compared whole
		}
		return
	}
	if slices.Equal(aids, bids) {
		for i, id := range aids {
			diffValue(&step{at, id}, a.Index(i), b.Index(i), out)
		}
		return
	}
	am, bm := map[string]int{}, map[string]int{}
	order := slices.Clone(aids)
	for i, id := range aids {
		am[id] = i
	}
	for i, id := range bids {
		bm[id] = i
		if _, ok := am[id]; !ok {
			order = append(order, id)
		}
	}
	for _, id := range order {
		i, xok := am[id]
		j, yok := bm[id]
		p := &step{at, id}
		switch {
		case !yok:
			*out = append(*out, Change{Path: p.String(), Op: "remove", From: plain(a.Index(i))})
		case !xok:
			*out = append(*out, Change{Path: p.String(), Op: "add", To: plain(b.Index(j))})
		default:
			diffValue(p, a.Index(i), b.Index(j), out)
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
	if !slices.Equal(ao, bo) {
		*out = append(*out, Change{Path: at.String(), Op: "reorder", From: ao, To: bo})
	}
}
