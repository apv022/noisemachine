// Package uicov checks that every command call in the web UI names a UI id that
// the shared command layer declares for that command, so a new UI action
// cannot ship without a CLI route. It also builds the UI ↔ CLI coverage matrix.
package uicov

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/apv022/noisemachine/internal/core"
)

// Use is one place in the UI code that runs a command.
type Use struct {
	File    string
	Line    int
	UI      string
	Command string
}

var (
	reCall    = regexp.MustCompile(`\b(act|query|upload|clipSet|importWav)\(`)
	reLit     = regexp.MustCompile(`'([^']*)'`)
	reCmdName = regexp.MustCompile(`^[a-z]+(\.[a-z-]+)?$`)
	reUIID    = regexp.MustCompile(`^(key|shortcut|[a-z]+):[a-z0-9+\-]+$`)
)

// Scan reads every .js file under dir in fsys and returns the command uses and
// any call it could not map (a call whose UI id or command is not a literal).
func Scan(fsys fs.FS, dir string) (uses []Use, unmapped []string, err error) {
	ents, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".js") || e.Name() == "api.js" {
			continue
		}
		b, err := fs.ReadFile(fsys, dir+"/"+e.Name())
		if err != nil {
			return nil, nil, err
		}
		src := string(b)
		for _, m := range reCall.FindAllStringSubmatchIndex(src, -1) {
			fn := src[m[2]:m[3]]
			line := strings.Count(src[:m[0]], "\n") + 1
			if m[0] >= 9 && strings.HasPrefix(src[m[0]-9:], "function ") { // a definition
				continue
			}
			if m[0] >= 6 && (strings.HasSuffix(src[:m[0]], "const ") || strings.HasSuffix(src[:m[0]], "async ")) {
				continue
			}
			args := callArgs(src[m[1]:])
			lits := reLit.FindAllStringSubmatch(args, -1)
			var ui []string
			cmd := ""
			switch fn {
			case "act", "query":
				for _, l := range lits {
					if reCmdName.MatchString(l[1]) {
						cmd = l[1]
						break
					}
					if reUIID.MatchString(l[1]) {
						ui = append(ui, l[1])
					}
				}
			case "upload":
				for _, l := range lits {
					if l[1] == "wav" {
						cmd = "asset.import"
						break
					} else if l[1] == "nam" {
						cmd = "file.import"
						break
					} else if l[1] == "bank" {
						cmd = "sampler.import"
						break
					} else if l[1] == "fm" {
						cmd = "fm.import"
						break
					} else if l[1] == "cover" {
						cmd = "tags.cover"
						break
					} else if l[1] == "midi" {
						cmd = "midi.import"
						break
					}
					if reUIID.MatchString(l[1]) {
						ui = append(ui, l[1])
					}
				}
			case "clipSet", "importWav":
				cmd = map[string]string{"clipSet": "clip.set", "importWav": "asset.import"}[fn]
				for _, l := range lits {
					if reUIID.MatchString(l[1]) {
						ui = append(ui, l[1])
						break
					}
				}
			}
			if cmd == "" || len(ui) == 0 {
				// wrapper definitions such as `(ui, k, v) => act(ui, 'clip.set'` pass a variable on purpose
				if (fn == "act" || fn == "upload") && strings.HasPrefix(strings.TrimSpace(args), "ui,") {
					continue
				}
				unmapped = append(unmapped, fmt.Sprintf("%s:%d %s(%s", e.Name(), line, fn, trim(args)))
				continue
			}
			for _, u := range ui {
				uses = append(uses, Use{File: e.Name(), Line: line, UI: u, Command: cmd})
			}
		}
	}
	return uses, unmapped, nil
}

func callArgs(s string) string {
	depth := 1
	inStr := byte(0)
	for i := 0; i < len(s) && i < 2000; i++ {
		c := s[i]
		if inStr != 0 {
			if c == '\\' {
				i++
			} else if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			inStr = c
		case '(', '{', '[':
			depth++
		case ')', '}', ']':
			depth--
			if depth == 0 {
				return s[:i]
			}
		}
	}
	return s
}

func trim(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

// Problems compares the uses against the command manifest.
// missing: a UI call whose UI id is not declared on its command.
// unused: a declared UI id that no UI code uses.
func Problems(uses []Use) (missing, unused []string) {
	used := map[string]bool{}
	for _, u := range uses {
		c, ok := core.Lookup(u.Command)
		if !ok {
			missing = append(missing, fmt.Sprintf("%s:%d calls unknown command %s", u.File, u.Line, u.Command))
			continue
		}
		used[u.Command+" "+u.UI] = true
		if !contains(c.UI, u.UI) {
			missing = append(missing, fmt.Sprintf("%s:%d UI id %s is not declared on %s", u.File, u.Line, u.UI, u.Command))
		}
	}
	for _, c := range core.Commands() {
		for _, id := range c.UI {
			if !used[c.Name+" "+id] {
				unused = append(unused, c.Name+" "+id)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(unused)
	return
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
