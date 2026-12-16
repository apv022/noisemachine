package cli

import "os/exec"

func lookPath(n string) (string, error) { return exec.LookPath(n) }

// startDetached opens the UI in the user's browser. It runs a fixed program
// (xdg-open or open) with the server URL only; it is never given user input.
func startDetached(path string, args ...string) {
	cmd := exec.Command(path, args...)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
