// Command featcount totals the status column of docs/features/*.md.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	files, _ := filepath.Glob("docs/features/0*.md")
	sort.Strings(files)
	total := map[string]int{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		n := map[string]int{}
		for _, line := range strings.Split(string(b), "\n") {
			c := strings.Split(line, "|")
			if len(c) < 6 {
				continue
			}
			switch s := strings.TrimSpace(c[3]); s {
			case "have", "partial", "branch", "left", "out":
				n[s]++
				total[s]++
			}
		}
		fmt.Printf("%-26s have %3d  partial %3d  branch %3d  left %3d  out %3d\n", filepath.Base(f), n["have"], n["partial"], n["branch"], n["left"], n["out"])
	}
	fmt.Printf("%-26s have %3d  partial %3d  branch %3d  left %3d  out %3d\n", "total", total["have"], total["partial"], total["branch"], total["left"], total["out"])
}
