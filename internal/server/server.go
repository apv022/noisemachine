// Package server exposes the command layer over loopback HTTP for the web UI,
// the CLI (when a server is running) and external agents.
//
// Security model:
//   - binds to 127.0.0.1 by default; any other address needs AllowRemote;
//   - every API call needs the per-run token (header X-NM-Token, or ?token=
//     for EventSource and media URLs);
//   - the Host header must name the server (blocks DNS rebinding);
//   - requests carrying an Origin must be same-origin; mutations must be
//     application/json, so a cross-site form cannot reach them;
//   - uploads and file reads are bounded and confined to the project folder;
//   - there is no endpoint that runs programs or shell commands.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/live"
	"github.com/apv022/noisemachine/internal/store"
)

// Options configure the server.
type Options struct {
	Addr        string // host:port; default 127.0.0.1:0 (any free port)
	AllowRemote bool   // permit a non-loopback bind
	Token       string // default: random
	Static      fs.FS  // web UI files (index.html at the root)
	Log         io.Writer
	Projects    http.HandlerFunc // local launcher only, without a project engine
	ProjectsURL string
}

// Server is a running HTTP front end.
type Server struct {
	E        *core.Engine
	S        *store.Store
	Token    string
	URL      string
	Addr     string
	opt      Options
	srv      *http.Server
	ln       net.Listener
	hosts    map[string]bool
	clients  *hub
	live     *live.Engine
	liveDone chan struct{}
}

// LockFile is written to <project>/.nm/server.json while a server runs.
type LockFile struct {
	PID     int    `json:"pid"`
	URL     string `json:"url"`
	Token   string `json:"token"`
	Started string `json:"started"`
	Version string `json:"version"`
}

// LockPath returns the lock path for a project folder.
func LockPath(dir string) string { return filepath.Join(dir, ".nm", "server.json") }

// New prepares a server (call Start).
func New(e *core.Engine, s *store.Store, opt Options) (*Server, error) {
	if opt.Addr == "" {
		opt.Addr = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(opt.Addr)
	if err != nil {
		return nil, fmt.Errorf("bad address %q: %w", opt.Addr, err)
	}
	ip := net.ParseIP(host)
	loop := host == "localhost" || (ip != nil && ip.IsLoopback())
	if !loop && !opt.AllowRemote {
		return nil, fmt.Errorf("refusing to listen on %s: only loopback is allowed unless --allow-remote is given (every request still needs the token)", host)
	}
	if opt.Token == "" {
		b := make([]byte, 24)
		rand.Read(b)
		opt.Token = hex.EncodeToString(b)
	}
	sv := &Server{E: e, S: s, Token: opt.Token, opt: opt, clients: newHub(e)}
	if opt.Projects != nil {
		if !loop || opt.AllowRemote || e != nil || s != nil {
			return nil, errors.New("projects requires a dedicated loopback server")
		}
	} else {
		e.Playback = sv.clients
	}
	return sv, nil
}

// Start listens and serves in the background, and writes the lock file.
func (sv *Server) Start() error {
	ln, err := net.Listen("tcp", sv.opt.Addr)
	if err != nil {
		return err
	}
	sv.ln = ln
	addr := ln.Addr().(*net.TCPAddr)
	host, _, _ := net.SplitHostPort(sv.opt.Addr)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	port := strconv.Itoa(addr.Port)
	sv.Addr = net.JoinHostPort(host, port)
	sv.URL = "http://" + sv.Addr
	sv.hosts = map[string]bool{sv.Addr: true, "localhost:" + port: true, "127.0.0.1:" + port: true, "[::1]:" + port: true}
	if sv.opt.AllowRemote {
		// remote clients may use any host name; the token is the gate
		sv.hosts = nil
	}
	sv.srv = &http.Server{Handler: sv.routes(), ReadHeaderTimeout: 10 * time.Second}
	if sv.opt.Projects != nil {
		go sv.srv.Serve(ln)
		return nil
	}
	lock := LockFile{PID: os.Getpid(), URL: sv.URL, Token: sv.Token, Started: time.Now().UTC().Format(time.RFC3339), Version: core.Version}
	b, _ := json.MarshalIndent(lock, "", "  ")
	lp := LockPath(sv.S.Dir)
	os.MkdirAll(filepath.Dir(lp), 0o700)
	if err := store.WriteAtomic(lp, b); err != nil {
		ln.Close()
		return fmt.Errorf("cannot write %s: %w", lp, err)
	}
	os.Chmod(lp, 0o600)
	sv.liveDone = make(chan struct{})
	sv.live = live.New(sv.E)
	sv.E.Live = sv.live
	go sv.srv.Serve(ln)
	return nil
}

// Close stops the server and removes the lock.
func (sv *Server) Close() error {
	if sv.live != nil {
		close(sv.liveDone)
		defer sv.live.Close()
	}
	if sv.S != nil {
		os.Remove(LockPath(sv.S.Dir))
	}
	sv.clients.closeAll()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return sv.srv.Shutdown(ctx)
}

func (sv *Server) routes() http.Handler {
	mux := http.NewServeMux()
	if sv.opt.Projects != nil {
		mux.HandleFunc("/api/v1/projects", sv.api(true, sv.opt.Projects))
		mux.HandleFunc("/", sv.handleStatic)
		return mux
	}
	mux.HandleFunc("/api/v1/capabilities", sv.api(false, sv.handleCaps))
	mux.HandleFunc("/api/v1/schema/", sv.api(false, sv.handleSchema))
	mux.HandleFunc("/api/v1/exec", sv.api(true, sv.handleExec))
	mux.HandleFunc("/api/v1/events", sv.api(false, sv.handleEvents))
	mux.HandleFunc("/api/v1/live", sv.api(false, sv.handleLive))
	mux.HandleFunc("/api/v1/upload", sv.api(true, sv.handleUpload))
	mux.HandleFunc("/api/v1/file", sv.api(false, sv.handleFile))
	mux.HandleFunc("/api/v1/client", sv.api(true, sv.handleClient))
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if !sv.hostOK(r) {
			http.Error(w, "bad host", http.StatusMisdirectedRequest)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "app": "noisemachine", "version": core.Version})
	})
	mux.HandleFunc("/", sv.handleStatic)
	return mux
}

func (sv *Server) hostOK(r *http.Request) bool {
	return sv.hosts == nil || sv.hosts[r.Host]
}

func (sv *Server) originOK(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	return u.Host == r.Host && (u.Scheme == "http" || u.Scheme == "https")
}

func (sv *Server) tokenOK(r *http.Request) bool {
	t := r.Header.Get("X-NM-Token")
	if t == "" {
		t = r.URL.Query().Get("token")
	}
	return t != "" && subtle.ConstantTimeCompare([]byte(t), []byte(sv.Token)) == 1
}

func (sv *Server) api(mutating bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !sv.hostOK(r) {
			apiErr(w, 421, "bad_host", "unexpected Host header", "connect through "+sv.URL)
			return
		}
		if !sv.originOK(r) {
			apiErr(w, 403, "cross_origin", "cross-origin requests are refused", "")
			return
		}
		if !sv.tokenOK(r) {
			apiErr(w, 401, "unauthorized", "missing or wrong token", "the token is in .nm/server.json inside the project folder")
			return
		}
		if mutating {
			if r.Method != http.MethodPost {
				apiErr(w, 405, "method", "use POST", "")
				return
			}
			ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if r.URL.Path != "/api/v1/upload" && ct != "application/json" {
				apiErr(w, 415, "content_type", "requests must be application/json", "")
				return
			}
			if r.URL.Path == "/api/v1/upload" && ct != "application/octet-stream" && ct != "audio/wav" && ct != "audio/x-wav" && ct != "audio/midi" && ct != "audio/wave" {
				apiErr(w, 415, "content_type", "uploads must be application/octet-stream, audio/wav or audio/midi", "")
				return
			}
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.Encode(v)
}

func apiErr(w http.ResponseWriter, code int, c, msg, hint string) {
	writeJSON(w, code, &core.Response{OK: false, Error: &core.Error{Code: c, Message: msg, Hint: hint}})
}

func (sv *Server) caps() *core.Manifest {
	var dev any
	if sv.E.Devices != nil {
		dev = sv.E.Devices.Devices()
	}
	return core.BuildManifest(map[string]any{
		"playback": map[string]any{"clients": "browser tabs attach over /api/v1/events and play server-rendered WAVs through Web Audio once the user has clicked (browsers block sound until then)",
			"local": "render.preview --play / playback.play --target local use paplay/pw-play/aplay/afplay when an output device exists"},
		"capture": dev})
}

func (sv *Server) handleCaps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, sv.caps())
}

func (sv *Server) handleSchema(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/v1/schema/")
	c, ok := core.Lookup(name)
	if !ok {
		apiErr(w, 404, "unknown_command", "no command named "+name, "")
		return
	}
	writeJSON(w, 200, core.JSONSchema(c))
}

const maxExecBody = 32 << 20

func (sv *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var req core.Request
	dec := json.NewDecoder(io.LimitReader(r.Body, maxExecBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		apiErr(w, 400, "bad_request", "invalid request JSON: "+err.Error(), "send {\"command\":\"...\",\"args\":{...}}")
		return
	}
	if req.Client == "" {
		req.Client = "http"
	}
	resp := sv.E.Exec(r.Context(), req)
	writeJSON(w, statusFor(resp), resp)
}

func statusFor(resp *core.Response) int {
	if resp.OK {
		return 200
	}
	switch resp.Error.Code {
	case "conflict":
		return 409
	case "not_found", "unknown_command":
		return 404
	case "unwritable", "io", "render_failed", "analysis_failed", "capture_failed":
		return 500
	}
	return 400
}

// handleUpload stores a WAV or MIDI body in a temporary file inside the
// project and runs asset.import or midi.import on it through the command
// layer, so validation is identical to the CLI.
func (sv *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	limit := int64(store.MaxImportBytes)
	ext := ".wav"
	if kind == "midi" {
		limit, ext = 16<<20, ".mid"
	} else if kind == "cover" {
		limit, ext = 4<<20, ".png"
	} else if kind == "nam" {
		limit, ext = 4<<20, ".nam"
	} else if kind == "bank" {
		limit, ext = 128<<20, ".zip"
	} else if kind == "fm" {
		limit, ext = 65536, ".syx"
	} else if kind != "" && kind != "wav" {
		apiErr(w, 400, "invalid", "kind must be wav, midi, nam, bank, fm or cover", "")
		return
	}
	dir := filepath.Join(sv.S.Dir, ".nm", "uploads")
	os.MkdirAll(dir, 0o700)
	b := make([]byte, 8)
	rand.Read(b)
	name := hex.EncodeToString(b) + ext
	full := filepath.Join(dir, name)
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		apiErr(w, 500, "io", err.Error(), "")
		return
	}
	n, err := io.Copy(f, io.LimitReader(r.Body, limit+1))
	f.Close()
	defer os.Remove(full)
	if err != nil {
		apiErr(w, 400, "upload_failed", err.Error(), "")
		return
	}
	if n > limit {
		apiErr(w, 413, "too_large", fmt.Sprintf("upload is larger than %d bytes", limit), "")
		return
	}
	args := map[string]any{"path": ".nm/uploads/" + name}
	cmd := "asset.import"
	if kind == "midi" {
		cmd = "midi.import"
	} else if kind == "cover" {
		cmd = "tags.cover"
	} else if kind == "nam" {
		cmd = "file.import"
		args["name"] = q.Get("name")
	} else if kind == "bank" {
		cmd = "sampler.import"
	} else if kind == "fm" {
		cmd = "fm.import"
	} else {
		args["name"] = q.Get("name")
		if q.Get("origin") == "recorded" {
			args["origin"] = "recorded"
			args["license"] = "own recording"
		}
	}
	var exp *int64
	if s := q.Get("expectRevision"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			exp = &v
		}
	}
	resp := sv.E.Exec(r.Context(), core.Request{Command: cmd, Args: args, Client: q.Get("client"), ExpectRevision: exp})
	writeJSON(w, statusFor(resp), resp)
}

// handleFile serves project files under renders/ and assets/ (for playback
// and download). Nothing else in the folder is reachable.
func (sv *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	// Check the cleaned path, not the raw string: "renders/../secret" must not pass.
	clean := path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))[1:]
	hidden := false
	for _, seg := range strings.Split(clean, "/") {
		hidden = hidden || strings.HasPrefix(seg, ".")
	}
	if clean != p || hidden || !(strings.HasPrefix(clean, "renders/") || strings.HasPrefix(clean, "assets/")) {
		apiErr(w, 403, "forbidden", "only files under renders/ and assets/ can be fetched", "give a plain relative path such as renders/final/mix.wav")
		return
	}
	full, err := sv.S.Path(p)
	if err != nil {
		apiErr(w, 400, "invalid_path", err.Error(), "")
		return
	}
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		apiErr(w, 404, "not_found", "no such file", "")
		return
	}
	switch strings.ToLower(filepath.Ext(full)) {
	case ".wav":
		w.Header().Set("Content-Type", "audio/wav")
	case ".aiff":
		w.Header().Set("Content-Type", "audio/aiff")
	case ".flac":
		w.Header().Set("Content-Type", "audio/flac")
	case ".mp3":
		w.Header().Set("Content-Type", "audio/mpeg")
	case ".ogg", ".opus":
		w.Header().Set("Content-Type", "audio/ogg")
	case ".mid":
		w.Header().Set("Content-Type", "audio/midi")
	case ".json":
		w.Header().Set("Content-Type", "application/json")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(filepath.Base(full)))
	}
	http.ServeFile(w, r, full)
}

func (sv *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	id := r.URL.Query().Get("client")
	if id == "" || len(id) > 64 {
		b := make([]byte, 6)
		rand.Read(b)
		id = "c" + hex.EncodeToString(b)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	cl := sv.clients.add(id, r.UserAgent())
	defer sv.clients.remove(id, cl)
	subID, ch := sv.E.Subscribe()
	defer sv.E.Unsubscribe(subID)
	send := func(typ string, v any) bool {
		b, _ := json.Marshal(v)
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	send("hello", map[string]any{"client": id, "revision": sv.E.Revision(), "version": core.Version})
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !send(ev.Type, ev) {
				return
			}
		case msg, ok := <-cl.msgs:
			if !ok {
				return
			}
			if !send("playback", msg) {
				return
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func (sv *Server) handleClient(w http.ResponseWriter, r *http.Request) {
	var st struct {
		ID            string  `json:"id"`
		AudioUnlocked bool    `json:"audioUnlocked"`
		SampleRate    float64 `json:"sampleRate"`
		OutputLatency float64 `json:"outputLatencyMs"`
		Playing       bool    `json:"playing"`
		PositionSec   float64 `json:"positionSec"`
		Label         string  `json:"label"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(&st); err != nil {
		apiErr(w, 400, "bad_request", err.Error(), "")
		return
	}
	if !sv.clients.update(st.ID, map[string]any{"audioUnlocked": st.AudioUnlocked, "sampleRate": st.SampleRate, "outputLatencyMs": st.OutputLatency,
		"playing": st.Playing, "positionSec": st.PositionSec, "label": st.Label}) {
		apiErr(w, 404, "not_found", "unknown client; open /api/v1/events first", "")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (sv *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if !sv.hostOK(r) {
		http.Error(w, "bad host", http.StatusMisdirectedRequest)
		return
	}
	if sv.opt.Static == nil {
		http.Error(w, "no UI bundled", 404)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; media-src 'self' blob:; connect-src 'self'; worker-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "microphone=(self), midi=(self)")
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" || p == "index.html" {
		index := "index.html"
		if sv.opt.Projects != nil {
			index = "static/projects.html"
		}
		b, err := fs.ReadFile(sv.opt.Static, index)
		if err != nil {
			http.Error(w, "missing index.html", 500)
			return
		}
		// the token is placed in the page for same-origin scripts only
		s := strings.Replace(string(b), "{{TOKEN}}", sv.Token, 1)
		if sv.opt.ProjectsURL != "" {
			s = strings.Replace(s, "<!--projects-->", `<a class="ui-button" href="`+html.EscapeString(sv.opt.ProjectsURL)+`">Projects</a>`, 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, s)
		return
	}
	if strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	http.FileServer(http.FS(sv.opt.Static)).ServeHTTP(w, r)
}

// ---------- playback client registry ----------

type client struct {
	id    string
	ua    string
	state map[string]any
	msgs  chan map[string]any
	seen  time.Time
}

type hub struct {
	mu sync.Mutex
	m  map[string]*client
	e  *core.Engine
}

func newHub(e *core.Engine) *hub { return &hub{m: map[string]*client{}, e: e} }

func (h *hub) add(id, ua string) *client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old := h.m[id]; old != nil {
		close(old.msgs)
	}
	c := &client{id: id, ua: ua, state: map[string]any{"audioUnlocked": false}, msgs: make(chan map[string]any, 16), seen: time.Now()}
	h.m[id] = c
	return c
}

func (h *hub) remove(id string, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m[id] == c {
		delete(h.m, id)
		close(c.msgs)
	}
}

func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, c := range h.m {
		close(c.msgs)
		delete(h.m, id)
	}
}

func (h *hub) update(id string, st map[string]any) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.m[id]
	if c == nil {
		return false
	}
	for k, v := range st {
		c.state[k] = v
	}
	c.seen = time.Now()
	return true
}

// Clients implements core.PlaybackHub.
func (h *hub) Clients() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []map[string]any{}
	for _, c := range h.m {
		m := map[string]any{"id": c.id, "userAgent": c.ua, "lastSeen": c.seen.UTC().Format(time.RFC3339)}
		for k, v := range c.state {
			m[k] = v
		}
		out = append(out, m)
	}
	return out
}

// Send implements core.PlaybackHub.
func (h *hub) Send(id string, msg map[string]any) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for cid, c := range h.m {
		if id != "" && cid != id {
			continue
		}
		select {
		case c.msgs <- msg:
			n++
		default:
		}
	}
	if id != "" && n == 0 {
		return 0, errors.New("no attached client with id " + id)
	}
	return n, nil
}
