// Package store owns a project folder on disk: project.json, immutable
// content-addressed assets, renders and the undo history. Every write is
// atomic (temp file, fsync, rename) so an interrupted save never leaves a
// half-written project behind.
package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/apv022/noisemachine/internal/audio"
	_ "github.com/apv022/noisemachine/internal/codec" // register built-in audio decoders
	"github.com/apv022/noisemachine/internal/model"
)

// ProjectFile is the project's file name inside its folder.
const ProjectFile = "project.json"

// MaxImportBytes bounds a single imported audio file (1 GiB).
const MaxImportBytes = 1 << 30

// Store is an open project folder.
type Store struct {
	Dir string
	mu  sync.Mutex
	// project.json as this store last wrote it
	written  os.FileInfo
	writtenP *model.Project
	cache    map[string]*audio.Buffer // by content hash: ids can be reused after an undo
}

// ErrNotProject is returned when a folder has no project.json.
var ErrNotProject = errors.New("not a Noise Machine project folder")

// Create makes a new project folder (it must be empty or missing).
func Create(dir, name string) (*Store, *model.Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.Stat(filepath.Join(abs, ProjectFile)); err == nil {
		return nil, nil, fmt.Errorf("%s already contains a project; open it instead", abs)
	}
	for _, d := range []string{"", "assets", "renders", ".nm", ".nm/history"} {
		if err := os.MkdirAll(filepath.Join(abs, d), 0o755); err != nil {
			return nil, nil, err
		}
	}
	if name == "" {
		name = filepath.Base(abs)
	}
	p := model.New(name)
	s := &Store{Dir: abs, cache: map[string]*audio.Buffer{}}
	if err := s.Save(p); err != nil {
		return nil, nil, err
	}
	return s, p, nil
}

// Open opens an existing project folder and loads the project.
func Open(dir string) (*Store, *model.Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(filepath.Join(abs, ProjectFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: %s has no %s (create one with `noisemachine init %s`)", ErrNotProject, abs, ProjectFile, dir)
	}
	if err != nil {
		return nil, nil, err
	}
	p, err := model.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Join(abs, ProjectFile), err)
	}
	for _, d := range []string{"assets", "renders", ".nm", ".nm/history"} {
		os.MkdirAll(filepath.Join(abs, d), 0o755)
	}
	s := &Store{Dir: abs, cache: map[string]*audio.Buffer{}}
	s.cleanTemps()
	return s, p, nil
}

// cleanTemps removes temp files left by an interrupted save.
func (s *Store) cleanTemps() {
	for _, d := range []string{"", "assets", "renders", ".nm", ".nm/history"} {
		ents, _ := os.ReadDir(filepath.Join(s.Dir, d))
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".") && strings.HasSuffix(e.Name(), ".tmp") {
				os.Remove(filepath.Join(s.Dir, d, e.Name()))
			}
		}
	}
}

// WriteAtomic writes data to path via a temp file and rename.
func WriteAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// Encode renders the canonical project JSON. Tracks hold nearly all the data,
// so they are encoded in parallel and spliced in.
func Encode(p *model.Project) ([]byte, error) {
	head := *p
	head.Tracks = []*model.Track{}
	b, err := json.MarshalIndent(&head, "", "  ")
	if err != nil {
		return nil, err
	}
	mark := []byte("\n  \"tracks\": []")
	at := bytes.Index(b, mark)
	if len(p.Tracks) == 0 || at < 0 {
		if b, err = json.MarshalIndent(p, "", "  "); err != nil {
			return nil, err
		}
		return append(b, '\n'), nil
	}
	parts := make([][]byte, len(p.Tracks))
	errs := make([]error, len(p.Tracks))
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, t := range p.Tracks {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			parts[i], errs[i] = json.MarshalIndent(t, "    ", "  ")
			<-slots
		}()
	}
	wg.Wait()
	size := len(b) + 16
	for i := range parts {
		if errs[i] != nil {
			return nil, errs[i]
		}
		size += len(parts[i]) + 6
	}
	out := make([]byte, 0, size)
	out = append(append(out, b[:at+len(mark)-1]...), "\n    "...)
	for i, x := range parts {
		if i > 0 {
			out = append(out, ",\n    "...)
		}
		out = append(out, x...)
	}
	out = append(append(out, "\n  "...), b[at+len(mark)-1:]...)
	return append(out, '\n'), nil
}

// Save validates and atomically writes project.json.
func (s *Store) Save(p *model.Project) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return s.Write(p)
}

// Write saves a project that has already been validated.
func (s *Store) Write(p *model.Project) error {
	b, err := Encode(p)
	if err != nil {
		return err
	}
	full := filepath.Join(s.Dir, ProjectFile)
	if err := WriteAtomic(full, b); err != nil {
		return err
	}
	s.mu.Lock()
	s.written, _ = os.Lstat(full)
	s.writtenP = p
	s.mu.Unlock()
	return nil
}

// Path resolves a project-relative path and refuses anything outside the folder.
func (s *Store) Path(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "\x00") {
		return "", fmt.Errorf("path %q must be relative to the project folder", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q leaves the project folder", rel)
	}
	full := filepath.Join(s.Dir, clean)
	// refuse symlinks that point outside the folder
	if real, err := filepath.EvalSymlinks(filepath.Dir(full)); err == nil {
		root, _ := filepath.EvalSymlinks(s.Dir)
		if real != root && !strings.HasPrefix(real, root+string(filepath.Separator)) {
			return "", fmt.Errorf("path %q resolves outside the project folder", rel)
		}
	}
	return full, nil
}

// RenderPath returns a safe path under renders/ for a file name.
func (s *Store) RenderPath(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\\x00") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("render name %q must be a plain file or folder name", name)
	}
	return s.Path("renders/" + name)
}

// ImportResult describes an imported asset.
type ImportResult struct {
	Asset   *model.Asset
	Existed bool
}

// ImportWAV stores WAV bytes unchanged (content-addressed) and registers the
// asset in p. The original bytes are kept exactly; decoding only validates.
func (s *Store) ImportWAV(p *model.Project, data []byte, name, origin, license string) (*ImportResult, error) {
	if len(data) > MaxImportBytes {
		return nil, fmt.Errorf("file is %d bytes; the import limit is %d", len(data), MaxImportBytes)
	}
	buf, _, err := audio.DecodeWAV(bytes.NewReader(data), audio.DefaultLimits)
	if err != nil {
		return nil, fmt.Errorf("not a readable WAV file: %w", err)
	}
	if buf.Frames() == 0 {
		return nil, errors.New("the WAV file contains no audio")
	}
	return s.register(p, data, buf, name, origin, license, ".wav")
}

// ImportBuffer encodes decoded audio as 32-bit float WAV and registers it.
func (s *Store) ImportBuffer(p *model.Project, buf *audio.Buffer, name, origin, license string) (*ImportResult, error) {
	if buf.Frames() == 0 {
		return nil, errors.New("no audio was captured")
	}
	var bb bytes.Buffer
	if _, err := audio.EncodeWAV(&bb, buf, audio.EncodeOptions{BitDepth: 32}); err != nil {
		return nil, err
	}
	return s.register(p, bb.Bytes(), buf, name, origin, license, ".wav")
}

// ImportAudio preserves encoded originals, including metadata, by content hash.
func (s *Store) ImportAudio(p *model.Project, data []byte, name, origin, license string) (*ImportResult, error) {
	if len(data) > MaxImportBytes {
		return nil, errors.New("audio file too large")
	}
	b, info, err := audio.DecodeNative(data, name, audio.DefaultLimits)
	if err != nil {
		return nil, err
	}
	ext := map[string]string{"WAV": ".wav", "AIFF": ".aiff", "FLAC": ".flac", "MP3": ".mp3", "Ogg Opus": ".opus", "Ogg Vorbis": ".ogg"}[info.Container]
	if ext == "" {
		return nil, fmt.Errorf("unsupported audio container %q", info.Container)
	}
	return s.register(p, data, b, name, origin, license, ext)
}
func (s *Store) register(p *model.Project, data []byte, buf *audio.Buffer, name, origin, license, ext string) (*ImportResult, error) {
	sum := sha256.Sum256(data)
	hexs := hex.EncodeToString(sum[:])
	for _, a := range p.Assets {
		if a.SHA256 == hexs {
			return &ImportResult{Asset: a, Existed: true}, nil
		}
	}
	if len(p.Assets) >= model.MaxAssets {
		return nil, fmt.Errorf("project already has %d assets (limit)", model.MaxAssets)
	}
	rel := "assets/" + hexs[:32] + ext
	full := filepath.Join(s.Dir, filepath.FromSlash(rel))
	if _, err := os.Stat(full); err != nil {
		if err := WriteAtomic(full, data); err != nil {
			return nil, err
		}
		os.Chmod(full, 0o444) // assets are immutable
	}
	if name == "" {
		name = "take"
	}
	if len(name) > model.MaxNameLen {
		name = name[:model.MaxNameLen]
	}
	a := &model.Asset{ID: p.NewID("a"), Name: name, File: rel, SHA256: hexs, SampleRate: buf.SampleRate,
		Channels: len(buf.Channels), Frames: buf.Frames(), Origin: origin, License: license,
		Duration: model.Round6(buf.Duration())}
	p.Assets = append(p.Assets, a)
	s.mu.Lock()
	s.cache[a.SHA256] = buf
	s.mu.Unlock()
	return &ImportResult{Asset: a}, nil
}

// LoadAsset decodes an asset (cached) after checking its hash-named file.
func (s *Store) LoadAsset(p *model.Project, id string) (*audio.Buffer, error) {
	a := p.Asset(id)
	if a == nil {
		return nil, fmt.Errorf("asset %s is not in the project", id)
	}
	if a.Kind == "blob" {
		return nil, fmt.Errorf("asset %s (%s) is not audio", id, a.Name)
	}
	s.mu.Lock()
	if b, ok := s.cache[a.SHA256]; ok {
		s.mu.Unlock()
		return b, nil
	}
	s.mu.Unlock()
	full, err := s.Path(a.File)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, fmt.Errorf("asset %s (%s) is missing from %s", id, a.Name, a.File)
	}
	defer f.Close()
	var buf *audio.Buffer
	if filepath.Ext(a.File) == ".wav" {
		buf, _, err = audio.DecodeWAV(io.LimitReader(f, MaxImportBytes), audio.DefaultLimits)
	} else {
		data, readErr := io.ReadAll(io.LimitReader(f, MaxImportBytes+1))
		if readErr != nil {
			return nil, readErr
		}
		if len(data) > MaxImportBytes {
			return nil, errors.New("audio file too large")
		}
		buf, _, err = audio.DecodeNative(data, a.Name, audio.DefaultLimits)
	}
	if err != nil {
		return nil, fmt.Errorf("asset %s: %w", id, err)
	}
	s.mu.Lock()
	s.cache[a.SHA256] = buf
	s.mu.Unlock()
	return buf, nil
}

// AssetFile returns the absolute path of an asset's file.
func (s *Store) AssetFile(p *model.Project, id string) (string, error) {
	a := p.Asset(id)
	if a == nil {
		return "", fmt.Errorf("asset %s is not in the project", id)
	}
	return s.Path(a.File)
}

// MissingAssets lists assets whose files are absent.
func (s *Store) MissingAssets(p *model.Project) []string {
	var out []string
	for _, a := range p.Assets {
		full, err := s.Path(a.File)
		if err != nil {
			out = append(out, a.ID)
			continue
		}
		if _, err := os.Stat(full); err != nil {
			out = append(out, a.ID)
		}
	}
	return out
}

// History is the persisted undo/redo ring (.nm/history).
type History struct {
	Undo []HistEntry `json:"undo"`
	Redo []HistEntry `json:"redo"`
	Seq  int         `json:"seq"`
}

// HistEntry is one undoable step: the snapshot taken before it.
type HistEntry struct {
	File     string `json:"file"`
	Label    string `json:"label"`
	Revision int64  `json:"revision"`
}

// MaxHistory bounds undo depth.
const MaxHistory = 200

func (s *Store) histPath() string { return filepath.Join(s.Dir, ".nm", "history", "index.json") }

// LoadHistory reads the history index.
func (s *Store) LoadHistory() *History {
	h := &History{}
	if b, err := os.ReadFile(s.histPath()); err == nil {
		json.Unmarshal(b, h)
	}
	return h
}

// SaveHistory writes the index and prunes orphan snapshots.
func (s *Store) SaveHistory(h *History) error {
	for len(h.Undo) > MaxHistory {
		os.Remove(filepath.Join(s.Dir, ".nm", "history", h.Undo[0].File))
		h.Undo = h.Undo[1:]
	}
	b, _ := json.Marshal(h)
	if err := WriteAtomic(s.histPath(), b); err != nil {
		return err
	}
	keep := map[string]bool{"index.json": true}
	for _, e := range append(append([]HistEntry{}, h.Undo...), h.Redo...) {
		keep[e.File] = true
	}
	ents, _ := os.ReadDir(filepath.Join(s.Dir, ".nm", "history"))
	for _, e := range ents {
		if !keep[e.Name()] && strings.HasSuffix(e.Name(), ".json") {
			os.Remove(filepath.Join(s.Dir, ".nm", "history", e.Name()))
		}
	}
	return nil
}

// SnapshotSaved snapshots p for history, where p is the project as last
// written to project.json. Saves replace that file rather than changing it, so
// a hard link keeps the old state at no cost. Other cases write a copy.
func (s *Store) SnapshotSaved(h *History, p *model.Project) (string, error) {
	name := "s" + strconv.Itoa(h.Seq+1) + ".json"
	full := filepath.Join(s.Dir, ".nm", "history", name)
	s.mu.Lock()
	mine := s.written != nil
	if mine {
		fi, err := os.Lstat(filepath.Join(s.Dir, ProjectFile))
		mine = err == nil && os.SameFile(fi, s.written) && fi.ModTime().Equal(s.written.ModTime()) && fi.Size() == s.written.Size() && s.writtenP == p
	}
	s.mu.Unlock()
	if mine {
		os.Remove(full)
		if os.Link(filepath.Join(s.Dir, ProjectFile), full) == nil {
			h.Seq++
			return name, nil
		}
	}
	return s.Snapshot(h, p)
}

// Snapshot stores a project snapshot for history and returns its file name.
func (s *Store) Snapshot(h *History, p *model.Project) (string, error) {
	h.Seq++
	name := "s" + strconv.Itoa(h.Seq) + ".json"
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return name, WriteAtomic(filepath.Join(s.Dir, ".nm", "history", name), b)
}

// LoadSnapshot reads a history snapshot.
func (s *Store) LoadSnapshot(name string) (*model.Project, error) {
	if strings.ContainsAny(name, "/\\") {
		return nil, errors.New("bad snapshot name")
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, ".nm", "history", name))
	if err != nil {
		return nil, err
	}
	return model.Decode(bytes.NewReader(b))
}

// ListRenders lists files under renders/.
func (s *Store) ListRenders() ([]string, error) {
	var out []string
	root := filepath.Join(s.Dir, "renders")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && path != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir // staging folders of exports in progress
		}
		if !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			rel, _ := filepath.Rel(s.Dir, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}
