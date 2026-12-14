// Package host is the only package of the compiler that talks to the operating system.
//
// Every use of os, os/exec and runtime lives here, so that the set of host services the
// compiler depends on stays small and visible. Each one must exist in comeback before the
// compiler can host itself.
package host

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

// StderrIsTerminal reports whether standard error goes to a terminal that shows colors:
// a character device, with NO_COLOR unset and TERM not set to dumb.
func StderrIsTerminal() bool {
	if value, set := os.LookupEnv("NO_COLOR"); set && value != "" {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	info, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// ReadFile returns the contents of a file.
func ReadFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// MaxSource is the size of the largest file the compiler reads as a source file or as a
// module file: 64 MiB, far above any file a person writes, and low enough that no
// folder can make the compiler run out of memory by holding one.
const MaxSource = 64 << 20

// NotRegularError says that a file the compiler was to read as a source is not a
// regular file: Kind says what it is, as "a named pipe".
type NotRegularError struct {
	Kind string
}

func (e NotRegularError) Error() string {
	return "it is " + e.Kind + ", not a regular file"
}

// TooLargeError says that a file the compiler was to read as a source is larger than
// MaxSource.
type TooLargeError struct {
	Size int64
}

func (e TooLargeError) Error() string {
	return "it is larger than a source file may be"
}

// ReadSource returns the contents of a file the compiler reads as input: a source file
// or a module file. It reads only a regular file, or a link to one, of at most MaxSource
// bytes. A device, a named pipe or a socket under such a name would make the compiler
// read without end or wait without end, and a folder from a stranger may hold one, so
// it is refused before it is opened, with a NotRegularError; a file that is too large
// is refused with a TooLargeError. What the file is, is checked again once it is open.
func ReadSource(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if err := regularSource(info); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return "", err
	}
	if err := regularSource(info); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSource+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxSource {
		return "", TooLargeError{Size: int64(len(data))}
	}
	return string(data), nil
}

// regularSource checks that what a path names may be read as a source.
func regularSource(info os.FileInfo) error {
	mode := info.Mode()
	switch {
	case mode.IsRegular():
		if info.Size() > MaxSource {
			return TooLargeError{Size: info.Size()}
		}
		return nil
	case mode.IsDir():
		return NotRegularError{Kind: "a directory"}
	case mode&os.ModeNamedPipe != 0:
		return NotRegularError{Kind: "a named pipe"}
	case mode&os.ModeSocket != 0:
		return NotRegularError{Kind: "a socket"}
	case mode&os.ModeDevice != 0:
		return NotRegularError{Kind: "a device"}
	}
	return NotRegularError{Kind: "a file of a special kind"}
}

// WriteFile creates or replaces a file with the given contents.
func WriteFile(path string, text string) error {
	return os.WriteFile(path, []byte(text), 0o644)
}

// IsDirectory reports whether a path exists and is a directory.
func IsDirectory(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// MakeTempDir creates a new directory for temporary files and returns its path.
func MakeTempDir(prefix string) (string, error) {
	return os.MkdirTemp("", prefix)
}

// RemoveAll deletes a file or a directory with everything in it.
func RemoveAll(path string) error {
	return os.RemoveAll(path)
}

// LookPath finds a program the way a shell would: a name is searched on the path, and
// a name with a directory in it is taken as it is.
func LookPath(name string) (string, bool) {
	found, err := exec.LookPath(name)
	if err != nil {
		return "", false
	}
	return found, true
}

// Output is what a finished program left behind.
type Output struct {
	Code   int // the exit code, or -1 if the program was stopped by a signal
	Stdout string
	Stderr string
	Cause  string // how the program ended, when it did not exit by itself
}

// Run runs a program to its end and captures its output. The error is set only when the
// program could not be started; a program that fails reports it through its exit code.
func Run(program string, args []string) (Output, error) {
	cmd := exec.Command(program, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	code, cause, err := finish(cmd.Run())
	if err != nil {
		return Output{}, err
	}
	return Output{Code: code, Stdout: stdout.String(), Stderr: stderr.String(), Cause: cause}, nil
}

// RunInherit runs a program to its end with the standard streams of this process, so
// that it reads and writes as if it had been started directly.
func RunInherit(program string, args []string) (Output, error) {
	cmd := exec.Command(program, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	code, cause, err := finish(cmd.Run())
	if err != nil {
		return Output{}, err
	}
	return Output{Code: code, Cause: cause}, nil
}

// finish turns the result of running a command into an exit code. A program that ran
// and failed is not an error here; one that never started is.
func finish(err error) (int, string, error) {
	if err == nil {
		return 0, "", nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() < 0 {
			return -1, exit.Error(), nil
		}
		return exit.ExitCode(), "", nil
	}
	return 0, "", err
}

// Entry is one name in a directory.
type Entry struct {
	Name string
	Dir  bool // a directory
}

// ListDir returns what a directory holds, sorted by name.
func ListDir(path string) ([]Entry, error) {
	found, err := os.ReadDir(path)
	if err != nil {
		return []Entry{}, err
	}
	entries := []Entry{}
	for _, e := range found {
		entries = append(entries, Entry{Name: e.Name(), Dir: e.IsDir()})
	}
	return entries, nil
}

// Exists reports whether a path names a file or a directory.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Abs returns a path as an absolute one, from the working directory.
func Abs(path string) (string, error) {
	return filepath.Abs(path)
}

// WorkingDirectory returns the directory the command was started in.
func WorkingDirectory() (string, error) {
	return os.Getwd()
}
