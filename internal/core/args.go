package core

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

// Args are validated command arguments.
type Args map[string]any

var registry = map[string]*Command{}

// Register adds a command to the manifest.
func Register(c *Command) {
	if _, dup := registry[c.Name]; dup {
		panic("duplicate command " + c.Name)
	}
	if c.Group == "" {
		c.Group = strings.SplitN(c.Name, ".", 2)[0]
	}
	// Advanced operations without a custom editor get a manifest-driven
	// Library form. The UI coverage test requires a matching static route.
	if len(c.UI) == 0 {
		c.UI = []string{"commands:" + strings.ReplaceAll(c.Name, ".", "-")}
	}
	registry[c.Name] = c
}

// Lookup finds a command.
func Lookup(name string) (*Command, bool) { c, ok := registry[name]; return c, ok }

// Commands returns every command sorted by name.
func Commands() []*Command {
	out := make([]*Command, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func f64(x float64) *float64 { return &x }

// helpers to declare params
func pStr(name, desc string) Param  { return Param{Name: name, Type: "string", Desc: desc} }
func pID(name, desc string) Param   { return Param{Name: name, Type: "id", Desc: desc} }
func pIDs(name, desc string) Param  { return Param{Name: name, Type: "ids", Desc: desc} }
func pBool(name, desc string) Param { return Param{Name: name, Type: "bool", Desc: desc} }
func pJSON(name, desc string) Param { return Param{Name: name, Type: "json", Desc: desc} }
func pPath(name, desc string) Param { return Param{Name: name, Type: "path", Desc: desc} }
func pNum(name, desc string, min, max float64) Param {
	return Param{Name: name, Type: "number", Desc: desc, Min: f64(min), Max: f64(max)}
}
func pInt(name, desc string, min, max float64) Param {
	return Param{Name: name, Type: "int", Desc: desc, Min: f64(min), Max: f64(max)}
}
func pBeats(name, desc string) Param {
	return Param{Name: name, Type: "beats", Desc: desc, Min: f64(0), Max: f64(model.MaxSongBeats)}
}
func pPitch(name, desc string) Param {
	return Param{Name: name, Type: "pitch", Desc: desc + " (MIDI number or name like C4, F#3)", Min: f64(0), Max: f64(127)}
}
func pEnum(name, desc string, opts ...string) Param {
	return Param{Name: name, Type: "enum", Desc: desc, Enum: opts}
}
func req(p Param) Param        { p.Required = true; return p }
func def(p Param, v any) Param { p.Default = v; return p }

// ParseArgs validates raw arguments against the command's schema. Strings are
// accepted for every type so the CLI and agents can pass flags verbatim.
func ParseArgs(c *Command, raw map[string]any) (Args, error) {
	out := Args{}
	known := map[string]*Param{}
	for i := range c.Params {
		known[c.Params[i].Name] = &c.Params[i]
	}
	for k := range raw {
		if _, ok := known[k]; !ok {
			names := make([]string, 0, len(known))
			for n := range known {
				names = append(names, n)
			}
			sort.Strings(names)
			return nil, Errf("invalid", "unknown argument %q for %s", k, c.Name).WithParam(k).
				WithHint("valid arguments: " + strings.Join(names, ", "))
		}
	}
	for _, p := range c.Params {
		v, ok := raw[p.Name]
		if !ok || v == nil {
			if p.Required {
				return nil, Errf("invalid", "missing required argument").WithParam(p.Name).WithHint(p.Desc)
			}
			if p.Default != nil {
				out[p.Name] = p.Default
			}
			continue
		}
		cv, err := convert(p, v)
		if err != nil {
			return nil, Errf("invalid", "%v", err).WithParam(p.Name).WithHint(p.Desc)
		}
		out[p.Name] = cv
	}
	return out, nil
}

func convert(p Param, v any) (any, error) {
	s, isStr := v.(string)
	num := func() (float64, error) {
		switch x := v.(type) {
		case float64:
			return x, nil
		case int:
			return float64(x), nil
		case json.Number:
			return x.Float64()
		case string:
			return strconv.ParseFloat(strings.TrimSpace(x), 64)
		}
		return 0, fmt.Errorf("expected a number, got %T", v)
	}
	rng := func(f float64) error {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("must be a finite number")
		}
		if p.Min != nil && f < *p.Min {
			return fmt.Errorf("%g is below the minimum %g", f, *p.Min)
		}
		if p.Max != nil && f > *p.Max {
			return fmt.Errorf("%g is above the maximum %g", f, *p.Max)
		}
		return nil
	}
	switch p.Type {
	case "string", "path":
		if !isStr {
			return nil, fmt.Errorf("expected a string")
		}
		if len(s) > 4096 || strings.ContainsRune(s, 0) {
			return nil, fmt.Errorf("string is too long or contains NUL")
		}
		return s, nil
	case "id":
		if !isStr || s == "" || len(s) > 64 {
			return nil, fmt.Errorf("expected an id like t1 or c3")
		}
		return s, nil
	case "ids":
		var ids []string
		switch x := v.(type) {
		case string:
			for _, part := range strings.Split(x, ",") {
				if t := strings.TrimSpace(part); t != "" {
					ids = append(ids, t)
				}
			}
		case []any:
			for _, e := range x {
				es, ok := e.(string)
				if !ok {
					return nil, fmt.Errorf("expected a list of ids")
				}
				ids = append(ids, es)
			}
		case []string:
			ids = x
		default:
			return nil, fmt.Errorf("expected ids (comma-separated or a list)")
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("expected at least one id")
		}
		return ids, nil
	case "bool":
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			switch strings.ToLower(x) {
			case "1", "true", "yes", "on":
				return true, nil
			case "0", "false", "no", "off":
				return false, nil
			}
		case float64:
			return x != 0, nil
		}
		return nil, fmt.Errorf("expected true or false")
	case "int":
		f, err := num()
		if err != nil {
			return nil, err
		}
		if f != math.Trunc(f) {
			return nil, fmt.Errorf("expected a whole number")
		}
		if err := rng(f); err != nil {
			return nil, err
		}
		return f, nil
	case "number", "beats":
		f, err := num()
		if err != nil && isStr && p.Type == "beats" {
			f, err = parseBarBeat(s)
		}
		if err != nil {
			return nil, err
		}
		if err := rng(f); err != nil {
			return nil, err
		}
		return f, nil
	case "pitch":
		if isStr {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				v = float64(n)
			} else {
				n, err := model.ParsePitch(s)
				if err != nil {
					return nil, err
				}
				return float64(n), nil
			}
		}
		f, err := num()
		if err != nil {
			return nil, err
		}
		if err := rng(math.Round(f)); err != nil {
			return nil, err
		}
		return math.Round(f), nil
	case "enum":
		if !isStr {
			if f, err := num(); err == nil && f == math.Trunc(f) && int(f) >= 0 && int(f) < len(p.Enum) {
				return p.Enum[int(f)], nil
			}
			return nil, fmt.Errorf("expected one of %s", strings.Join(p.Enum, ", "))
		}
		for _, e := range p.Enum {
			if e == s {
				return s, nil
			}
		}
		return nil, fmt.Errorf("%q is not one of %s", s, strings.Join(p.Enum, ", "))
	case "json":
		if isStr {
			var x any
			dec := json.NewDecoder(strings.NewReader(s))
			if err := dec.Decode(&x); err != nil {
				return nil, fmt.Errorf("expected JSON: %v", err)
			}
			return x, nil
		}
		return v, nil
	}
	return v, nil
}

// parseBarBeat accepts "bar:beat" (1-based, 4/4 assumed) e.g. "5:1" = beat 16.
func parseBarBeat(s string) (float64, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("expected beats (e.g. 16) or bar:beat (e.g. 5:1)")
	}
	bar, err1 := strconv.ParseFloat(parts[0], 64)
	beat, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || bar < 1 || beat < 1 {
		return 0, fmt.Errorf("bad bar:beat %q", s)
	}
	return (bar-1)*4 + beat - 1, nil
}

// Has reports whether an argument was given (or defaulted).
func (a Args) Has(k string) bool { _, ok := a[k]; return ok }

// String returns a string argument.
func (a Args) String(k string) string { s, _ := a[k].(string); return s }

// Float returns a number argument.
func (a Args) Float(k string) float64 { f, _ := a[k].(float64); return f }

// Int returns an integer argument.
func (a Args) Int(k string) int { f, _ := a[k].(float64); return int(f) }

// Bool returns a bool argument.
func (a Args) Bool(k string) bool { b, _ := a[k].(bool); return b }

// IDs returns a list argument.
func (a Args) IDs(k string) []string { s, _ := a[k].([]string); return s }

// Decode decodes a json argument into dst.
func (a Args) Decode(k string, dst any) error {
	v, ok := a[k]
	if !ok {
		return Errf("invalid", "missing argument").WithParam(k)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return Errf("invalid", "%v", err).WithParam(k)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return Errf("invalid", "bad value: %v", err).WithParam(k)
	}
	return nil
}

// Manifest is the machine-readable capability list.
type Manifest struct {
	App        string     `json:"app"`
	API        string     `json:"api"`
	Version    string     `json:"version"`
	Format     string     `json:"projectFormat"`
	FormatVer  int        `json:"projectFormatVersion"`
	Commands   []*Command `json:"commands"`
	Playback   any        `json:"playback,omitempty"`
	Capture    any        `json:"capture,omitempty"`
	Transports []string   `json:"transports"`
}

// Version of the app (set by main via ldflags or constant).
var Version = "0.2.0"

// BuildManifest returns the capability list.
func BuildManifest(extra map[string]any) *Manifest {
	m := &Manifest{App: "noisemachine", API: APIVersion, Version: Version, Format: model.Format, FormatVer: model.Version,
		Commands: Commands(), Transports: []string{"cli", "http-json (loopback)", "server-sent events"}}
	if extra != nil {
		m.Playback = extra["playback"]
		m.Capture = extra["capture"]
	}
	return m
}

// JSONSchema describes a command's arguments as a JSON Schema object.
func JSONSchema(c *Command) map[string]any {
	props := map[string]any{}
	var required []string
	for _, p := range c.Params {
		s := map[string]any{"description": p.Desc}
		switch p.Type {
		case "int":
			s["type"] = "integer"
		case "number":
			s["type"] = "number"
		case "bool":
			s["type"] = "boolean"
		case "enum":
			s["type"] = "string"
			s["enum"] = p.Enum
		case "ids":
			s["type"] = "array"
			s["items"] = map[string]any{"type": "string"}
		case "json":
			s["description"] = p.Desc + " (JSON value)"
		case "beats":
			s["type"] = []string{"number", "string"}
			s["description"] = p.Desc + " (beats, or bar:beat such as 5:1)"
		case "pitch":
			s["type"] = []string{"integer", "string"}
			s["description"] = p.Desc + " (MIDI number or name such as C4)"
		default:
			s["type"] = "string"
		}
		if p.Min != nil {
			s["minimum"] = *p.Min
		}
		if p.Max != nil {
			s["maximum"] = *p.Max
		}
		if p.Default != nil {
			s["default"] = p.Default
		}
		props[p.Name] = s
		if p.Required {
			required = append(required, p.Name)
		}
	}
	out := map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "title": c.Name, "description": c.Summary,
		"type": "object", "properties": props, "additionalProperties": false,
		"x-mutates": c.Mutates, "x-long": c.Long, "x-ui": c.UI}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}
