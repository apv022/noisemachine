package core

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
)

func init() {
	Register(&Command{Name: "lyrics.set", Summary: "Set timed lyrics, one beat and text per line", UI: []string{"lyrics:set"}, Mutates: true, Params: []Param{req(pStr("lines", "Lines such as 0 First line followed by a newline and 4 Second line"))}, Run: func(c *Ctx) (any, error) {
		var lines []*model.LyricLine
		for _, s := range strings.Split(c.Args.String("lines"), "\n") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			num, text, _ := strings.Cut(s, " ")
			b, err := strconv.ParseFloat(num, 64)
			text = strings.TrimSpace(text)
			if err != nil || math.IsNaN(b) || text == "" || strings.ContainsAny(text, "\r\x00") || len(lines) > 0 && b <= lines[len(lines)-1].Beat {
				return nil, Errf("invalid", "enter a beat followed by text, in increasing order")
			}
			lines = append(lines, &model.LyricLine{ID: c.P.NewID("ly"), Beat: b, Text: text})
		}
		c.P.LyricLines = lines
		return len(lines), nil
	}})
	Register(&Command{Name: "lyrics.export", Summary: "Write timed lyrics using the song tempo map", UI: []string{"lyrics:export"}, Params: []Param{req(pEnum("format", "Subtitle format", "lrc", "srt")), req(pStr("name", "Output file stem"))}, Run: func(c *Ctx) (any, error) {
		lines := c.P.LyricLines
		if len(lines) == 0 {
			return nil, Errf("invalid", "enter timed lyrics first")
		}
		format := c.Args.String("format")
		path, err := c.Store().RenderPath(c.Args.String("name") + "." + format)
		if err != nil {
			return nil, err
		}
		stamp := func(s float64) string {
			ms := int(math.Round(s * 1000))
			return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
		}
		var body strings.Builder
		tm := c.P.TempoMap()
		for i, line := range lines {
			sec := tm.Seconds(line.Beat)
			if format == "lrc" {
				cs := int(math.Round(sec * 100))
				fmt.Fprintf(&body, "[%02d:%02d.%02d]%s\n", cs/6000, cs/100%60, cs%100, line.Text)
			} else {
				end := max(tm.Seconds(c.P.SongEnd()), sec+2)
				if i+1 < len(lines) {
					end = tm.Seconds(lines[i+1].Beat)
				}
				fmt.Fprintf(&body, "%d\n%s --> %s\n%s\n\n", i+1, stamp(sec), stamp(end), line.Text)
			}
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(body.String())
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(path)
			return nil, err
		}
		return rel(c, path), nil
	}})
}
