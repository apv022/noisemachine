// Package core is the shared, versioned command/query layer. The web UI, the
// CLI and external agents all call Engine.Exec with the same command names,
// arguments, validation and state transitions.
package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/apv022/noisemachine/internal/audio"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/store"
)

// APIVersion is the command protocol version.
const APIVersion = "1"

// Error is a structured, actionable error.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Param   string `json:"param,omitempty"`
	Status  int    `json:"-"`
}

func (e *Error) Error() string {
	s := e.Message
	if e.Param != "" {
		s = e.Param + ": " + s
	}
	if e.Hint != "" {
		s += " (" + e.Hint + ")"
	}
	return s
}

// Errf builds an error with a code.
func Errf(code, format string, a ...any) *Error {
	st := 400
	switch code {
	case "not_found":
		st = 404
	case "conflict":
		st = 409
	case "internal", "io":
		st = 500
	case "cancelled":
		st = 499
	}
	return &Error{Code: code, Message: fmt.Sprintf(format, a...), Status: st}
}

// WithHint adds a hint.
func (e *Error) WithHint(h string) *Error { e.Hint = h; return e }

// WithParam names the offending parameter.
func (e *Error) WithParam(p string) *Error { e.Param = p; return e }

// AsError converts any error to *Error.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.Canceled) {
		return Errf("cancelled", "cancelled")
	}
	return &Error{Code: "invalid", Message: err.Error(), Status: 400}
}

// Request is one command invocation.
type Request struct {
	Command        string         `json:"command"`
	Args           map[string]any `json:"args,omitempty"`
	ExpectRevision *int64         `json:"expectRevision,omitempty"`
	DryRun         bool           `json:"dryRun,omitempty"`
	Client         string         `json:"client,omitempty"` // "ui", "cli", "agent"...
	Async          bool           `json:"async,omitempty"`  // long commands: return a job id immediately
}

// Response is the result of a command.
type Response struct {
	OK       bool        `json:"ok"`
	Command  string      `json:"command"`
	Revision int64       `json:"revision"`
	Result   any         `json:"result,omitempty"`
	Diff     []Change    `json:"diff,omitempty"`
	DryRun   bool        `json:"dryRun,omitempty"`
	Job      *JobInfo    `json:"job,omitempty"`
	Error    *Error      `json:"error,omitempty"`
	Warnings []string    `json:"warnings,omitempty"`
	Undo     *UndoStatus `json:"undo,omitempty"`
}

// UndoStatus summarises the history after a command.
type UndoStatus struct {
	CanUndo   bool   `json:"canUndo"`
	CanRedo   bool   `json:"canRedo"`
	UndoLabel string `json:"undoLabel,omitempty"`
	RedoLabel string `json:"redoLabel,omitempty"`
}

// Ctx is passed to command handlers.
type Ctx struct {
	context.Context
	E        *Engine
	P        *model.Project // working copy (mutations apply here)
	Args     Args
	Job      *Job // non-nil for long commands
	Warnings []string
	label    string
	batchRes []any
}

// Warn records a warning for the response.
func (c *Ctx) Warn(format string, a ...any) {
	c.Warnings = append(c.Warnings, fmt.Sprintf(format, a...))
}

// Progress reports job progress (0..1).
func (c *Ctx) Progress(f float64, msg string) {
	if c.Job != nil {
		c.Job.setProgress(f, msg)
	}
}

// Label overrides the undo label.
func (c *Ctx) Label(s string) { c.label = s }

// Store returns the project store.
func (c *Ctx) Store() *store.Store { return c.E.Store }

// Command describes one operation.
type Command struct {
	Name     string                    `json:"name"`
	Group    string                    `json:"group"`
	Summary  string                    `json:"summary"`
	Help     string                    `json:"help,omitempty"`
	Mutates  bool                      `json:"mutates"`
	Long     bool                      `json:"long,omitempty"` // runs as a cancellable job with progress
	Params   []Param                   `json:"params"`
	Returns  string                    `json:"returns,omitempty"`
	Example  string                    `json:"example,omitempty"`
	UI       []string                  `json:"ui,omitempty"` // UI controls that invoke it (coverage matrix)
	NoUndo   bool                      `json:"noUndo,omitempty"`
	Run      func(c *Ctx) (any, error) `json:"-"`
	Validate func(c *Ctx) error        `json:"-"`
}

// Param describes a command argument.
type Param struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // string,int,number,bool,enum,id,ids,json,beats,path,pitch
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Desc     string   `json:"desc"`
}

// Engine owns the live project and executes commands.
type Engine struct {
	Store    *store.Store
	mu       sync.Mutex
	p        *model.Project
	hist     *store.History
	jobs     *Jobs
	subs     map[int]chan Event
	subSeq   int
	subMu    sync.Mutex
	Playback PlaybackHub
	Devices  DeviceIO
}

// Event is broadcast to subscribers after state changes.
type Event struct {
	Type     string `json:"type"` // "state", "job", "playback"
	Revision int64  `json:"revision"`
	Command  string `json:"command,omitempty"`
	Client   string `json:"client,omitempty"`
	Data     any    `json:"data,omitempty"`
}

// New opens an engine on a store and project.
func New(s *store.Store, p *model.Project) *Engine {
	e := &Engine{Store: s, p: p, hist: s.LoadHistory(), subs: map[int]chan Event{}}
	e.jobs = newJobs(e)
	return e
}

// Project returns a deep copy of the current project.
func (e *Engine) Project() *model.Project {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.p.Clone()
}

// Revision returns the current revision.
func (e *Engine) Revision() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.p.Revision
}

// Subscribe registers an event listener.
func (e *Engine) Subscribe() (int, <-chan Event) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	e.subSeq++
	ch := make(chan Event, 64)
	e.subs[e.subSeq] = ch
	return e.subSeq, ch
}

// Unsubscribe removes a listener.
func (e *Engine) Unsubscribe(id int) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	if ch, ok := e.subs[id]; ok {
		close(ch)
		delete(e.subs, id)
	}
}

// Emit broadcasts an event (dropping it for slow listeners).
func (e *Engine) Emit(ev Event) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	for _, ch := range e.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (e *Engine) undoStatus() *UndoStatus {
	u := &UndoStatus{CanUndo: len(e.hist.Undo) > 0, CanRedo: len(e.hist.Redo) > 0}
	if u.CanUndo {
		u.UndoLabel = e.hist.Undo[len(e.hist.Undo)-1].Label
	}
	if u.CanRedo {
		u.RedoLabel = e.hist.Redo[len(e.hist.Redo)-1].Label
	}
	return u
}

// Exec runs one request.
func (e *Engine) Exec(ctx context.Context, req Request) *Response {
	resp := &Response{Command: req.Command}
	fail := func(err error) *Response {
		resp.OK = false
		resp.Error = AsError(err)
		resp.Revision = e.Revision()
		return resp
	}
	cmd, ok := Lookup(req.Command)
	if !ok {
		return fail(Errf("unknown_command", "no command named %q", req.Command).
			WithHint("list commands with `noisemachine capabilities` or GET /api/v1/capabilities"))
	}
	args, err := ParseArgs(cmd, req.Args)
	if err != nil {
		return fail(err)
	}
	if cmd.Name == "undo" || cmd.Name == "redo" {
		if req.DryRun {
			return fail(Errf("invalid", "%s has no dry-run; use history.list to see what it would change", cmd.Name))
		}
		return e.Undo(req.ExpectRevision, cmd.Name == "redo")
	}
	if cmd.Long && req.Async && !req.DryRun {
		j := e.jobs.start(cmd, args, req)
		resp.OK = true
		resp.Job = j.Info()
		resp.Revision = e.Revision()
		return resp
	}
	return e.run(ctx, cmd, args, req, nil)
}

func (e *Engine) run(ctx context.Context, cmd *Command, args Args, req Request, job *Job) *Response {
	resp := &Response{Command: req.Command}
	if !cmd.Mutates {
		// queries and long read-only jobs work on a snapshot
		c := &Ctx{Context: ctx, E: e, P: e.Project(), Args: args, Job: job}
		res, err := cmd.Run(c)
		resp.Revision = c.P.Revision
		resp.Warnings = c.Warnings
		if err != nil {
			resp.Error = AsError(err)
			return resp
		}
		resp.OK = true
		resp.Result = res
		return resp
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	resp.Revision = e.p.Revision
	if req.ExpectRevision != nil && *req.ExpectRevision != e.p.Revision {
		resp.Error = Errf("conflict", "project is at revision %d, but the request expected %d", e.p.Revision, *req.ExpectRevision).
			WithHint("reload the state and retry; someone else changed the project")
		return resp
	}
	before := e.p
	work := before.Clone()
	c := &Ctx{Context: ctx, E: e, P: work, Args: args, Job: job}
	res, err := cmd.Run(c)
	resp.Warnings = c.Warnings
	if err != nil {
		resp.Error = AsError(err)
		return resp
	}
	work.Normalize()
	if err := work.Validate(); err != nil {
		resp.Error = Errf("invalid_state", "%v", err).WithHint("the command would leave the project invalid; nothing was changed")
		return resp
	}
	resp.Result = res
	resp.Diff = Diff(before, work)
	if req.DryRun {
		resp.OK = true
		resp.DryRun = true
		resp.Undo = e.undoStatus()
		return resp
	}
	if len(resp.Diff) == 0 {
		resp.OK = true
		resp.Undo = e.undoStatus()
		return resp
	}
	work.Revision = before.Revision + 1
	if !cmd.NoUndo {
		snap, err := e.Store.Snapshot(e.hist, before)
		if err != nil {
			resp.Error = Errf("io", "could not write undo snapshot: %v", err)
			return resp
		}
		label := c.label
		if label == "" {
			label = cmd.Summary
		}
		e.hist.Undo = append(e.hist.Undo, store.HistEntry{File: snap, Label: label, Revision: before.Revision})
		e.hist.Redo = nil
	}
	if err := e.Store.Save(work); err != nil {
		resp.Error = Errf("io", "could not save the project: %v", err).WithHint("check that the project folder is writable; nothing was changed")
		if !cmd.NoUndo {
			e.hist.Undo = e.hist.Undo[:len(e.hist.Undo)-1]
		}
		return resp
	}
	e.Store.SaveHistory(e.hist)
	e.p = work
	resp.OK = true
	resp.Revision = work.Revision
	// diff paths refer to revision change too
	resp.Undo = e.undoStatus()
	go e.Emit(Event{Type: "state", Revision: work.Revision, Command: cmd.Name, Client: req.Client})
	return resp
}

// Undo restores the previous snapshot.
func (e *Engine) Undo(expect *int64, redo bool) *Response {
	e.mu.Lock()
	defer e.mu.Unlock()
	name := "undo"
	if redo {
		name = "redo"
	}
	resp := &Response{Command: name, Revision: e.p.Revision}
	if expect != nil && *expect != e.p.Revision {
		resp.Error = Errf("conflict", "project is at revision %d, but the request expected %d", e.p.Revision, *expect)
		return resp
	}
	from, to := &e.hist.Undo, &e.hist.Redo
	if redo {
		from, to = &e.hist.Redo, &e.hist.Undo
	}
	if len(*from) == 0 {
		resp.Error = Errf("nothing_to_"+name, "there is nothing to %s", name)
		return resp
	}
	ent := (*from)[len(*from)-1]
	restored, err := e.Store.LoadSnapshot(ent.File)
	if err != nil {
		resp.Error = Errf("io", "history snapshot unreadable: %v", err)
		return resp
	}
	cur := e.p
	snap, err := e.Store.Snapshot(e.hist, cur)
	if err != nil {
		resp.Error = Errf("io", "%v", err)
		return resp
	}
	restored.Revision = cur.Revision + 1
	if err := e.Store.Save(restored); err != nil {
		resp.Error = Errf("io", "could not save: %v", err)
		return resp
	}
	*from = (*from)[:len(*from)-1]
	*to = append(*to, store.HistEntry{File: snap, Label: ent.Label, Revision: cur.Revision})
	e.Store.SaveHistory(e.hist)
	resp.Diff = Diff(cur, restored)
	e.p = restored
	resp.OK = true
	resp.Revision = restored.Revision
	resp.Result = map[string]any{"label": ent.Label}
	resp.Undo = e.undoStatus()
	go e.Emit(Event{Type: "state", Revision: restored.Revision, Command: name})
	return resp
}

// HistoryList reports the undo stack.
func (e *Engine) HistoryList() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	lab := func(hs []store.HistEntry) []string {
		out := []string{}
		for i := len(hs) - 1; i >= 0; i-- {
			out = append(out, hs[i].Label)
		}
		return out
	}
	return map[string]any{"undo": lab(e.hist.Undo), "redo": lab(e.hist.Redo)}
}

// Reload replaces the in-memory project (e.g. after an external edit).
func (e *Engine) Reload(p *model.Project) {
	e.mu.Lock()
	e.p = p
	e.mu.Unlock()
}

// Jobs exposes the job table.
func (e *Engine) Jobs() *Jobs { return e.jobs }

// ---------- batches ----------

// BatchOp is one step of an atomic batch.
type BatchOp struct {
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

// resolveRefs replaces "$N.path" strings with fields of earlier results.
func resolveRefs(v any, results []any) (any, error) {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "$") && len(x) > 1 && x[1] >= '0' && x[1] <= '9' {
			parts := strings.SplitN(x[1:], ".", 2)
			i, err := strconv.Atoi(parts[0])
			if err != nil || i < 0 || i >= len(results) {
				return nil, Errf("invalid", "batch reference %q points at no earlier step", x)
			}
			cur := toGeneric(results[i])
			if len(parts) == 2 {
				for _, f := range strings.Split(parts[1], ".") {
					m, ok := cur.(map[string]any)
					if !ok {
						return nil, Errf("invalid", "batch reference %q: step %d has no field %q", x, i, f)
					}
					cur, ok = m[f]
					if !ok {
						return nil, Errf("invalid", "batch reference %q: step %d has no field %q", x, i, f)
					}
				}
			}
			return cur, nil
		}
		return x, nil
	case map[string]any:
		out := map[string]any{}
		for k, vv := range x {
			r, err := resolveRefs(vv, results)
			if err != nil {
				return nil, err
			}
			out[k] = r
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			r, err := resolveRefs(vv, results)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	}
	return v, nil
}

func toGeneric(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	json.Unmarshal(b, &out)
	return out
}

func runBatch(c *Ctx) (any, error) {
	var ops []BatchOp
	if err := c.Args.Decode("ops", &ops); err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, Errf("invalid", "batch has no ops").WithParam("ops")
	}
	if len(ops) > 2000 {
		return nil, Errf("invalid", "batch has %d ops; the limit is 2000", len(ops)).WithParam("ops")
	}
	var results []any
	var labels []string
	for i, op := range ops {
		cmd, ok := Lookup(op.Command)
		if !ok || !cmd.Mutates || op.Command == "batch" || op.Command == "record.capture" || op.Command == "undo" || op.Command == "redo" {
			return nil, Errf("invalid", "step %d: %q cannot run inside a batch (only immediate state changes can)", i, op.Command)
		}
		ra, err := resolveRefs(op.Args, results)
		if err != nil {
			return nil, err
		}
		m, _ := ra.(map[string]any)
		args, err := ParseArgs(cmd, m)
		if err != nil {
			e := AsError(err)
			e.Message = fmt.Sprintf("step %d (%s): %s", i, op.Command, e.Message)
			return nil, e
		}
		sub := &Ctx{Context: c.Context, E: c.E, P: c.P, Args: args}
		res, err := cmd.Run(sub)
		if err != nil {
			e := AsError(err)
			e.Message = fmt.Sprintf("step %d (%s): %s", i, op.Command, e.Message)
			return nil, e
		}
		c.Warnings = append(c.Warnings, sub.Warnings...)
		results = append(results, res)
		labels = append(labels, op.Command)
	}
	if l := c.Args.String("label"); l != "" {
		c.Label(l)
	} else {
		c.Label(fmt.Sprintf("Batch of %d (%s)", len(ops), strings.Join(uniq(labels), ", ")))
	}
	return map[string]any{"results": results}, nil
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---------- diff ----------

// Change is one entry of a structural diff.
type Change struct {
	Path string `json:"path"`
	Op   string `json:"op"` // add, remove, change
	From any    `json:"from,omitempty"`
	To   any    `json:"to,omitempty"`
}

// Diff compares two projects structurally, keyed by stable ids where present.
// It walks the two JSON encodings lazily: a subtree whose bytes match is skipped
// without decoding, so one edit in a large song costs little.
func Diff(a, b *model.Project) []Change {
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

// ---------- jobs ----------

// JobInfo is the public view of a job.
type JobInfo struct {
	ID       string    `json:"id"`
	Command  string    `json:"command"`
	Status   string    `json:"status"` // running, done, failed, cancelled
	Progress float64   `json:"progress"`
	Message  string    `json:"message,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	Response *Response `json:"response,omitempty"`
}

// Job is a running long command.
type Job struct {
	mu     sync.Mutex
	info   JobInfo
	cancel context.CancelFunc
	done   chan struct{}
	e      *Engine
	lastEm time.Time
}

func (j *Job) setProgress(f float64, msg string) {
	j.mu.Lock()
	j.info.Progress = f
	if msg != "" {
		j.info.Message = msg
	}
	emit := time.Since(j.lastEm) > 100*time.Millisecond
	if emit {
		j.lastEm = time.Now()
	}
	info := j.info
	j.mu.Unlock()
	if emit {
		j.e.Emit(Event{Type: "job", Data: info})
	}
}

// Info returns a copy of the job's state.
func (j *Job) Info() *JobInfo {
	j.mu.Lock()
	defer j.mu.Unlock()
	i := j.info
	return &i
}

// Wait blocks until the job ends.
func (j *Job) Wait() { <-j.done }

// Jobs tracks long commands.
type Jobs struct {
	mu   sync.Mutex
	seq  int
	jobs map[string]*Job
	e    *Engine
}

func newJobs(e *Engine) *Jobs { return &Jobs{jobs: map[string]*Job{}, e: e} }

func (js *Jobs) start(cmd *Command, args Args, req Request) *Job {
	js.mu.Lock()
	js.seq++
	id := "job" + strconv.Itoa(js.seq)
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{info: JobInfo{ID: id, Command: cmd.Name, Status: "running", Started: time.Now()}, cancel: cancel, done: make(chan struct{}), e: js.e}
	js.jobs[id] = j
	// keep the table bounded
	if len(js.jobs) > 100 {
		var oldest string
		var ot time.Time
		for k, v := range js.jobs {
			inf := v.Info()
			if inf.Status != "running" && (oldest == "" || inf.Started.Before(ot)) {
				oldest, ot = k, inf.Started
			}
		}
		if oldest != "" {
			delete(js.jobs, oldest)
		}
	}
	js.mu.Unlock()
	go func() {
		resp := js.e.run(ctx, cmd, args, req, j)
		j.mu.Lock()
		j.info.Response = resp
		j.info.Finished = time.Now()
		switch {
		case resp.OK:
			j.info.Status = "done"
			j.info.Progress = 1
		case resp.Error != nil && resp.Error.Code == "cancelled":
			j.info.Status = "cancelled"
		default:
			j.info.Status = "failed"
		}
		info := j.info
		j.mu.Unlock()
		close(j.done)
		js.e.Emit(Event{Type: "job", Data: info})
	}()
	return j
}

// Get returns a job.
func (js *Jobs) Get(id string) (*Job, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	j, ok := js.jobs[id]
	return j, ok
}

// Cancel cancels a job.
func (js *Jobs) Cancel(id string) bool {
	j, ok := js.Get(id)
	if !ok {
		return false
	}
	j.cancel()
	return true
}

// List returns all jobs, newest first.
func (js *Jobs) List() []*JobInfo {
	js.mu.Lock()
	defer js.mu.Unlock()
	var out []*JobInfo
	for _, j := range js.jobs {
		i := j.Info()
		i.Response = nil
		out = append(out, i)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Started.After(out[b].Started) })
	return out
}

// Start runs a long command as a job (used by CLI local mode for progress).
func (e *Engine) Start(req Request) (*Job, *Response) {
	cmd, ok := Lookup(req.Command)
	if !ok {
		return nil, &Response{Command: req.Command, Error: Errf("unknown_command", "no command named %q", req.Command)}
	}
	args, err := ParseArgs(cmd, req.Args)
	if err != nil {
		return nil, &Response{Command: req.Command, Error: AsError(err)}
	}
	return e.jobs.start(cmd, args, req), nil
}

// PlaybackHub is implemented by the server's client registry.
type PlaybackHub interface {
	Clients() []map[string]any
	Send(client string, msg map[string]any) (int, error)
}

// DeviceIO is implemented by the capture/playback helpers.
type DeviceIO interface {
	Devices() map[string]any
	Capture(ctx context.Context, device string, seconds float64, rate, channels int, progress func(float64)) (*audio.Buffer, error)
	PlayFile(ctx context.Context, path string) (string, error)
}
