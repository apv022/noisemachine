package core

import (
	"fmt"
	"os"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/tag"
)

func init() {
	var params []Param
	fields := strings.Fields("title artist album albumArtist date genre composer lyricist producer publisher copyright isrc barcode language mood comment website")
	for _, k := range fields {
		params = append(params, pStr(k, k))
	}
	for _, k := range []string{"track", "trackTotal", "disc", "discTotal"} {
		params = append(params, pInt(k, k, 0, 99999))
	}
	params = append(params, pBool("explicit", "Explicit content"), pBool("compilation", "Compilation"), pJSON("extra", "Additional text fields"))
	Register(&Command{Name: "tags.get", UI: []string{"tags:get"}, Summary: "Read project export tags", Example: "noisemachine tags get", Run: func(c *Ctx) (any, error) {
		if c.P.Tags == nil {
			return model.Tags{}, nil
		}
		return c.P.Tags, nil
	}})
	Register(&Command{Name: "tags.set", UI: []string{"tags:set"}, Summary: "Update project export tags", Example: "noisemachine tags set --title Song --artist Artist", Mutates: true, Params: params, Run: func(c *Ctx) (any, error) {
		if c.P.Tags == nil {
			c.P.Tags = &model.Tags{}
		}
		t := c.P.Tags
		vals := []*string{&t.Title, &t.Artist, &t.Album, &t.AlbumArtist, &t.Date, &t.Genre, &t.Composer, &t.Lyricist, &t.Producer, &t.Publisher, &t.Copyright, &t.ISRC, &t.Barcode, &t.Language, &t.Mood, &t.Comment, &t.Website}
		for i, k := range fields {
			if c.Args.Has(k) {
				*vals[i] = c.Args.String(k)
			}
		}
		for key, v := range map[string]*int{"track": &t.Track, "trackTotal": &t.TrackTotal, "disc": &t.Disc, "discTotal": &t.DiscTotal} {
			if c.Args.Has(key) {
				*v = c.Args.Int(key)
			}
		}
		if c.Args.Has("explicit") {
			t.Explicit = c.Args.Bool("explicit")
		}
		if c.Args.Has("compilation") {
			t.Compilation = c.Args.Bool("compilation")
		}
		if c.Args.Has("extra") {
			if err := c.Args.Decode("extra", &t.Extra); err != nil {
				return nil, err
			}
		}
		if _, err := tag.Build(c.P, nil); err != nil {
			return nil, Errf("invalid", "%v", err)
		}
		return t, nil
	}})
	Register(&Command{Name: "tags.clear", UI: []string{"tags:clear"}, Summary: "Remove export tags without deleting artwork assets", Mutates: true, Example: "noisemachine tags clear", Run: func(c *Ctx) (any, error) { c.P.Tags = nil; return model.Tags{}, nil }})
	Register(&Command{Name: "tags.cover", UI: []string{"tags:cover", "tags:uncover"}, Summary: "Set a JPEG or PNG cover, omit path and asset to remove", Mutates: true, Example: "noisemachine tags cover --path cover.jpg", Params: []Param{pPath("path", "JPEG or PNG"), pID("asset", "Imported picture asset")}, Run: func(c *Ctx) (any, error) {
		if c.Args.Has("path") && c.Args.Has("asset") {
			return nil, Errf("invalid", "choose either a path or an asset")
		}
		if c.P.Tags == nil {
			c.P.Tags = &model.Tags{}
		}
		id := c.Args.String("asset")
		if c.Args.Has("path") {
			path, err := resolveInput(c, c.Args.String("path"), 4<<20, ".png", ".jpg", ".jpeg")
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if _, err = tag.Build(c.P, data); err != nil || len(data) == 0 {
				return nil, Errf("invalid", "use a JPEG or PNG cover up to 4 MiB")
			}
			asset, err := c.Store().ImportBlob(c.P, data, "Cover", "")
			if err != nil {
				return nil, err
			}
			id = asset.Asset.ID
		}
		c.P.Tags.Cover = id
		if _, err := projectMetadata(c); err != nil {
			return nil, Errf("invalid", "%v", err)
		}
		return c.P.Tags, nil
	}})
	Register(&Command{Name: "tags.check", Summary: "Check project metadata and cover before export", Example: "noisemachine tags check", Run: func(c *Ctx) (any, error) {
		m, err := projectMetadata(c)
		if err != nil {
			return nil, err
		}
		if c.P.Tags == nil || c.P.Tags.Title == "" {
			c.Warn("missing title")
		}
		if c.P.Tags == nil || c.P.Tags.Artist == "" {
			c.Warn("missing artist")
		}
		return map[string]any{"fields": len(m.Fields), "cover": m.MIME}, nil
	}})
}

func projectMetadata(c *Ctx) (tag.Metadata, error) {
	var data []byte
	if t := c.P.Tags; t != nil && t.Cover != "" {
		a := c.P.Asset(t.Cover)
		if a == nil || a.Kind != "blob" {
			return tag.Metadata{}, fmt.Errorf("choose a picture asset")
		}
		var err error
		data, err = c.Store().LoadBlob(c.P, t.Cover)
		if err != nil {
			return tag.Metadata{}, err
		}
		if len(data) == 0 {
			return tag.Metadata{}, fmt.Errorf("empty cover")
		}
	}
	return tag.Build(c.P, data)
}
