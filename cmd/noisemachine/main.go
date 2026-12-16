// Command noisemachine is an offline, all-in-one music workstation: a web UI
// and a CLI over one versioned command layer and one Go audio renderer.
package main

import (
	"os"

	"github.com/apv022/noisemachine/internal/cli"
	"github.com/apv022/noisemachine/web"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], web.FS()))
}
