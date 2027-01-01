// Package host is the only package of the compiler that talks to the operating system.
//
// Every use of os, os/exec, runtime and runtime/debug lives here, so that the set of host services the
// compiler depends on stays small and visible. Each one must exist in comeback before the
// compiler can host itself.
package host

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
)

// CollectLess has the garbage of this process collected when its memory has grown to five times
// what was in use, and not to twice of it. A build lives for a moment, so this takes a third of its
// processor time away, for some memory. A GOGC in the environment stands.
func CollectLess() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}
}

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

// ReadInput returns what has arrived on the standard input, once there is something, and whether the input goes on. It
// waits no longer than some milliseconds and returns nothing then, or, where wait is less than 0, for as long as it
// takes. A file never makes it wait.
//
// The input is asked whether it has something, and is not told to return at once when it has not: that would hold for
// everybody who has the same socket or terminal, the standard output among them, where a text would get lost.
func ReadInput(wait int) (string, bool) {
	limit := time.Now().Add(time.Duration(wait) * time.Millisecond)
	for {
		left := time.Duration(-1)
		if wait >= 0 {
			left = max(time.Until(limit), 0)
		}
		has, _, err := arrived(0, -1, left)
		if has {
			break
		}
		if err == nil {
			return "", true
		}
		// A signal ends the wait early, and nothing is wrong then.
		if !errors.Is(err, syscall.EINTR) {
			return "", false
		}
	}
	buffer := make([]byte, 64*1024)
	n, err := os.Stdin.Read(buffer)
	return string(buffer[:n]), err == nil
}

// Milliseconds returns the time that has gone by since cb was started.
func Milliseconds() int {
	return int(time.Since(started) / time.Millisecond)
}

var started = time.Now()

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

// StdinIsDevice reports whether the standard input comes from a device, as a terminal is one, and not from a file or
// another program.
func StdinIsDevice() bool {
	info, err := os.Stdin.Stat()
	return err != nil || info.Mode()&os.ModeCharDevice != 0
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

// TooLargeError says that a file the compiler was to read is larger than it may be: a
// source larger than MaxSource.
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
	return ReadRegular(path, MaxSource)
}

// ReadRegular returns the contents of a regular file, or of a link to one, that has at
// most the given number of bytes, and refuses any other as ReadSource does.
func ReadRegular(path string, most int64) (string, error) {
	text := ""
	err := opened(path, most, func(f *os.File) error {
		data, err := io.ReadAll(io.LimitReader(f, most+1))
		if err != nil {
			return err
		}
		if int64(len(data)) > most {
			return TooLargeError{Size: int64(len(data))}
		}
		text = string(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	return text, nil
}

// CanRead returns the error that ReadSource would meet before it reads a file, which another program
// is to read.
func CanRead(path string) error {
	return opened(path, MaxSource, func(f *os.File) error { return nil })
}

// opened calls a function with a regular file, or with what a link to one leads to, that has at most
// the given number of bytes.
func opened(path string, most int64, use func(f *os.File) error) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := regular(info, most); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return err
	}
	if err := regular(info, most); err != nil {
		return err
	}
	return use(f)
}

// regular checks that what a path names is a regular file of at most that many bytes.
func regular(info os.FileInfo, most int64) error {
	mode := info.Mode()
	switch {
	case mode.IsRegular():
		if info.Size() > most {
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

// MakeDir creates a directory, and those above it that are missing.
func MakeDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

// WriteFile creates or replaces a file with the given contents.
func WriteFile(path string, text string) error {
	return os.WriteFile(path, []byte(text), 0o644)
}

// ReplaceFile creates or replaces a file of the directory dir in one step: the text goes
// into a new file beside it, whose name starts with TemporaryPrefix, and that file takes
// the name. Whoever reads the name finds the old file or the whole new one, also when
// this process is stopped halfway or another one writes the same file.
func ReplaceFile(dir string, name string, text string) error {
	f, err := os.CreateTemp(dir, TemporaryPrefix)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// RewriteFile replaces the text of a file that is there, in one step as ReplaceFile does. The file keeps
// who may read and write it, and where the path is a link, the file is replaced that it leads to.
func RewriteFile(path string, text string) error {
	real, err := RealPath(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(real), TemporaryPrefix)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Chmod(info.Mode().Perm())
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(f.Name(), real)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// TemporaryPrefix starts the name of a file that ReplaceFile has not finished.
const TemporaryPrefix = "cb-unfinished-"

// CacheDir returns the directory in which programs keep what they can make again, for
// the user who runs cb. There is none when the environment does not say where it is.
func CacheDir() (string, bool) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", false
	}
	return dir, true
}

// PrivateDir makes sure that a directory belongs to the user who runs cb and that no one
// else can write in it, and reports whether it is so. It creates the directory, and those
// above it, when they are missing. A link in its place is no such directory, and neither
// is one that others could write in until now, whose contents may be theirs.
func PrivateDir(path string) bool {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return false
	}
	// The system lets only its owner, and the administrator, set who may use a directory.
	// Setting what is set already changes nothing. For the administrator this says
	// nothing about whose the directory is.
	return os.Chmod(path, info.Mode().Perm()) == nil
}

// File is one regular file in a directory.
type File struct {
	Name    string
	Size    int64
	Changed int64 // when it was last changed, in nanoseconds since 1970
}

// FileAt returns what is known of the file a path names, or of the one a link there leads
// to.
func FileAt(path string) (File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	return File{Name: filepath.Base(path), Size: info.Size(), Changed: info.ModTime().UnixNano()}, nil
}

// ListFiles returns the regular files of a directory, sorted by name. A file that is
// removed while the directory is read is left out.
func ListFiles(path string) ([]File, error) {
	found, err := os.ReadDir(path)
	if err != nil {
		return []File{}, err
	}
	files := []File{}
	for _, e := range found {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, File{Name: e.Name(), Size: info.Size(), Changed: info.ModTime().UnixNano()})
	}
	return files, nil
}

// IsDirectory reports whether a path exists and is a directory.
func IsDirectory(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// MakeTempDir creates a new directory for temporary files and returns its full path.
func MakeTempDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	return FullPath(dir)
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
	return captured(exec.Command(program, args...))
}

// RunWithout runs a program as Run does, without the environment variables that names lists.
func RunWithout(names []string, program string, args []string) (Output, error) {
	cmd := exec.Command(program, args...)
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		left := false
		for _, n := range names {
			left = left || n == name
		}
		if !left {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	return captured(cmd)
}

// captured runs a command to its end and returns what it wrote. The command speaks English, whatever
// the language of the user is: the linker of GNU is translated, and the compiler reads what it says.
func captured(cmd *exec.Cmd) (Output, error) {
	var stdout, stderr strings.Builder
	if len(cmd.Env) == 0 {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C")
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

// RunSession runs a program as RunInherit does, one that a person speaks with for a while. The signal that the keys
// Ctrl and C send reaches both, and is meant for that program alone.
func RunSession(program string, args []string) (Output, error) {
	cmd := exec.Command(program, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return Output{}, err
	}
	// Only now: what is ignored here before is ignored by the program too.
	signal.Ignore(os.Interrupt, syscall.SIGQUIT)
	code, cause, err := finish(cmd.Wait())
	if err != nil {
		return Output{}, err
	}
	return Output{Code: code, Cause: cause}, nil
}

// RunBetween runs a program to its end that reads and writes through this process. ask is given what has arrived on the
// standard input, and whether that goes on, and returns what the program is to read, and whether more may follow. say is
// given what the program has written, and returns what the program is to read for it. The standard error is that of this
// process. When this process is told to end, it still waits for the program, whose input has ended then as a rule. One
// that goes on for long after its input has ended is stopped.
func RunBetween(program string, args []string, ask func(text string, more bool) (string, bool), say func(text string) string) (Output, error) {
	if !watches {
		return Output{}, errors.New("cb cannot watch two inputs on this system")
	}
	from, to, err := os.Pipe()
	if err != nil {
		return Output{}, err
	}
	cmd := exec.Command(program, args...)
	cmd.Stdout = to
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return Output{}, err
	}
	if err := cmd.Start(); err != nil {
		return Output{}, err
	}
	_ = to.Close()
	signal.Ignore(syscall.SIGTERM)
	buffer := make([]byte, 64*1024)
	source, answers, limit := 0, int(from.Fd()), time.Time{}
	for {
		if source < 0 && time.Now().After(limit) {
			_ = cmd.Process.Kill()
			break
		}
		asked, said, err := arrived(source, answers, 500*time.Millisecond)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			break
		}
		if asked {
			n, err := os.Stdin.Read(buffer)
			text, more := ask(string(buffer[:n]), err == nil)
			if _, err := io.WriteString(input, text); err != nil || !more {
				_ = input.Close() // it reads no more, so it is about to end
				source, limit = -1, time.Now().Add(5*time.Second)
			}
		}
		if said {
			n, err := from.Read(buffer)
			if text := say(string(buffer[:n])); text != "" {
				_, _ = io.WriteString(input, text) // one that reads no more is about to end
			}
			if err != nil {
				break
			}
		}
		if !asked && !said && err == nil {
			// What the program has started may have its output open still.
			if out, is := over(cmd.Process.Pid); is {
				return out, nil
			}
		}
	}
	code, cause, err := finish(cmd.Wait())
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

// LinkAt returns where a symbolic link leads, as it is written, and false for any other file.
func LinkAt(path string) (string, bool) {
	to, err := os.Readlink(path)
	return to, err == nil
}

// Abs returns a path as an absolute one, from the working directory.
func Abs(path string) (string, error) {
	return filepath.Abs(path)
}

// FullPath returns a path from the root of the file system on. Unlike Abs it leaves a `..` in it, which leads
// above the folder that really lies there where the element before it is a link.
func FullPath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return dir + string(filepath.Separator) + path, nil
}

// RealPath returns the path of what a path leads to, with every link on the way followed.
func RealPath(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

// WorkingDirectory returns the directory the command was started in.
func WorkingDirectory() (string, error) {
	return os.Getwd()
}
