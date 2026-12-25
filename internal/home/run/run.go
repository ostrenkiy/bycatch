// Package run is the one package of the binary that starts a process, and only the command line
// imports it. The one thing it starts is the person's browser (Browse). Nothing that ships calls a
// model or a tool that items go to.
package run

import (
	"os/exec"
	"runtime"
	"time"
)

// Installed reports whether a program is on PATH. It is looked for and not started.
func Installed(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// Browse opens a page in the person's browser, with what the system has for that. It reports
// whether that was started; what the person sees is not known.
func Browse(page string) bool {
	name, args := opener(runtime.GOOS)
	if _, err := exec.LookPath(name); err != nil {
		return false
	}
	cmd := exec.Command(name, append(args, page)...)
	if cmd.Start() != nil {
		return false
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		return err == nil
	case <-time.After(3 * time.Second): // some stay as long as the browser is open
		return true
	}
}

// opener is no shell anywhere: a shell would read the & of an address as its own.
func opener(goos string) (name string, args []string) {
	switch goos {
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler"}
	case "darwin":
		return "open", nil
	}
	return "xdg-open", nil
}
