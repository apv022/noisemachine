// Package score converts the same expanded events as MIDI export into
// independent voices on a constant-meter staff.
package score

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/model"
	"github.com/apv022/noisemachine/internal/render"
)

const ticks = 960

type Note struct {
	Start, End, Pitch, Voice int
	Lyric                    string
}

type Staff struct {
	Title                       string
	Num, Den, Bar, Bars, Voices int
	Notes                       []Note
}

func Build(p *model.Project, t *model.Track) (Staff, error) {
	s := Staff{Title: t.Name, Num: p.TimeSigNum, Den: p.TimeSigDen, Bar: int(math.Round(p.BeatsPerBar() * ticks))}
	if len(p.Meters) > 0 {
		return s, fmt.Errorf("score export currently uses one time signature")
	}
	events := render.TrackNotes(p, t)
	if len(events) == 0 || len(events) > 50000 {
		return s, fmt.Errorf("choose a track with 1 to 50000 notes")
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].StartBeat < events[j].StartBeat })
	var ends []int
	for _, e := range events {
		a := max(0, int(math.Round(e.StartBeat*ticks)))
		b := max(a+1, int(math.Round(e.EndBeat*ticks)))
		v := 0
		for v < len(ends) && ends[v] > a {
			v++
		}
		if v == len(ends) {
			ends = append(ends, b)
		} else {
			ends[v] = b
		}
		if v >= 64 {
			return s, fmt.Errorf("more than 64 simultaneous voices")
		}
		s.Notes = append(s.Notes, Note{a, b, e.Pitch, v, e.Lyric})
		s.Bars = max(s.Bars, (b+s.Bar-1)/s.Bar)
	}
	s.Voices = len(ends)
	if s.Bars*s.Voices > 50000 {
		return s, fmt.Errorf("too many bars for one score")
	}
	return s, nil
}

var names = []string{"C", "C", "D", "D", "E", "F", "F", "G", "G", "A", "A", "B"}

func sharp(k int) bool { return k > 0 && names[k] == names[k-1] }

func (s Staff) MusicXML() string {
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<score-partwise version="4.0"><part-list><score-part id="P1"><part-name>%s</part-name></score-part></part-list><part id="P1">`, html.EscapeString(s.Title))
	voices := make([][]Note, s.Voices)
	for _, n := range s.Notes {
		voices[n.Voice] = append(voices[n.Voice], n)
	}
	for bar := 0; bar < s.Bars; bar++ {
		a, z := bar*s.Bar, (bar+1)*s.Bar
		fmt.Fprintf(&b, `<measure number="%d">`, bar+1)
		if bar == 0 {
			fmt.Fprintf(&b, "<attributes><divisions>%d</divisions><time><beats>%d</beats><beat-type>%d</beat-type></time><clef><sign>G</sign><line>2</line></clef></attributes>", ticks, s.Num, s.Den)
		}
		for v, notes := range voices {
			if v > 0 {
				fmt.Fprintf(&b, "<backup><duration>%d</duration></backup>", s.Bar)
			}
			pos := a
			rest := func(end int) {
				if end > pos {
					fmt.Fprintf(&b, "<note><rest/><duration>%d</duration><voice>%d</voice></note>", end-pos, v+1)
				}
			}
			for len(notes) > 0 && notes[0].Start < z {
				n := notes[0]
				rest(n.Start)
				k := n.Pitch % 12
				alter := 0
				if sharp(k) {
					alter = 1
				}
				pos = min(n.End, z)
				fmt.Fprintf(&b, "<note><pitch><step>%s</step><alter>%d</alter><octave>%d</octave></pitch><duration>%d</duration>", names[k], alter, n.Pitch/12-1, pos-max(a, n.Start))
				ties := func(tag string) {
					if n.Start < a {
						fmt.Fprintf(&b, `<%s type="stop"/>`, tag)
					}
					if n.End > z {
						fmt.Fprintf(&b, `<%s type="start"/>`, tag)
					}
				}
				ties("tie")
				fmt.Fprintf(&b, "<voice>%d</voice>", v+1)
				if n.Start < a || n.End > z {
					b.WriteString("<notations>")
					ties("tied")
					b.WriteString("</notations>")
				}
				if n.Lyric != "" && n.Start >= a {
					fmt.Fprintf(&b, "<lyric><text>%s</text></lyric>", html.EscapeString(n.Lyric))
				}
				b.WriteString("</note>")
				if n.End > z {
					break
				}
				notes = notes[1:]
			}
			voices[v] = notes
			rest(z)
		}
		b.WriteString("</measure>")
	}
	b.WriteString("</part></score-partwise>")
	return b.String()
}

func (s Staff) LilyPond() string {
	var b strings.Builder
	b.WriteString("\\version \"2.24.0\"\n\\new Staff <<\n")
	for v := 0; v < s.Voices; v++ {
		fmt.Fprintf(&b, "\\new Voice { \\time %d/%d ", s.Num, s.Den)
		pos := 0
		for _, n := range s.Notes {
			if n.Voice != v {
				continue
			}
			if n.Start > pos {
				fmt.Fprintf(&b, "r1*%d/%d ", n.Start-pos, ticks*4)
			}
			k := n.Pitch % 12
			name := strings.ToLower(names[k])
			if sharp(k) {
				name += "is"
			}
			oct := n.Pitch/12 - 4
			name += strings.Repeat("'", max(0, oct)) + strings.Repeat(",", max(0, -oct))
			for pos = n.Start; pos < n.End; {
				end := min(n.End, (pos/s.Bar+1)*s.Bar)
				fmt.Fprintf(&b, "%s1*%d/%d ", name, end-pos, ticks*4)
				if end < n.End {
					b.WriteString("~ ")
				}
				pos = end
			}
		}
		b.WriteString("}\n")
	}
	b.WriteString(">>\n")
	return b.String()
}
