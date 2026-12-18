package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/apv022/noisemachine/internal/capture"
	"github.com/apv022/noisemachine/internal/core"
	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/server"
	"github.com/apv022/noisemachine/internal/store"
)

// Only the local CLI can approve a root or an individual external project.
type bookshelf struct {
	Root          string
	Roots, Recent []string
	config        string
}
type book struct {
	Name, Folder, Exports string
	Mixes                 []string
	Recent                bool
}

func loadShelf() (*bookshelf, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, "Projects", "Noise Machine")
	s := &bookshelf{Root: root, Roots: []string{root}, config: filepath.Join(config, "noisemachine", "projects.json")}
	data, err := os.ReadFile(s.config)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	if !slices.Contains(s.Roots, s.Root) {
		return nil, errors.New("unapproved root")
	}
	return s, nil
}
func (s *bookshelf) save() error {
	if err := os.MkdirAll(filepath.Dir(s.config), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.config, data)
}
func (s *bookshelf) remember(dir string) error {
	s.Recent = append([]string{dir}, slices.DeleteFunc(s.Recent, func(d string) bool { return d == dir })...)
	return s.save()
}

// Check every ancestor before creating anything, including missing descendants.
func safeDir(dir string) error {
	if !filepath.IsAbs(dir) || dir != filepath.Clean(dir) || dir == filepath.Dir(dir) {
		return errors.New("choose an absolute subfolder")
	}
	for p := dir; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err == nil && !info.IsDir() {
			return fmt.Errorf("not a plain directory: %s", p)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if p == filepath.Dir(p) {
			return nil
		}
	}
}
func inspect(dir string) (book, error) {
	b := book{Folder: dir, Exports: filepath.Join(dir, "renders")}
	if err := safeDir(dir); err != nil {
		return b, err
	}
	info, err := os.Lstat(filepath.Join(dir, store.ProjectFile))
	if err != nil {
		return b, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return b, errors.New("expected a regular project document under 64 MiB")
	}
	// A project may contain symlinks in nested exports or scratch as well as assets.
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("unsupported link or device: %s", path)
		}
		if !d.IsDir() && d.Name() == "mix.wav" && strings.HasPrefix(path, b.Exports+string(os.PathSeparator)) {
			b.Mixes = append(b.Mixes, path)
		}
		return nil
	})
	if err != nil {
		return b, err
	}
	f, err := os.Open(filepath.Join(dir, store.ProjectFile))
	if err != nil {
		return b, err
	}
	defer f.Close()
	p, err := model.Decode(io.LimitReader(f, 64<<20))
	if err != nil {
		return b, err
	}
	b.Name = p.Name
	return b, nil
}
func (s *bookshelf) list() ([]book, error) {
	if err := safeDir(s.Root); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.Root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	dirs := slices.Clone(s.Recent)
	for _, d := range entries {
		dir := filepath.Join(s.Root, d.Name())
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || slices.Contains(dirs, dir) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, store.ProjectFile)); err == nil {
			dirs = append(dirs, dir)
		}
	}
	out := []book{}
	for i, dir := range dirs {
		b, err := inspect(dir)
		b.Recent = i < len(s.Recent)
		if err == nil {
			out = append(out, b)
		} else if b.Recent {
			out = append(out, book{Folder: dir, Recent: true})
		}
	}
	return out, nil
}
func (s *bookshelf) create(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:\n\r") || !filepath.IsLocal(name) || len(name) > 160 {
		return "", errors.New("choose a short folder name without slashes or a leading dot")
	}
	if err := safeDir(s.Root); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.Root, 0755); err != nil {
		return "", err
	}
	dir := filepath.Join(s.Root, name)
	if err := os.Mkdir(dir, 0755); err != nil {
		return "", err
	}
	if _, _, err := store.Create(dir, name); err != nil {
		return "", err
	}
	return dir, s.remember(dir)
}
func renameProject(ctx context.Context, b backend, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("enter a display name")
	}
	r := b.exec(ctx, core.Request{Command: "project.set", Args: map[string]any{"name": name}})
	if !r.OK {
		return errors.New(r.Error.Message)
	}
	return nil
}
func (g *globals) projects(a []string) int {
	if len(a) == 0 || strings.HasPrefix(a[0], "--") {
		return g.cmdServe(append([]string{"--projects"}, a...))
	}
	s, err := loadShelf()
	if err != nil {
		fmt.Fprintln(g.stderr, err)
		return ExitFail
	}
	var result any
	switch {
	case len(a) == 1 && a[0] == "list":
		var books []book
		books, err = s.list()
		result = map[string]any{"root": s.Root, "projects": books}
	case len(a) == 2 && a[0] == "create":
		result, err = s.create(a[1])
	case len(a) == 2 && a[0] == "root":
		s.Root, err = filepath.Abs(a[1])
		if err == nil {
			err = safeDir(s.Root)
		}
		if err == nil {
			if !slices.Contains(s.Roots, s.Root) {
				s.Roots = append(s.Roots, s.Root)
			}
			result = s.Root
			err = s.save()
		}
	case len(a) >= 2:
		var dir string
		dir, err = filepath.Abs(a[1])
		if err != nil {
			break
		}
		result, err = inspect(dir)
		if err != nil {
			break
		}
		switch a[0] {
		case "open", "add":
			err = s.remember(dir)
			if err == nil && a[0] == "open" {
				g.project = dir
				return g.cmdServe(a[2:])
			}
		case "inspect":
		case "rename":
			if len(a) != 3 {
				return ExitUsage
			}
			g.project = dir
			var b backend
			b, err = g.backend()
			if err == nil {
				defer b.Close()
				err = renameProject(context.Background(), b, a[2])
				if err == nil {
					result, err = inspect(dir)
				}
			}
		default:
			return ExitUsage
		}
	default:
		return ExitUsage
	}
	if err != nil {
		fmt.Fprintln(g.stderr, err)
		return ExitFail
	}
	return g.printJSON(result)
}

type launcher struct {
	mu       sync.Mutex
	g        *globals
	parent   *server.Server
	children map[string]*server.Server
}
type shelfRequest struct{ Action, Folder, Name string }

func (l *launcher) run(ctx context.Context, q shelfRequest) (any, error) {
	s, err := loadShelf()
	if err != nil {
		return nil, err
	}
	dir := q.Folder
	switch q.Action {
	case "list":
		books, err := s.list()
		return map[string]any{"books": books, "root": s.Root, "roots": s.Roots}, err
	case "root":
		if !slices.Contains(s.Roots, dir) {
			return nil, errors.New("approve this root in the terminal first")
		}
		if err = safeDir(dir); err != nil {
			return nil, err
		}
		s.Root = dir
		return true, s.save()
	case "forget":
		s.Recent = slices.DeleteFunc(s.Recent, func(d string) bool { return d == dir })
		return true, s.save()
	case "create":
		dir, err = s.create(q.Name)
		if err != nil {
			return nil, err
		}
	case "open", "rename":
		if !slices.Contains(s.Recent, dir) && (filepath.Dir(dir) != s.Root || filepath.Clean(dir) != dir || strings.HasPrefix(filepath.Base(dir), ".")) {
			return nil, errors.New("outside approved projects")
		}
	default:
		return nil, errors.New("unknown project action")
	}
	if _, err = inspect(dir); err != nil {
		return nil, err
	}
	child := l.children[dir]
	if child == nil {
		var lock server.LockFile
		if data, e := os.ReadFile(server.LockPath(dir)); e == nil && json.Unmarshal(data, &lock) == nil && lock.PID > 0 && alive(lock.PID) {
			return nil, errors.New("already open in another server")
		}
		st, p, e := store.Open(dir)
		if e != nil {
			return nil, e
		}
		engine := core.New(st, p)
		engine.Devices = capture.IO{}
		child, err = server.New(engine, st, server.Options{Static: l.g.staticFS, ProjectsURL: l.parent.URL})
		if err != nil {
			return nil, err
		}
		if err = child.Start(); err != nil {
			return nil, err
		}
		l.children[dir] = child
	}
	if q.Action == "rename" {
		return true, renameProject(ctx, &local{e: child.E}, q.Name)
	}
	if q.Action == "open" {
		if err = s.remember(dir); err != nil {
			return nil, err
		}
	}
	return map[string]string{"url": child.URL}, nil
}
func (l *launcher) handle(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var q shelfRequest
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&q)
	var result any
	if err == nil {
		result, err = l.run(r.Context(), q)
	}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(400)
		result = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(result)
}
func (g *globals) launchProjects(addr string, explicit, open bool) int {
	l := &launcher{g: g, children: map[string]*server.Server{}}
	start := func(addr string) error {
		var err error
		l.parent, err = server.New(nil, nil, server.Options{Addr: addr, Static: g.staticFS, Projects: l.handle})
		if err != nil {
			return err
		}
		return l.parent.Start()
	}
	err := start(addr)
	if !explicit && errors.Is(err, syscall.EADDRINUSE) {
		err = start("127.0.0.1:0")
	}
	if err != nil {
		fmt.Fprintln(g.stderr, err)
		return ExitFail
	}
	fmt.Fprintf(g.stdout, "Noise Machine Projects\n  open: %s/\n", l.parent.URL)
	if open {
		openBrowser(l.parent.URL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	l.parent.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, child := range l.children {
		child.Close()
	}
	return ExitOK
}
