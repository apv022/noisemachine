package score

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/apv022/noisemachine/internal/model"
)

func TestVoicesTiesAndLyrics(t *testing.T) {
	p := model.New("Score")
	track := &model.Track{Name: "Piano & vox", Kind: "instrument", Clips: []*model.Clip{{ID: "c1", Kind: "midi", Length: 8, Notes: []*model.Note{{ID: "n1", Pitch: 61, Start: 3, Length: 2, Velocity: .8, Lyric: "a & b"}, {ID: "n2", Pitch: 65, Start: 3, Length: 1, Velocity: .8}}}}}
	s, err := Build(p, track)
	if err != nil {
		t.Fatal(err)
	}
	if s.Bars != 2 || s.Voices != 2 {
		t.Fatal(s)
	}
	body := s.MusicXML()
	var doc struct {
		XMLName xml.Name `xml:"score-partwise"`
	}
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `<tie type="stop"/>`) || strings.Count(body, "a &amp; b") != 1 || !strings.Contains(body, "<backup>") {
		t.Fatal(body)
	}
	if !strings.Contains(s.LilyPond(), "cis'1*960/3840 ~") {
		t.Fatal(s.LilyPond())
	}
}
