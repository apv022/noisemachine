// Package cli is the noisemachine command line. Every command in the manifest
// is reachable as `noisemachine <group> <action> --param value`, routed to a
// running server for the project if there is one, else executed in-process
// on the same engine.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/apv022/noisemachine/internal/audio"
	"github.com/apv022/noisemachine/internal/capture"
	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/server"
	"github.com/apv022/noisemachine/internal/store"
)

// Exit codes.
const (
	ExitOK       = 0
	ExitFail     = 1
	ExitUsage    = 2
	ExitConflict = 3
	ExitNotFound = 4
)

type globals struct {
	desktop  bool
	project  string
	json     bool
	dryRun   bool
	expect   *int64
	local    bool
	quiet    bool
	async    bool
	client   string
	stdout   io.Writer
	stderr   io.Writer
	stdin    io.Reader
	staticFS fs.FS
}

// Run executes the CLI and returns the exit code.
func Run(args []string, static fs.FS) int {
	g := &globals{stdout: os.Stdout, stderr: os.Stderr, stdin: os.Stdin, staticFS: static, client: "cli"}
	if p := os.Getenv("NOISEMACHINE_PROJECT"); p != "" {
		g.project = p
	}
	rest, err := g.parse(args)
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitUsage
	}
	if len(rest) == 0 {
		usage(g.stdout)
		return ExitOK
	}
	switch rest[0] {
	case "help", "-h", "--help":
		if len(rest) > 1 {
			return g.help(strings.Join(rest[1:], " "))
		}
		usage(g.stdout)
		return ExitOK
	case "version", "--version":
		fmt.Fprintf(g.stdout, "noisemachine %s (api %s, project format %d)\n", core.Version, core.APIVersion, 1)
		return ExitOK
	case "projects":
		return g.projects(rest[1:])
	case "init":
		return g.cmdInit(rest[1:])
	case "doctor":
		g.json = g.json || hasFlag(rest[1:], "--json")
		return g.doctor()
	case "install":
		g.json = g.json || hasFlag(rest[1:], "--json")
		return g.install()
	case "desktop":
		g.desktop = true
		return g.cmdServe(rest[1:])
	case "serve":
		return g.cmdServe(rest[1:])
	case "capabilities":
		m := core.BuildManifest(map[string]any{"capture": capture.IO{}.Devices()})
		if g.json || hasFlag(rest[1:], "--json") {
			return g.printJSON(m)
		}
		printCommands(g.stdout)
		return ExitOK
	case "schema":
		if len(rest) < 2 {
			fmt.Fprintln(g.stderr, "usage: noisemachine schema <command>")
			return ExitUsage
		}
		c, ok := lookup(rest[1:])
		if !ok {
			fmt.Fprintf(g.stderr, "error [unknown_command]: no command %q\n", strings.Join(rest[1:], " "))
			return ExitNotFound
		}
		return g.printJSON(core.JSONSchema(c))
	case "record":
		if hasFlag(rest[1:], "--stdin") {
			return g.cmdRecordStdin(rest[1:])
		}
	}
	if c, _ := resolve(rest); c == nil {
		rest = shortcut(rest)
	}
	cmd, n := resolve(rest)

	if cmd == nil {
		fmt.Fprintf(g.stderr, "error [unknown_command]: no command %q\nhint: run `noisemachine capabilities` to list commands\n", strings.Join(rest[:min(2, len(rest))], " "))
		return ExitNotFound
	}
	cargs, help, err := parseCmdArgs(cmd, g.trailingGlobals(cmd, rest[n:]))
	if err != nil {
		fmt.Fprintf(g.stderr, "error [usage]: %v\nhint: noisemachine %s --help\n", err, cliName(cmd))
		return ExitUsage
	}
	if help {
		return g.help(cmd.Name)
	}
	req := core.Request{Command: cmd.Name, Args: cargs, ExpectRevision: g.expect, DryRun: g.dryRun, Client: g.client}
	b, err := g.backend()
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitFail
	}
	defer b.Close()
	resp := g.execWait(b, cmd, req)
	return g.output(cmd, resp)
}

var shortcuts = map[string]string{"record": "record.capture", "play": "playback.play", "stop": "playback.stop", "export": "render.export",
	"preview": "render.preview", "state": "state.get", "info": "project.info", "transcribe": "transcribe.run", "devices": "device.list"}

func shortcut(rest []string) []string {
	if full, ok := shortcuts[rest[0]]; ok {
		return append([]string{full}, rest[1:]...)
	}
	return rest
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (g *globals) parse(args []string) ([]string, error) {
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		next := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		switch name {
		case "C", "project", "p":
			v, err := next()
			if err != nil {
				return nil, err
			}
			g.project = v
		case "json":
			g.json = true
		case "dry-run":
			g.dryRun = true
		case "expect-revision":
			v, err := next()
			if err != nil {
				return nil, err
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("--expect-revision must be an integer")
			}
			g.expect = &n
		case "local":
			g.local = true
		case "quiet", "q":
			g.quiet = true
		case "async":
			g.async = true
		case "client":
			v, err := next()
			if err != nil {
				return nil, err
			}
			g.client = v
		case "h", "help":
			return append([]string{"help"}, args[i+1:]...), nil
		case "version":
			return []string{"version"}, nil
		default:
			// unknown leading flag: leave it for the command
			return args[i:], nil
		}
	}
	return args[i:], nil
}

// trailingGlobals lets global flags appear after the command too, unless the
// command has a parameter of the same name.
func (g *globals) trailingGlobals(c *core.Command, args []string) []string {
	own := map[string]bool{}
	for _, p := range c.Params {
		own[kebab(p.Name)] = true
	}
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || own[name] {
			out = append(out, a)
			continue
		}
		switch name {
		case "json":
			g.json = true
		case "dry-run":
			g.dryRun = true
		case "quiet", "q":
			g.quiet = true
		case "async":
			g.async = true
		case "local":
			g.local = true
		case "expect-revision", "C", "project":
			if !hasVal && i+1 < len(args) {
				i++
				val = args[i]
			}
			if name == "expect-revision" {
				if n, err := strconv.ParseInt(val, 10, 64); err == nil {
					g.expect = &n
				}
			} else {
				g.project = val
			}
		default:
			out = append(out, a)
		}
	}
	return out
}

func (g *globals) projectDir() (string, error) {
	d := g.project
	if d == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// walk up to find project.json
		for cur := wd; ; {
			if _, err := os.Stat(filepath.Join(cur, store.ProjectFile)); err == nil {
				return cur, nil
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
		return "", errors.New("no project here; pass --project DIR, set NOISEMACHINE_PROJECT, or run `noisemachine init DIR`")
	}
	return filepath.Abs(d)
}

// ---------- backends ----------

type backend interface {
	exec(ctx context.Context, req core.Request) *core.Response
	Close()
	name() string
}

type remote struct {
	url, token string
	hc         *http.Client
}

func (r *remote) name() string { return "server " + r.url }
func (r *remote) Close()       {}
func (r *remote) exec(ctx context.Context, req core.Request) *core.Response {
	b, _ := json.Marshal(req)
	hr, _ := http.NewRequestWithContext(ctx, "POST", r.url+"/api/v1/exec", bytes.NewReader(b))
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("X-NM-Token", r.token)
	res, err := r.hc.Do(hr)
	if err != nil {
		return &core.Response{Command: req.Command, Error: &core.Error{Code: "server_unreachable", Message: err.Error(), Hint: "is `noisemachine serve` still running? use --local to bypass it"}}
	}
	defer res.Body.Close()
	var out core.Response
	if err := json.NewDecoder(io.LimitReader(res.Body, 256<<20)).Decode(&out); err != nil {
		return &core.Response{Command: req.Command, Error: &core.Error{Code: "bad_response", Message: fmt.Sprintf("HTTP %d: %v", res.StatusCode, err)}}
	}
	return &out
}

type local struct {
	e    *core.Engine
	lock string
}

func (l *local) name() string { return "local" }
func (l *local) Close()       { os.Remove(l.lock) }
func (l *local) exec(ctx context.Context, req core.Request) *core.Response {
	return l.e.Exec(ctx, req)
}

func (g *globals) backend() (backend, error) {
	dir, err := g.projectDir()
	if err != nil {
		return nil, err
	}
	if !g.local {
		if b, err := os.ReadFile(server.LockPath(dir)); err == nil {
			var lf server.LockFile
			if json.Unmarshal(b, &lf) == nil && lf.URL != "" {
				hc := &http.Client{Timeout: 2 * time.Second}
				hr, _ := http.NewRequest("GET", lf.URL+"/api/v1/health", nil)
				if res, err := hc.Do(hr); err == nil {
					res.Body.Close()
					if res.StatusCode == 200 {
						return &remote{url: lf.URL, token: lf.Token, hc: &http.Client{Timeout: 0}}, nil
					}
				}
				// stale lock: the server is gone
			}
		}
	}
	s, p, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dir, ".nm", "cli.lock")
	os.MkdirAll(filepath.Dir(lockPath), 0o700)
	for tries := 0; ; tries++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%d", os.Getpid())
			f.Close()
			break
		}
		// stale lock?
		if b, rerr := os.ReadFile(lockPath); rerr == nil {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			if pid > 0 && !alive(pid) {
				os.Remove(lockPath)
				continue
			}
		}
		if tries > 100 {
			return nil, fmt.Errorf("another noisemachine command is using %s (lock %s)", dir, lockPath)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// reload after taking the lock, in case another process saved meanwhile
	s, p, err = store.Open(dir)
	if err != nil {
		os.Remove(lockPath)
		return nil, err
	}
	e := core.New(s, p)
	e.Devices = capture.IO{}
	return &local{e: e, lock: lockPath}, nil
}

func alive(pid int) bool {
	pr, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return pr.Signal(syscall.Signal(0)) == nil
}

// execWait runs a request; long commands run as jobs with progress on stderr
// and Ctrl-C cancels them.
func (g *globals) execWait(b backend, cmd *core.Command, req core.Request) (out *core.Response) {
	defer func() { trace(req, out) }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !cmd.Long || req.DryRun {
		return b.exec(ctx, req)
	}
	req.Async = true
	resp := b.exec(context.Background(), req)
	if !resp.OK || resp.Job == nil {
		return resp
	}
	id := resp.Job.ID
	if g.async {
		return resp
	}
	tty := isTTY(g.stderr) && !g.quiet && !g.json
	last := ""
	for {
		select {
		case <-ctx.Done():
			b.exec(context.Background(), core.Request{Command: "job.cancel", Args: map[string]any{"id": id}, Client: g.client})
			stop()
			ctx = context.Background()
		case <-time.After(100 * time.Millisecond):
		}
		st := b.exec(context.Background(), core.Request{Command: "job.status", Args: map[string]any{"id": id}, Client: g.client})
		if !st.OK {
			return st
		}
		var info core.JobInfo
		bb, _ := json.Marshal(st.Result)
		json.Unmarshal(bb, &info)
		if tty {
			line := fmt.Sprintf("\r%-12s %3.0f%% %s", info.Command, info.Progress*100, info.Message)
			if line != last {
				fmt.Fprint(g.stderr, line+"\033[K")
				last = line
			}
		}
		if info.Status != "running" {
			if tty {
				fmt.Fprint(g.stderr, "\r\033[K")
			}
			if info.Response == nil {
				return &core.Response{Command: req.Command, Error: &core.Error{Code: info.Status, Message: "job ended without a result"}}
			}
			return info.Response
		}
	}
}

// trace appends one JSON line per command to the file named by NM_TRACE, so the
// coverage report can list which commands a CLI run (such as demo B) exercised.
func trace(req core.Request, resp *core.Response) {
	path := os.Getenv("NM_TRACE")
	if path == "" || resp == nil {
		return
	}
	names := []string{req.Command}
	if req.Command == "batch" {
		var ops []struct {
			Command string `json:"command"`
		}
		switch v := req.Args["ops"].(type) {
		case string:
			json.Unmarshal([]byte(v), &ops)
		default:
			b, _ := json.Marshal(v)
			json.Unmarshal(b, &ops)
		}
		for _, o := range ops {
			names = append(names, o.Command)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	for _, n := range names {
		b, _ := json.Marshal(map[string]any{"command": n, "ok": resp.OK, "via": "cli"})
		f.Write(append(b, '\n'))
	}
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// ---------- argument parsing ----------

func cliName(c *core.Command) string { return strings.Replace(c.Name, ".", " ", 1) }

func lookup(words []string) (*core.Command, bool) {
	c, n := resolve(words)
	return c, c != nil && n > 0
}

func resolve(words []string) (*core.Command, int) {
	if len(words) == 0 {
		return nil, 0
	}
	if c, ok := core.Lookup(words[0]); ok {
		return c, 1
	}
	if len(words) > 1 {
		if c, ok := core.Lookup(words[0] + "." + words[1]); ok {
			return c, 2
		}
	}
	return nil, 0
}

func hasFlag(args []string, f string) bool {
	for _, a := range args {
		if a == f {
			return true
		}
	}
	return false
}

func kebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r + 32)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// parseCmdArgs maps --flags (camelCase or kebab-case) and positional values
// (filling required params in order) onto a command's params.
func parseCmdArgs(c *core.Command, args []string) (map[string]any, bool, error) {
	byName := map[string]core.Param{}
	for _, p := range c.Params {
		byName[p.Name] = p
		byName[kebab(p.Name)] = p
		byName[strings.ToLower(p.Name)] = p
	}
	out := map[string]any{}
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--help" || a == "-h" {
			return nil, true, nil
		}
		if a == "--args" || strings.HasPrefix(a, "--args=") {
			v := strings.TrimPrefix(a, "--args=")
			if a == "--args" {
				if i+1 >= len(args) {
					return nil, false, errors.New("--args needs a JSON object")
				}
				i++
				v = args[i]
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(v), &m); err != nil {
				return nil, false, fmt.Errorf("--args is not a JSON object: %v", err)
			}
			for k, x := range m {
				out[k] = x
			}
			continue
		}
		if !strings.HasPrefix(a, "--") {
			positional = append(positional, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		neg := false
		p, ok := byName[name]
		if !ok && strings.HasPrefix(name, "no-") {
			p, ok = byName[name[3:]]
			neg = ok && p.Type == "bool"
			if !neg {
				ok = false
			}
		}
		if !ok {
			return nil, false, fmt.Errorf("unknown flag --%s for %s", name, cliName(c))
		}
		if p.Type == "bool" && !hasVal {
			if i+1 < len(args) && (args[i+1] == "true" || args[i+1] == "false") {
				i++
				val = args[i]
			} else {
				val = "true"
			}
			if neg {
				val = "false"
			}
			out[p.Name] = val
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, false, fmt.Errorf("--%s needs a value", name)
			}
			i++
			val = args[i]
		}
		out[p.Name] = fixValue(p, val)
	}
	// positional values fill required params (then the rest) in order
	if len(positional) > 0 {
		var order []core.Param
		for _, p := range c.Params {
			if p.Required {
				order = append(order, p)
			}
		}
		for _, p := range c.Params {
			if !p.Required {
				order = append(order, p)
			}
		}
		j := 0
		for _, v := range positional {
			for j < len(order) {
				if _, set := out[order[j].Name]; !set {
					break
				}
				j++
			}
			if j >= len(order) {
				return nil, false, fmt.Errorf("unexpected argument %q", v)
			}
			out[order[j].Name] = fixValue(order[j], v)
			j++
		}
	}
	return out, false, nil
}

func fixValue(p core.Param, v string) any {
	switch p.Type {
	case "path":
		if v != "" && !filepath.IsAbs(v) {
			if abs, err := filepath.Abs(v); err == nil {
				return abs
			}
		}
	case "json":
		if strings.HasPrefix(v, "@") {
			if b, err := os.ReadFile(v[1:]); err == nil {
				return string(b)
			}
		}
	}
	return v
}

// ---------- output ----------

func (g *globals) printJSON(v any) int {
	enc := json.NewEncoder(g.stdout)
	enc.SetIndent("", "  ")
	enc.Encode(v)
	return ExitOK
}

func (g *globals) output(cmd *core.Command, resp *core.Response) int {
	code := ExitOK
	if !resp.OK {
		code = ExitFail
		if resp.Error != nil {
			switch resp.Error.Code {
			case "conflict":
				code = ExitConflict
			case "not_found", "unknown_command":
				code = ExitNotFound
			case "invalid", "usage", "invalid_path", "unsupported":
				code = ExitUsage
			}
		}
	}
	if g.json {
		g.printJSON(resp)
		return code
	}
	for _, w := range resp.Warnings {
		fmt.Fprintln(g.stderr, "warning:", w)
	}
	if !resp.OK {
		e := resp.Error
		if e == nil {
			e = &core.Error{Code: "failed", Message: "command failed"}
		}
		fmt.Fprintf(g.stderr, "error [%s]: %s\n", e.Code, e.Message)
		if e.Param != "" {
			fmt.Fprintf(g.stderr, "param: --%s\n", kebab(e.Param))
		}
		if e.Hint != "" {
			fmt.Fprintf(g.stderr, "hint: %s\n", e.Hint)
		}
		return code
	}
	if g.quiet {
		return code
	}
	head := fmt.Sprintf("ok %s (revision %d)", cmd.Name, resp.Revision)
	if resp.DryRun {
		head = fmt.Sprintf("dry run %s: nothing was changed (revision %d)", cmd.Name, resp.Revision)
	}
	fmt.Fprintln(g.stdout, head)
	if resp.DryRun || (cmd.Mutates && len(resp.Diff) > 0 && len(resp.Diff) <= 12) {
		for _, d := range resp.Diff {
			fmt.Fprintf(g.stdout, "  %s %s\n", d.Op, d.Path)
		}
		if len(resp.Diff) == 0 {
			fmt.Fprintln(g.stdout, "  (no changes)")
		}
	} else if cmd.Mutates && len(resp.Diff) > 12 {
		fmt.Fprintf(g.stdout, "  %d changes\n", len(resp.Diff))
	}
	if resp.Result != nil {
		printValue(g.stdout, resp.Result, "", 0)
	}
	return code
}

func printValue(w io.Writer, v any, indent string, depth int) {
	bb, _ := json.Marshal(v)
	var gv any
	json.Unmarshal(bb, &gv)
	printGeneric(w, gv, indent, depth)
}

func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "null", true
	case string:
		if strings.ContainsAny(x, "\n:") || x == "" {
			return strconv.Quote(x), true
		}
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

func printGeneric(w io.Writer, v any, indent string, depth int) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := x[k]
			if s, ok := scalar(val); ok {
				fmt.Fprintf(w, "%s%s: %s\n", indent, k, s)
				continue
			}
			if arr, ok := val.([]any); ok && len(arr) == 0 {
				fmt.Fprintf(w, "%s%s: []\n", indent, k)
				continue
			}
			if m, ok := val.(map[string]any); ok && len(m) == 0 {
				fmt.Fprintf(w, "%s%s: {}\n", indent, k)
				continue
			}
			if arr, ok := val.([]any); ok && allScalar(arr) {
				fmt.Fprintf(w, "%s%s: [%s]\n", indent, k, joinScalars(arr, 16))
				continue
			}
			fmt.Fprintf(w, "%s%s:\n", indent, k)
			if depth > 6 {
				fmt.Fprintf(w, "%s  ...\n", indent)
				continue
			}
			printGeneric(w, val, indent+"  ", depth+1)
		}
	case []any:
		if allScalar(x) {
			fmt.Fprintf(w, "%s[%s]\n", indent, joinScalars(x, 32))
			return
		}
		for i, it := range x {
			if i >= 40 {
				fmt.Fprintf(w, "%s... (%d more)\n", indent, len(x)-i)
				break
			}
			if s, ok := scalar(it); ok {
				fmt.Fprintf(w, "%s- %s\n", indent, s)
				continue
			}
			if m, ok := it.(map[string]any); ok && compactMap(m) {
				fmt.Fprintf(w, "%s- %s\n", indent, inlineMap(m))
				continue
			}
			fmt.Fprintf(w, "%s-\n", indent)
			printGeneric(w, it, indent+"  ", depth+1)
		}
	default:
		s, _ := scalar(x)
		fmt.Fprintf(w, "%s%s\n", indent, s)
	}
}

func allScalar(a []any) bool {
	for _, v := range a {
		if _, ok := scalar(v); !ok {
			return false
		}
	}
	return true
}

func joinScalars(a []any, max int) string {
	var parts []string
	for i, v := range a {
		if i >= max {
			parts = append(parts, fmt.Sprintf("... %d more", len(a)-i))
			break
		}
		s, _ := scalar(v)
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func compactMap(m map[string]any) bool {
	if len(m) > 8 {
		return false
	}
	for _, v := range m {
		if _, ok := scalar(v); !ok {
			return false
		}
	}
	return true
}

func inlineMap(m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		s, _ := scalar(m[k])
		parts = append(parts, k+"="+s)
	}
	return strings.Join(parts, " ")
}

// ---------- help ----------

func usage(w io.Writer) {
	fmt.Fprint(w, `noisemachine — offline music workstation (web UI + CLI on one command layer)

usage:
  noisemachine desktop [-C DIR]                open Projects or a song in an app window
  noisemachine doctor [--json]                 report local audio environment
  noisemachine install                         install a per-user menu entry and icon
  noisemachine projects [list|create NAME|root DIR|add DIR|open DIR|inspect DIR|rename DIR NAME]
  noisemachine init DIR [--name NAME]          create a project folder
  noisemachine serve [-C DIR] [--addr 127.0.0.1:7788] [--no-open]
                                               start the web UI for a project
  noisemachine <group> <action> [--param value ...]
                                               run any command (see capabilities)
  noisemachine capabilities [--json]           list every command
  noisemachine schema <command>                JSON Schema for a command
  noisemachine help <command>                  parameters and an example

shortcuts:
  record --stdin [--format wav|s16le|f32le] [--rate 48000] [--channels 1] [--transcribe [--align-start]]
  record --device default --seconds 8          capture from a local device
  transcribe ASSET   preview   play   stop   export --name NAME   state   info   devices
  undo   redo

global flags (before the command):
  -C, --project DIR   project folder (default: walk up from the current folder,
                      or $NOISEMACHINE_PROJECT)
  --json              machine-readable output (the full response object)
  --dry-run           validate and show the diff without changing anything
  --expect-revision N refuse to apply if the project changed since revision N
  --local             do not route through a running server
  --async             start long commands and print the job id instead of waiting
  -q, --quiet         print nothing on success

values: beats accept 5:1 (bar 5, beat 1); pitches accept C4 or 60; lists are
comma-separated; JSON params accept @file.json. Exit codes: 0 ok, 1 failed,
2 usage/invalid, 3 revision conflict, 4 not found.
`)
}

func printCommands(w io.Writer) {
	groups := map[string][]*core.Command{}
	var names []string
	for _, c := range core.Commands() {
		if _, ok := groups[c.Group]; !ok {
			names = append(names, c.Group)
		}
		groups[c.Group] = append(groups[c.Group], c)
	}
	sort.Strings(names)
	for _, gname := range names {
		fmt.Fprintf(w, "%s\n", gname)
		for _, c := range groups[gname] {
			m := ""
			if c.Mutates {
				m = " *"
			}
			fmt.Fprintf(w, "  %-28s %s%s\n", cliName(c), c.Summary, m)
		}
	}
	fmt.Fprintln(w, "\n* changes the project (undoable). Run `noisemachine help <group> <action>` for parameters.")
}

func (g *globals) help(name string) int {
	c, ok := lookup(strings.Fields(name))
	if !ok {
		fmt.Fprintf(g.stderr, "error [unknown_command]: no command %q\n", name)
		return ExitNotFound
	}
	if g.json {
		return g.printJSON(core.JSONSchema(c))
	}
	w := g.stdout
	fmt.Fprintf(w, "noisemachine %s — %s\n", cliName(c), c.Summary)
	if c.Help != "" {
		fmt.Fprintf(w, "\n%s\n", c.Help)
	}
	if len(c.Params) > 0 {
		fmt.Fprintln(w, "\nparameters:")
		for _, p := range c.Params {
			t := p.Type
			if p.Type == "enum" {
				t = strings.Join(p.Enum, "|")
			}
			extra := ""
			if p.Required {
				extra += " (required)"
			}
			if p.Default != nil {
				extra += fmt.Sprintf(" [default %v]", p.Default)
			}
			if p.Min != nil && p.Max != nil && (p.Type == "number" || p.Type == "int") {
				extra += fmt.Sprintf(" [%g..%g]", *p.Min, *p.Max)
			}
			fmt.Fprintf(w, "  --%-18s %-10s %s%s\n", kebab(p.Name), t, p.Desc, extra)
		}
	}
	flags := []string{}
	if c.Mutates {
		flags = append(flags, "changes the project; supports --dry-run, --expect-revision and undo")
	}
	if c.Long {
		flags = append(flags, "long-running: shows progress, Ctrl-C cancels, --async returns a job id")
	}
	if len(flags) > 0 {
		fmt.Fprintf(w, "\n%s\n", strings.Join(flags, "; "))
	}
	if c.Returns != "" {
		fmt.Fprintf(w, "returns: %s\n", c.Returns)
	}
	if c.Example != "" {
		fmt.Fprintf(w, "example: %s\n", c.Example)
	}
	if len(c.UI) > 0 {
		fmt.Fprintf(w, "UI controls: %s\n", strings.Join(c.UI, ", "))
	}
	return ExitOK
}

// ---------- init / serve / stdin recording ----------

func (g *globals) cmdInit(args []string) int {
	dir, name := "", ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--name" && i+1 < len(args):
			i++
			name = args[i]
		case strings.HasPrefix(args[i], "--name="):
			name = strings.TrimPrefix(args[i], "--name=")
		case !strings.HasPrefix(args[i], "-") && dir == "":
			dir = args[i]
		default:
			fmt.Fprintf(g.stderr, "error [usage]: unexpected %q\nusage: noisemachine init DIR [--name NAME]\n", args[i])
			return ExitUsage
		}
	}
	if dir == "" {
		dir = g.project
	}
	if dir == "" {
		fmt.Fprintln(g.stderr, "usage: noisemachine init DIR [--name NAME]")
		return ExitUsage
	}
	if name == "" {
		abs, _ := filepath.Abs(dir)
		name = filepath.Base(abs)
	}
	s, p, err := store.Create(dir, name)
	if err != nil {
		fmt.Fprintln(g.stderr, "error [init]:", err)
		return ExitFail
	}
	if g.json {
		return g.printJSON(map[string]any{"ok": true, "dir": s.Dir, "name": p.Name, "revision": p.Revision})
	}
	fmt.Fprintf(g.stdout, "created project %q in %s\nnext: noisemachine serve -C %s   (or run commands with -C %s)\n", p.Name, s.Dir, dir, dir)
	return ExitOK
}

func (g *globals) cmdServe(args []string) int {
	launcher := false
	addr := "127.0.0.1:7788"
	explicitAddr := false
	allowRemote, open := false, true
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--addr" && i+1 < len(args):
			explicitAddr = true
			i++
			addr = args[i]
		case strings.HasPrefix(a, "--addr="):
			explicitAddr = true
			addr = strings.TrimPrefix(a, "--addr=")
		case a == "--allow-remote":
			allowRemote = true
		case a == "--projects":
			launcher = true
		case a == "--no-open":
			open = false
		case (a == "-C" || a == "--project") && i+1 < len(args):
			i++
			g.project = args[i]
		case a == "--open":
			open = true
		case !strings.HasPrefix(a, "-") && g.project == "":
			g.project = a
		default:
			fmt.Fprintf(g.stderr, "error [usage]: unexpected %q\n", a)
			return ExitUsage
		}
	}
	if g.desktop && (allowRemote || !open) {
		return ExitUsage
	}
	dir, err := g.projectDir()
	if launcher || (err != nil && g.project == "") {
		if allowRemote {
			fmt.Fprintln(g.stderr, "Projects is loopback only")
			return ExitUsage
		}
		return g.launchProjects(addr, explicitAddr, open)
	}
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitUsage
	}
	if b, err := os.ReadFile(server.LockPath(dir)); err == nil {
		var lf server.LockFile
		if json.Unmarshal(b, &lf) == nil && lf.PID > 0 && alive(lf.PID) && lf.PID != os.Getpid() {
			fmt.Fprintf(g.stderr, "error: a server for this project is already running at %s (pid %d)\n", lf.URL, lf.PID)
			return ExitFail
		}
	}
	s, p, err := store.Open(dir)
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitFail
	}
	e := core.New(s, p)
	e.Devices = capture.IO{}
	sv, err := server.New(e, s, server.Options{Addr: addr, AllowRemote: allowRemote, Static: g.staticFS})
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitUsage
	}
	if err := sv.Start(); err != nil {
		// port busy: fall back to any free loopback port
		if strings.Contains(err.Error(), "address already in use") && !explicitAddr {
			sv, _ = server.New(e, s, server.Options{Addr: "127.0.0.1:0", Static: g.staticFS})
			err = sv.Start()
		}
		if err != nil {
			fmt.Fprintln(g.stderr, "error:", err)
			return ExitFail
		}
	}
	link := sv.URL + "/"
	fmt.Fprintf(g.stdout, "Noise Machine %s serving %q\n  open: %s\n  project: %s\n  CLI commands in this folder now go through this server. Ctrl-C stops it.\n", core.Version, p.Name, link, dir)
	if allowRemote {
		fmt.Fprintf(g.stdout, "  remote access is ON; clients need the token in %s\n", server.LockPath(dir))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := g.waitUI(ctx, link, open)
	fmt.Fprintln(g.stdout, "stopping")
	sv.Close()
	return code
}

// cmdRecordStdin reads WAV or raw PCM from stdin, stores it as a take and
// places it (optionally transcribing it) in one atomic batch.
func (g *globals) cmdRecordStdin(args []string) int {
	format, rate, channels := "auto", 48000, 1
	var maxSec float64
	rest := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		get := func() string {
			if _, v, ok := strings.Cut(a, "="); ok {
				return v
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case a == "--stdin":
		case a == "--format" || strings.HasPrefix(a, "--format="):
			format = get()
		case a == "--rate" || strings.HasPrefix(a, "--rate="):
			rate, _ = strconv.Atoi(get())
		case a == "--channels" || strings.HasPrefix(a, "--channels="):
			channels, _ = strconv.Atoi(get())
		case a == "--seconds" || strings.HasPrefix(a, "--seconds="):
			maxSec, _ = strconv.ParseFloat(get(), 64)
		default:
			rest = append(rest, a)
		}
	}
	addTake, _ := core.Lookup("record.add-take")
	// remaining flags belong to record.add-take, plus --transcribe and --name
	transcribe, alignStart := false, false
	name := "stdin take"
	var takeArgs []string
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--transcribe":
			transcribe = true
		case rest[i] == "--align-start":
			alignStart = true
		case rest[i] == "--name" && i+1 < len(rest):
			i++
			name = rest[i]
		default:
			takeArgs = append(takeArgs, rest[i])
		}
	}
	targs, _, err := parseCmdArgs(addTake, append([]string{"--asset", "$0.asset.id"}, takeArgs...))
	if err != nil {
		fmt.Fprintf(g.stderr, "error [usage]: %v\n", err)
		return ExitUsage
	}
	lim := audio.DefaultLimits
	var data []byte
	r := bufio.NewReaderSize(g.stdin, 1<<16)
	head, _ := r.Peek(4)
	isWAV := string(head) == "RIFF"
	if format == "auto" {
		if isWAV {
			format = "wav"
		} else {
			format = "s16le"
		}
	}
	maxBytes := int64(store.MaxImportBytes)
	if maxSec > 0 && format != "wav" {
		bps := 2
		if format == "f32le" {
			bps = 4
		}
		maxBytes = int64(maxSec * float64(rate*channels*bps))
	}
	data, err = io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		fmt.Fprintln(g.stderr, "error [io]:", err)
		return ExitFail
	}
	if int64(len(data)) > maxBytes {
		if maxSec > 0 {
			data = data[:maxBytes]
		} else {
			fmt.Fprintf(g.stderr, "error [too_large]: stdin is larger than %d bytes\n", maxBytes)
			return ExitFail
		}
	}
	var wav []byte
	if format == "wav" {
		wav = data
	} else {
		buf, err := audio.DecodePCM(bytes.NewReader(data), format, rate, channels, lim)
		if err != nil {
			fmt.Fprintf(g.stderr, "error [invalid_audio]: %v\nhint: give --format s16le|f32le --rate N --channels N for raw PCM\n", err)
			return ExitUsage
		}
		var bb bytes.Buffer
		if _, err := audio.EncodeWAV(&bb, buf, audio.EncodeOptions{BitDepth: 32}); err != nil {
			fmt.Fprintln(g.stderr, "error:", err)
			return ExitFail
		}
		wav = bb.Bytes()
	}
	if len(wav) < 44 {
		fmt.Fprintln(g.stderr, "error [empty]: no audio arrived on stdin")
		return ExitFail
	}
	dir, err := g.projectDir()
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitUsage
	}
	up := filepath.Join(dir, ".nm", "uploads")
	os.MkdirAll(up, 0o700)
	rb := make([]byte, 8)
	rand.Read(rb)
	tmpName := "stdin-" + hex.EncodeToString(rb) + ".wav"
	tmp := filepath.Join(up, tmpName)
	if err := os.WriteFile(tmp, wav, 0o600); err != nil {
		fmt.Fprintln(g.stderr, "error [unwritable]:", err)
		return ExitFail
	}
	defer os.Remove(tmp)
	ops := []map[string]any{
		{"command": "asset.import", "args": map[string]any{"path": ".nm/uploads/" + tmpName, "name": name, "origin": "recorded", "license": "own recording"}},
		{"command": "record.add-take", "args": targs},
	}
	if transcribe {
		ta := map[string]any{"asset": "$0.asset.id"}
		if v, ok := targs["start"]; ok {
			ta["start"] = v
		}
		if alignStart {
			ta["alignStart"] = true
			ta["alignClip"] = "$1.clip.id"
		}
		ops = append(ops, map[string]any{"command": "transcribe.run", "args": ta})
	}
	opsJSON, _ := json.Marshal(ops)
	b, err := g.backend()
	if err != nil {
		fmt.Fprintln(g.stderr, "error:", err)
		return ExitFail
	}
	defer b.Close()
	bc, _ := core.Lookup("batch")
	resp := g.execWait(b, bc, core.Request{Command: "batch", Args: map[string]any{"ops": string(opsJSON), "label": "Record " + name}, ExpectRevision: g.expect, DryRun: g.dryRun, Client: g.client})
	return g.output(bc, resp)
}

func openBrowser(url string) {
	for _, c := range [][]string{{"xdg-open", url}, {"open", url}} {
		if p, err := lookPath(c[0]); err == nil {
			startDetached(p, c[1:]...)
			return
		}
	}
}
