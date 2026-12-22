package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/apv022/noisemachine/internal/model"
)

// MaxBlobBytes bounds one non-audio file.
const MaxBlobBytes = 64 << 20

// ImportBlob stores a non-audio file (amp model, wavetable, tuning, cover art)
// as an immutable asset.
func (s *Store) ImportBlob(p *model.Project, data []byte, name, license string) (*ImportResult, error) {
	if len(data) == 0 {
		return nil, errors.New("the file is empty")
	}
	if len(data) > MaxBlobBytes {
		return nil, fmt.Errorf("file is %d bytes; the limit is %d", len(data), MaxBlobBytes)
	}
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
	rel := "assets/" + hexs[:32] + ".bin"
	full := filepath.Join(s.Dir, filepath.FromSlash(rel))
	if _, err := os.Stat(full); err != nil {
		if err := WriteAtomic(full, data); err != nil {
			return nil, err
		}
		os.Chmod(full, 0o444)
	}
	if len(name) > model.MaxNameLen {
		name = name[:model.MaxNameLen]
	}
	a := &model.Asset{ID: p.NewID("a"), Name: name, File: rel, SHA256: hexs, Origin: "imported", License: license, Kind: "blob"}
	p.Assets = append(p.Assets, a)
	return &ImportResult{Asset: a}, nil
}

// LoadBlob reads a non-audio asset.
func (s *Store) LoadBlob(p *model.Project, id string) ([]byte, error) {
	full, err := s.AssetFile(p, id)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if fi.Size() > MaxBlobBytes {
		return nil, fmt.Errorf("asset %s is too large", id)
	}
	return os.ReadFile(full)
}
