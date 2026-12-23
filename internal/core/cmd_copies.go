package core

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/store"
)

func init() {
	name := req(pStr("name", "New file or folder name under renders/"))
	Register(&Command{Name: "project.archive", Summary: "Pack the current project and its assets in a ZIP", Long: true, Params: []Param{name}, UI: []string{"library:archive"}, Run: saveCopy(true)})
	Register(&Command{Name: "project.save-as", Summary: "Copy the current project and assets to a new folder", Long: true, Params: []Param{name}, UI: []string{"library:save-as"}, Run: saveCopy(false)})
	Register(&Command{Name: "project.unpack", Summary: "Open a project ZIP from renders/ into a fresh project folder", Long: true, Params: []Param{req(pStr("archive", "ZIP file in renders/")), name}, UI: []string{"library:unpack"}, Run: unpackCopy})
}

func validAssetPath(path string) bool {
	return strings.HasPrefix(path, "assets/") && len(path) > len("assets/") && filepath.Base(path) == strings.TrimPrefix(path, "assets/") && filepath.Clean(path) == path && !strings.Contains(path, "\\")
}

func copyChecked(dst io.Writer, src io.Reader, a *model.Asset) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, store.MaxImportBytes+1))
	if err != nil {
		return err
	}
	if n > store.MaxImportBytes || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("invalid asset size or checksum for %s", a.ID)
	}
	return nil
}

func saveCopy(pack bool) func(*Ctx) (any, error) {
	return func(c *Ctx) (any, error) {
		name := c.Args.String("name")
		if pack && !strings.HasSuffix(name, ".zip") {
			name += ".zip"
		}
		path, err := c.Store().RenderPath(name)
		if err != nil {
			return nil, err
		}
		data, err := store.Encode(c.P)
		if err != nil {
			return nil, err
		}

		var z *zip.Writer
		var file *os.File
		if pack {
			file, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			z = zip.NewWriter(file)
		} else if err = os.Mkdir(path, 0755); err != nil {
			return nil, err
		}
		done := false
		defer func() {
			if !done {
				os.RemoveAll(path)
			}
		}()
		if !pack {
			if err = os.Mkdir(filepath.Join(path, "assets"), 0755); err != nil {
				return nil, err
			}
		}
		write := func(name string, fn func(io.Writer) error) error {
			if z != nil {
				dst, err := z.Create(name)
				if err != nil {
					return err
				}
				return fn(dst)
			}
			out, err := os.OpenFile(filepath.Join(path, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
			if err != nil {
				return err
			}
			err = fn(out)
			if e := out.Close(); err == nil {
				err = e
			}
			return err
		}
		seen := map[string]bool{}
		for _, a := range c.P.Assets {
			if err := c.Err(); err != nil {
				return nil, err
			}
			if !validAssetPath(a.File) {
				return nil, Errf("invalid", "invalid asset path")
			}
			if seen[a.File] {
				continue
			}
			seen[a.File] = true
			err = write(a.File, func(dst io.Writer) error {
				src, err := c.Store().Path(a.File)
				if err != nil {
					return err
				}
				info, err := os.Lstat(src)
				if err != nil || !info.Mode().IsRegular() {
					return Errf("invalid", "expected a regular asset file")
				}
				f, err := os.Open(src)
				if err != nil {
					return err
				}
				defer f.Close()
				return copyChecked(dst, f, a)
			})
			if err != nil {
				return nil, err
			}
		}
		if err = write(store.ProjectFile, func(dst io.Writer) error { _, err := dst.Write(data); return err }); err != nil {
			return nil, err
		}
		if z != nil {
			if err = z.Close(); err != nil {
				return nil, err
			}
			if err = file.Close(); err != nil {
				return nil, err
			}
		}
		done = true
		return rel(c, path), nil
	}
}

// Only the project document and the asset files it names may be unpacked.
// Read entries through the manifest, never by joining arbitrary ZIP paths.
func unpackCopy(c *Ctx) (any, error) {
	path, err := c.Store().RenderPath(c.Args.String("name"))
	if err != nil {
		return nil, err
	}
	source, err := c.Store().RenderPath(c.Args.String("archive"))
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(source)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, Errf("invalid", "choose a project ZIP in renders")
	}
	z, err := zip.OpenReader(source)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	entries := map[string]*zip.File{}
	var total uint64
	for _, f := range z.File {
		if !f.Mode().IsRegular() || entries[f.Name] != nil || (f.Name != store.ProjectFile && !validAssetPath(f.Name)) || f.UncompressedSize64 > store.MaxImportBytes {
			return nil, Errf("invalid", "unexpected archive entry %q", f.Name)
		}
		total += f.UncompressedSize64
		if total > 8<<30 || len(entries) > model.MaxAssets {
			return nil, Errf("too_large", "project exceeds extraction limits")
		}
		entries[f.Name] = f
	}
	doc := entries[store.ProjectFile]
	if doc == nil || doc.UncompressedSize64 > 64<<20 {
		return nil, Errf("invalid", "missing or oversized project document")
	}
	r, err := doc.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, (64<<20)+1))
	r.Close()
	if err != nil {
		return nil, err
	}
	p, err := decodeArchiveProject(data)
	if err != nil {
		return nil, err
	}
	delete(entries, store.ProjectFile)
	if err = os.Mkdir(path, 0755); err != nil {
		return nil, err
	}
	done := false
	defer func() {
		if !done {
			os.RemoveAll(path)
		}
	}()
	if err = os.Mkdir(filepath.Join(path, "assets"), 0755); err != nil {
		return nil, err
	}
	for _, a := range p.Assets {
		if err = c.Err(); err != nil {
			return nil, err
		}
		f := entries[a.File]
		if f == nil || !validAssetPath(a.File) {
			return nil, Errf("invalid", "missing asset %s", a.ID)
		}
		delete(entries, a.File)
		in, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, err := os.OpenFile(filepath.Join(path, a.File), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0444)
		if err != nil {
			in.Close()
			return nil, err
		}
		err = copyChecked(out, in, a)
		in.Close()
		if e := out.Close(); err == nil {
			err = e
		}
		if err != nil {
			return nil, err
		}
	}
	if len(entries) > 0 {
		return nil, Errf("invalid", "unlisted files in archive")
	}
	if err = os.WriteFile(filepath.Join(path, store.ProjectFile), data, 0644); err != nil {
		return nil, err
	}
	done = true
	return rel(c, path), nil
}

func init() {
	name := req(pStr("name", "Project snapshot name"))
	Register(&Command{Name: "snapshot.save", Summary: "Save the arrangement and settings as a named project asset", Mutates: true, UI: []string{"snapshot:save"}, Params: []Param{name}, Run: func(c *Ctx) (any, error) {
		name := strings.TrimSpace(c.Args.String("name"))
		if len(name) == 0 || len(name) > model.MaxNameLen {
			return nil, Errf("invalid", "choose a short name")
		}
		if c.P.Snapshots[name] != "" {
			return nil, Errf("exists", "snapshot already exists")
		}
		p := c.P.Clone()
		p.Snapshots = nil
		data, err := store.Encode(p)
		if err != nil {
			return nil, err
		}
		res, err := c.Store().ImportBlob(c.P, data, name, "")
		if err != nil {
			return nil, err
		}
		if c.P.Snapshots == nil {
			c.P.Snapshots = map[string]string{}
		}
		c.P.Snapshots[name] = res.Asset.ID
		return res.Asset.ID, nil
	}})
	Register(&Command{Name: "snapshot.restore", Summary: "Recall a snapshot, retaining the current asset library", Mutates: true, UI: []string{"snapshot:restore"}, Params: []Param{name}, Run: func(c *Ctx) (any, error) {
		id := c.P.Snapshots[c.Args.String("name")]
		if id == "" {
			return nil, Errf("not_found", "unknown snapshot")
		}
		data, err := c.Store().LoadBlob(c.P, id)
		if err != nil {
			return nil, err
		}
		p, err := decodeArchiveProject(data)
		if err != nil {
			return nil, err
		}
		for _, a := range p.Assets {
			current := c.P.Asset(a.ID)
			if current == nil || current.SHA256 != a.SHA256 {
				return nil, Errf("invalid", "snapshot asset %s is missing", a.ID)
			}
		}
		p.Snapshots, p.Assets, p.Revision = c.P.Snapshots, c.P.Assets, c.P.Revision
		for k, v := range c.P.NextIDs {
			p.NextIDs[k] = max(p.NextIDs[k], v)
		}
		*c.P = *p
		return id, nil
	}})
	Register(&Command{Name: "snapshot.remove", Summary: "Forget a snapshot without deleting files", Mutates: true, UI: []string{"snapshot:remove"}, Params: []Param{name}, Run: func(c *Ctx) (any, error) {
		name := c.Args.String("name")
		if c.P.Snapshots[name] == "" {
			return nil, Errf("not_found", "unknown snapshot")
		}
		delete(c.P.Snapshots, name)
		return name, nil
	}})
}

// A user-supplied document may contain null list entries. Keep failures
// inside the decoder, before creating anything on disk.
func decodeArchiveProject(data []byte) (p *model.Project, err error) {
	defer func() {
		if recover() != nil {
			p = nil
			err = Errf("invalid", "malformed archive project")
		}
	}()
	return model.Decode(bytes.NewReader(data))
}
