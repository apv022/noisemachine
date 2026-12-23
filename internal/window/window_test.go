package window

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalInstall(t *testing.T) {
	dir := t.TempDir()
	p, err := Install(dir, "/opt/My Studio/nm")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := os.ReadFile(p)
	if !strings.Contains(string(v), `Exec="/opt/My Studio/nm" desktop`) {
		t.Fatal(string(v))
	}
	if _, err := Install(dir, "/opt/My Studio/nm"); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, "/opt/other"); err == nil {
		t.Fatal("existing entry overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "icons/hicolor/scalable/apps/noisemachine.svg")); err != nil {
		t.Fatal(err)
	}
}
