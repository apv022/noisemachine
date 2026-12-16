package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/store"
)

func start(t *testing.T) (*Server, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "song")
	s, p, err := store.Create(dir, "song")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("private"), 0o600)
	e := core.New(s, p)
	sv, err := New(e, s, Options{Static: fstest.MapFS{"index.html": {Data: []byte("<meta name=nm-token content={{TOKEN}}>")}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sv.Close() })
	return sv, dir
}

type reqOpt func(*http.Request)

func do(t *testing.T, method, url, ct string, body []byte, opts ...reqOpt) (int, map[string]any) {
	t.Helper()
	r, _ := http.NewRequest(method, url, bytes.NewReader(body))
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	for _, o := range opts {
		o(r)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]any{"raw": string(b)}
	}
	return resp.StatusCode, m
}

func tok(sv *Server) reqOpt  { return func(r *http.Request) { r.Header.Set("X-NM-Token", sv.Token) } }
func hdr(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }
func host(h string) reqOpt   { return func(r *http.Request) { r.Host = h } }
func errCode(m map[string]any) string {
	if e, ok := m["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

var setTempo = []byte(`{"command":"project.set","args":{"tempo":101}}`)

func TestListensOnLoopbackOnly(t *testing.T) {
	s, p, _ := store.Create(t.TempDir(), "x")
	if _, err := New(core.New(s, p), s, Options{Addr: "0.0.0.0:0"}); err == nil {
		t.Fatal("a non-loopback bind was accepted without AllowRemote")
	}
	if _, err := New(core.New(s, p), s, Options{Addr: "192.168.1.5:0"}); err == nil {
		t.Fatal("a LAN bind was accepted without AllowRemote")
	}
}

func TestMutationsNeedTokenSameOriginPostJSON(t *testing.T) {
	sv, _ := start(t)
	exec := sv.URL + "/api/v1/exec"
	cases := []struct {
		name   string
		method string
		ct     string
		opts   []reqOpt
		status int
		code   string
	}{
		{"no token", "POST", "application/json", nil, 401, "unauthorized"},
		{"wrong token", "POST", "application/json", []reqOpt{hdr("X-NM-Token", "nope")}, 401, "unauthorized"},
		{"cross origin", "POST", "application/json", []reqOpt{tok(sv), hdr("Origin", "http://evil.example")}, 403, "cross_origin"},
		{"null origin", "POST", "application/json", []reqOpt{tok(sv), hdr("Origin", "null")}, 403, "cross_origin"},
		{"rebinding host", "POST", "application/json", []reqOpt{tok(sv), host("evil.example:80")}, 421, "bad_host"},
		{"GET mutation", "GET", "", []reqOpt{tok(sv)}, 405, "method"},
		{"form post", "POST", "application/x-www-form-urlencoded", []reqOpt{tok(sv)}, 415, "content_type"},
		{"text/plain post (CORS-simple)", "POST", "text/plain", []reqOpt{tok(sv)}, 415, "content_type"},
	}
	for _, c := range cases {
		st, m := do(t, c.method, exec, c.ct, setTempo, c.opts...)
		if st != c.status || errCode(m) != c.code {
			t.Errorf("%s: got %d %q, want %d %q", c.name, st, errCode(m), c.status, c.code)
		}
	}
	if sv.E.Revision() != 0 {
		t.Fatal("a refused request changed the project")
	}
	st, m := do(t, "POST", exec, "application/json", setTempo, tok(sv), hdr("Origin", sv.URL))
	if st != 200 || m["ok"] != true {
		t.Fatalf("same-origin request refused: %d %v", st, m)
	}
	// unknown fields and oversized bodies are refused
	st, _ = do(t, "POST", exec, "application/json", []byte(`{"command":"project.info","sneaky":1}`), tok(sv))
	if st != 400 {
		t.Errorf("unknown request field: %d", st)
	}
	big := []byte(`{"command":"project.set","args":{"name":"` + strings.Repeat("a", 9<<20) + `"}}`)
	st, _ = do(t, "POST", exec, "application/json", big, tok(sv))
	if st == 200 {
		t.Error("9 MB request body accepted")
	}
	// stale revision over HTTP is a 409
	st, m = do(t, "POST", exec, "application/json", []byte(`{"command":"project.set","args":{"tempo":99},"expectRevision":0}`), tok(sv))
	if st != 409 || errCode(m) != "conflict" {
		t.Errorf("stale revision: %d %v", st, m)
	}
}

func TestQueriesNeedTokenToo(t *testing.T) {
	sv, _ := start(t)
	for _, path := range []string{"/api/v1/capabilities", "/api/v1/events", "/api/v1/file?path=renders/x.wav", "/api/v1/schema/project.set"} {
		st, _ := do(t, "GET", sv.URL+path, "", nil)
		if st != 401 {
			t.Errorf("%s without token: %d", path, st)
		}
	}
	st, m := do(t, "GET", sv.URL+"/api/v1/capabilities", "", nil, tok(sv))
	if st != 200 || m["commands"] == nil {
		t.Fatalf("capabilities: %d", st)
	}
}

func TestFileEndpointStaysInsideRendersAndAssets(t *testing.T) {
	sv, dir := start(t)
	os.MkdirAll(filepath.Join(dir, "renders"), 0o755)
	os.WriteFile(filepath.Join(dir, "renders", "ok.wav"), []byte("RIFF"), 0o644)
	for _, p := range []string{"secret.txt", "project.json", ".nm/server.json", "renders/../secret.txt", "renders/../../etc/passwd", "assets/../.nm/server.json", "/etc/passwd", "renders/%2e%2e/secret.txt"} {
		st, m := do(t, "GET", sv.URL+"/api/v1/file?path="+p, "", nil, tok(sv))
		if st == 200 {
			t.Errorf("%s was served: %v", p, m)
		}
	}
	st, _ := do(t, "GET", sv.URL+"/api/v1/file?path=renders/ok.wav", "", nil, tok(sv))
	if st != 200 {
		t.Errorf("renders/ok.wav: %d", st)
	}
}

func TestUploadIsBoundedAndValidated(t *testing.T) {
	sv, dir := start(t)
	up := sv.URL + "/api/v1/upload?kind=wav&name=x"
	st, m := do(t, "POST", up, "audio/wav", []byte("this is not a wav file"), tok(sv))
	if st == 200 {
		t.Fatalf("garbage WAV accepted: %v", m)
	}
	// a WAV header that claims a huge data chunk must not allocate it
	hdrb := []byte("RIFF\xff\xff\xff\x7fWAVEfmt \x10\x00\x00\x00\x01\x00\x02\x00\x80\xbb\x00\x00\x00\xee\x02\x00\x04\x00\x10\x00data\xff\xff\xff\x7f")
	st, _ = do(t, "POST", up, "audio/wav", hdrb, tok(sv))
	if st == 200 {
		t.Fatal("a WAV with a lying header was accepted")
	}
	st, _ = do(t, "POST", sv.URL+"/api/v1/upload?kind=exe", "application/octet-stream", []byte("MZ"), tok(sv))
	if st != 400 {
		t.Errorf("unknown upload kind: %d", st)
	}
	st, _ = do(t, "POST", up, "application/json", []byte("{}"), tok(sv))
	if st != 415 {
		t.Errorf("JSON upload: %d", st)
	}
	big := bytes.Repeat([]byte{0}, int(store.MaxImportBytes)+10)
	st, m = do(t, "POST", up, "application/octet-stream", big, tok(sv))
	if st != 413 {
		t.Errorf("oversized upload: %d %v", st, m)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, ".nm", "uploads"))
	if len(ents) != 0 {
		t.Errorf("upload temp files left behind: %d", len(ents))
	}
	if sv.E.Revision() != 0 {
		t.Fatal("a refused upload changed the project")
	}
}

func TestIndexCarriesTokenAndStrictCSP(t *testing.T) {
	sv, _ := start(t)
	resp, err := http.Get(sv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), sv.Token) {
		t.Fatal("index has no token")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	r, _ := http.NewRequest("GET", sv.URL+"/", nil)
	r.Host = "attacker.example"
	resp, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(b), sv.Token) || resp.StatusCode == 200 {
		t.Fatal("index with a foreign Host header leaked the token")
	}
}
