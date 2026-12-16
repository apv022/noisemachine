package web

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/apv022/noisemachine/internal/uicov"
)

// TestUICommandCoverage fails when a UI control runs a command under a UI id
// that the command layer doesn't declare (a new UI action with no CLI mapping),
// when a declared UI id has no control, or when UI code calls the API directly.
func TestUICommandCoverage(t *testing.T) {
	uses, unmapped, err := uicov.Scan(FS(), "static")
	if err != nil {
		t.Fatal(err)
	}
	if len(uses) < 50 {
		t.Fatalf("only %d command uses found; the scanner is probably broken", len(uses))
	}
	for _, u := range unmapped {
		t.Errorf("UI call with no literal UI id or command: %s", u)
	}
	missing, unused := uicov.Problems(uses)
	for _, m := range missing {
		t.Errorf("missing CLI mapping: %s", m)
	}
	for _, u := range unused {
		t.Errorf("declared UI id with no UI control: %s", u)
	}
}

// TestUIUsesSharedClient keeps every UI module on api.js, which carries the
// token, revision checks and job handling, instead of calling endpoints itself.
func TestUIUsesSharedClient(t *testing.T) {
	ents, _ := fs.ReadDir(FS(), "static")
	for _, e := range ents {
		if e.Name() == "api.js" || !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		b, _ := fs.ReadFile(FS(), "static/"+e.Name())
		for _, bad := range []string{"/api/v1/exec", "/api/v1/upload", "fetch("} {
			if bad == "fetch(" && e.Name() == "audio.js" { // reads rendered WAVs via fileURL, never mutates
				continue
			}
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %q directly; go through api.js", e.Name(), bad)
			}
		}
	}
}
