package core

import (
	"path/filepath"
	"testing"

	"github.com/apv022/noisemachine/internal/store"
)

func newEngineTB(t testing.TB) *Engine {
	t.Helper()
	s, p, err := store.Create(filepath.Join(t.TempDir(), "song"), "song")
	if err != nil {
		t.Fatal(err)
	}
	return New(s, p)
}
