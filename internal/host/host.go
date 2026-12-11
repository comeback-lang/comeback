// Package host is the only package of the compiler that talks to the operating system.
//
// Every use of os, os/exec and runtime lives here, so that the set of host services the
// compiler depends on stays small and visible. Each one must exist in comeback before the
// compiler can host itself.
package host

import (
	"os"
	"runtime"
)

// Args returns the command line arguments without the program name.
func Args() []string {
	args := make([]string, 0, len(os.Args))
	for i := 1; i < len(os.Args); i++ {
		args = append(args, os.Args[i])
	}
	return args
}

// Exit ends the process with the given status code.
func Exit(code int) {
	os.Exit(code)
}

// Stdout writes text to standard output. A failed write to a standard stream has no
// useful recovery, so its error is dropped on purpose.
func Stdout(text string) {
	_, _ = os.Stdout.WriteString(text)
}

// Stderr writes text to standard error. See Stdout for why the error is dropped.
func Stderr(text string) {
	_, _ = os.Stderr.WriteString(text)
}

// Getenv reports the value of an environment variable and whether it is set.
func Getenv(name string) (string, bool) {
	return os.LookupEnv(name)
}

// OS names the operating system cb was built for, in Go's spelling (linux, darwin).
func OS() string {
	return runtime.GOOS
}

// Arch names the processor architecture cb was built for, in Go's spelling (amd64, arm64).
func Arch() string {
	return runtime.GOARCH
}
