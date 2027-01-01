// Package debug runs a program under the debugger LLDB: `cb debug` in a terminal, and `cb debug --dap` for an editor.
//
// cb builds the program into a folder of its own, puts beside it what LLDB needs to know of comeback (the package `lldb`)
// and the sources of the packages that cb holds, and starts LLDB. The folder goes when the session ends.
package debug

import (
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/lldb"
)

// session is the folder of one program that is debugged.
type session struct {
	dir     string
	program string    // the executable
	shown   string    // the file that tells LLDB how values and goroutines are shown
	sources []mapping // where the files of the program lie
}

// mapping says in which folder the files lie that the program knows under another one.
type mapping struct {
	from string
	to   string
}

// begin builds a program for the debugger. It returns what the build had to say, and whether the program is there.
func begin(opts build.Options) (session, string, bool) {
	dir, err := host.MakeTempDir("cb-debug-")
	if err != nil {
		return session{}, "cb debug: cannot create a directory for temporary files: " + err.Error() + "\n", false
	}
	s := session{dir: dir, program: filepath.Join(dir, "bin", build.DefaultOutput(opts.Source)), shown: filepath.Join(dir, lldb.Name)}
	said, ok := "", false
	if err := host.MakeDir(filepath.Dir(s.program)); err != nil {
		said = "cb debug: cannot create a directory for the program: " + err.Error() + "\n"
	} else if err := host.WriteFile(s.shown, lldb.Text()); err != nil {
		said = "cb debug: cannot write what the debugger reads: " + err.Error() + "\n"
	} else {
		s, said, ok = s.built(opts)
	}
	if !ok {
		return session{}, said + s.end(), false
	}
	return s, said, true
}

// built builds the program, once more when it was there already, and lays out the sources that no disk has.
func (s session) built(opts build.Options) (session, string, bool) {
	opts.Output, opts.EmitLL, opts.EmitMIR, opts.Manifest = s.program, false, false, ""
	known, said, ok := build.ForDebugger(opts)
	if !ok {
		return s, said, false
	}
	sources, problem := s.laidOut(known.Held)
	if problem != "" {
		return s, said + problem, false
	}
	sources = append(sources, mapping{from: ".", to: known.Root})
	s.sources = sources
	return s, said, true
}

// laidOut writes the files that only cb has into the folder of the session.
func (s session) laidOut(held []source.File) ([]mapping, string) {
	folders, out := map[string]bool{}, []mapping{}
	for _, f := range held {
		name := strings.TrimPrefix(path.Clean(f.Path), "cb:")
		to := filepath.Join(s.dir, "cb", filepath.FromSlash(name))
		if err := host.MakeDir(filepath.Dir(to)); err != nil {
			return []mapping{}, "cb debug: cannot create a directory for the sources of cb: " + err.Error() + "\n"
		}
		if err := host.WriteFile(to, f.Text); err != nil {
			return []mapping{}, "cb debug: cannot write the sources of cb: " + err.Error() + "\n"
		}
		from := "./cb:" + path.Dir(name)
		if !folders[from] {
			folders[from] = true
			out = append(out, mapping{from: from, to: filepath.Dir(to)})
		}
	}
	// A longer name comes first: what is below a folder that is named too has a place of its own.
	sort.SliceStable(out, func(i int, j int) bool { return len(out[i].from) > len(out[j].from) })
	return out, ""
}

// end takes the folder away, and returns what went wrong.
func (s session) end() string {
	if err := host.RemoveAll(s.dir); err != nil {
		return "cb debug: cannot remove the temporary directory " + s.dir + ": " + err.Error() + "\n"
	}
	return ""
}

// commands returns what LLDB is told before it loads the program.
func (s session) commands() []string {
	sources := "settings set target.source-map"
	for _, m := range s.sources {
		sources += " " + quoted(m.from) + " " + quoted(m.to)
	}
	return []string{sources, "command script import " + quoted(s.shown)}
}

// inOneLine has LLDB show a struct in one line too, for an editor, which shows the line until somebody opens the struct. In a
// terminal all of it stands there anyway.
const inOneLine = "type summary add -w comeback -e -p -F comeback.summary --recognizer-function comeback.struct"

// threadNames has an editor name a goroutine together with what it does.
const threadNames = "${script.thread:comeback.named}"

// goesOn has LLDB not stop where a panic is raised. The stop has this name in the file that LLDB reads.
const goesOn = "breakpoint disable panic"

// atEntry has LLDB stop once, where the function `main` of the program begins.
const atEntry = "breakpoint set --one-shot true --name main.main --breakpoint-name entry"

// quoted returns a text as one word of a command of LLDB.
func quoted(text string) string {
	return "\"" + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(text, "\\", "\\\\"), "\"", "\\\""), "`", "\\`") + "\""
}

// welcome says how a session begins, to somebody who has not used LLDB before.
const welcome = "cb debug: `b main.main` stops where the program begins, `run` starts it, `v` shows the variables, and `quit` ends\n"

// scripted lays out the commands that come from a file or another program, and returns the file that has LLDB carry them
// out, one after the other. Nobody waits there until the program has stopped before he writes the next one, and LLDB
// would hand them to the program that runs.
func (s session) scripted() (string, string) {
	all, more := "", true
	for more {
		text := ""
		text, more = host.ReadInput(-1)
		all += text
	}
	commands, then := filepath.Join(s.dir, "commands"), filepath.Join(s.dir, "then")
	err := host.WriteFile(commands, all)
	if err == nil {
		err = host.WriteFile(then, "command source --stop-on-error false --stop-on-continue false --silent-run false "+quoted(commands)+"\n")
	}
	if err != nil {
		return "", "cb debug: cannot write what the debugger reads: " + err.Error() + "\n"
	}
	return then, ""
}

// Terminal builds a program and starts LLDB with it in the terminal. It returns the status of LLDB, and a text for
// standard error.
func Terminal(opts build.Options, args []string) (int, string) {
	program, diags := toolchain.FindLLDB(false)
	if len(diags) > 0 {
		return 1, build.Report(source.New(opts.Source, ""), diags, opts)
	}
	s, said, ok := begin(opts)
	if !ok {
		return 1, said
	}
	first := filepath.Join(s.dir, "first")
	if err := host.WriteFile(first, strings.Join(s.commands(), "\n")+"\n"); err != nil {
		return 1, said + "cb debug: cannot write what the debugger reads: " + err.Error() + "\n" + s.end()
	}
	words := []string{"--source-quietly", "--source-before-file", first}
	if host.StdinIsDevice() {
		host.Stderr(said + welcome)
	} else {
		host.Stderr(said)
		then, problem := s.scripted()
		if problem != "" {
			return 1, problem + s.end()
		}
		words = append(words, "--source", then)
	}
	words = append(words, "--", s.program)
	words = append(words, args...)
	out, err := host.RunSession(program, words)
	said = s.end()
	switch {
	case err != nil:
		return 1, "cb debug: the program was built but `" + program + "` could not be started: " + err.Error() + "\n" + said
	case out.Code < 0:
		return 1, "cb debug: LLDB was stopped before it finished: " + out.Cause + "\n" + said
	}
	return out.Code, said
}
