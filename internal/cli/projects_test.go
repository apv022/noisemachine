package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/store"
)

func TestShelfBoundaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	s, err := loadShelf()
	if err != nil {
		t.Fatal(err)
	}
	if s.Root != filepath.Join(home, "Projects", "Noise Machine") {
		t.Fatal(s.Root)
	}
	l := launcher{}
	outside := filepath.Join(home, "Elsewhere")
	if _, _, err := store.Create(outside, "Existing"); err != nil {
		t.Fatal(err)
	}
	reject := func(q shelfRequest) {
		t.Helper()
		if _, err := l.run(context.Background(), q); err == nil {
			t.Fatalf("accepted %+v", q)
		}
	}
	for _, name := range []string{"", "..", "../Other", "a/b", "a\\b", outside} {
		reject(shelfRequest{Action: "create", Name: name})
	}
	for _, op := range []string{"root", "open", "rename"} {
		reject(shelfRequest{Action: op, Folder: outside})
	}
	dir, err := s.create("Demo")
	if err != nil {
		t.Fatal(err)
	}
	reject(shelfRequest{Action: "create", Name: "Demo"})
	if err = os.Symlink(outside, filepath.Join(s.Root, "Alias")); err != nil {
		t.Skip(err)
	}
	reject(shelfRequest{Action: "open", Folder: filepath.Join(s.Root, "Alias")})
	if err = os.Symlink(outside, filepath.Join(dir, "renders", "Alias")); err != nil {
		t.Fatal(err)
	}
	reject(shelfRequest{Action: "rename", Folder: dir, Name: "Unsafe"})
	if err = s.remember(outside); err != nil {
		t.Fatal(err)
	}
	if _, err = l.run(context.Background(), shelfRequest{Action: "forget", Folder: outside}); err != nil {
		t.Fatal(err)
	}
	reject(shelfRequest{Action: "open", Folder: outside})
	if b, err := inspect(outside); err != nil || b.Name != "Existing" {
		t.Fatal(b, err)
	}
}
