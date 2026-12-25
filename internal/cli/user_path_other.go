//go:build !windows

package cli

// leaveUserPath is for Windows, where the installer adds the folder of the program to the user's
// PATH in the registry. Elsewhere a line in the shell's file does that (setup.ShellProfile).
func leaveUserPath(...string) (bool, error) { return false, nil }
