package tests

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestDebugger plays the sessions in tests/debug with `cb debug --dap`, as an editor does. Such a file begins with the
// files that are on the disk, each behind a line `-- NAME --`. Behind the line `-- session --` stands what the editor asks for,
// one line behind `>` each, and below it what it is told. Use `just debugger`, and `just debugger-update` to write
// the answers anew.
//
//	> break TEXT          a breakpoint on each line of a file with that text, before the launch or while the program stands
//	> launch JSON         starts `main.cb`, or what the settings name, and goes to the first stop
//	> clear               takes all breakpoints away
//	> next, step, out     a step over a line, into a function, and out of one
//	> go                  goes on to the next stop
//	> calls               the calls that led here, without those that an editor shows pale
//	> threads
//	> variables           what the scope has where the program stands; `variables a.b` the parts of a value
//	> console TEXT        a command for LLDB
//	> disk FILE "TEXT"    the file is written anew
//	> restart
//
// What the program writes comes at the end of the session: it takes another way to the editor than the stops.
func TestDebugger(t *testing.T) {
	whole(t)
	debuggerOn(t)
	cases, err := filepath.Glob("debug/*.txt")
	if err != nil || len(cases) == 0 {
		t.Fatalf("no sessions: %v", err)
	}
	for _, path := range cases {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".txt"), func(t *testing.T) {
			t.Parallel()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(text), `"console": "integratedTerminal"`) && !letIn() {
				t.Skip("macOS lets a debugger into a program in a terminal only where somebody is at the screen, and this is a session without one")
			}
			got := debugged(t, string(text))
			if runtime.GOOS == "darwin" && strings.Contains(got, notLetIn) {
				t.Skip("macOS asked at the screen whether the debugger may into the program in the terminal, and nobody answered")
			}
			if *update && got != string(text) {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if got != string(text) {
				t.Errorf("the session goes another way now:\n%s", firstDifference(string(text), got))
			}
		})
	}
}

// notLetIn is what `cb debug` says where macOS has refused. In a session with a screen it asks there, and a machine that
// runs the tests by itself has nobody who answers.
const notLetIn = "no: macOS did not let the debugger into the program in the terminal."

// letIn reports whether the system may let a debugger into a program that an editor has started in its terminal. macOS
// asks at the screen for that, and a session over SSH has none.
func letIn() bool {
	if runtime.GOOS != "darwin" {
		return true
	}
	manager, err := exec.Command("launchctl", "managername").Output()
	return err == nil && strings.TrimSpace(string(manager)) == "Aqua"
}

// debuggerOn skips a test where the debugger's tests are not asked for, or where there is no LLDB. With
// CB_DEBUGGER=required a machine without LLDB fails.
func debuggerOn(t *testing.T) {
	t.Helper()
	mode := os.Getenv("CB_DEBUGGER")
	if mode == "" {
		t.Skip("the tests of the debugger are off; run `just debugger`")
	}
	if out, err := exec.Command(os.Getenv("CB_BIN"), "debug", "--dap").CombinedOutput(); err != nil && strings.Contains(string(out), "E0313") {
		if mode == "required" {
			t.Fatalf("there is no LLDB:\n%s", out)
		}
		t.Skip("there is no LLDB")
	}
}

// laidOut writes the files that stand in front of a line `-- MARK --` into a folder, and returns their names and what is
// behind that line.
func laidOut(t *testing.T, dir string, text string, mark string) ([]string, string) {
	t.Helper()
	head, script, is := strings.Cut(text, "-- "+mark+" --\n")
	if !is {
		t.Fatalf("there is no line `-- %s --`", mark)
	}
	header := regexp.MustCompile(`(?m)^-- (.*) --\n`)
	names, at := []string{}, header.FindAllStringSubmatchIndex(head, -1)
	for i, m := range at {
		end := len(head)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		name := head[m[2]:m[3]]
		writeIn(t, dir, name, head[m[1]:end])
		names = append(names, name)
	}
	return names, script
}

func writeIn(t *testing.T, dir string, name string, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// debugging is the side of a session that an editor has.
type debugging struct {
	t      *testing.T
	dir    string
	files  []string
	to     io.Writer
	from   chan map[string]any
	asked  int
	launch map[string]any
	breaks map[string][]int // by file
	begun  bool             // the program was launched
	// the exceptions that the program stops at, of those that the adapter offers
	filters []string
	stands  bool // it is stopped
	thread  any
	stops   []map[string]any // what has happened to the program, and was not looked at yet
	wrote   strings.Builder  // by the program
	out     strings.Builder

	beside   *exec.Cmd // the program where it runs in a terminal of the editor
	terminal strings.Builder
}

func debugged(t *testing.T, text string) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, "of the session") // where cb makes its folder: a name with spaces
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	e := &debugging{t: t, dir: filepath.Join(dir, "work"), from: make(chan map[string]any, 1000), breaks: map[string][]int{}}
	names, script := laidOut(t, e.dir, text, "session")
	e.files = names
	cmd := exec.Command(os.Getenv("CB_BIN"), "debug", "--dap")
	cmd.Dir = e.dir
	cmd.Env = append(os.Environ(), "TMPDIR="+own, "DEBUGINFOD_URLS=")
	var said strings.Builder
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	watch := time.AfterFunc(4*time.Minute, func() { cmd.Process.Kill() })
	defer watch.Stop()
	e.to = in
	go e.read(out)
	e.out.WriteString(strings.TrimSuffix(text, script))
	can := e.ask("initialize", map[string]any{"adapterID": "comeback", "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path", "supportsRunInTerminalRequest": true})
	e.filters = []string{}
	for _, filter := range each(can["exceptionBreakpointFilters"]) {
		if filter["default"] == true {
			e.filters = append(e.filters, fmt.Sprint(filter["filter"]))
		}
	}
	for _, line := range strings.Split(strings.TrimSuffix(script, "\n"), "\n") {
		say, is := strings.CutPrefix(line, "> ")
		if !is {
			if strings.HasPrefix(line, "#") {
				e.out.WriteString(line + "\n")
			}
			continue
		}
		e.out.WriteString(line + "\n")
		word, rest, _ := strings.Cut(say, " ")
		e.say(word, rest)
		if strings.Contains(e.out.String(), notLetIn) { // no program runs, so there is nothing more to ask
			e.beside.Process.Kill()
			break
		}
	}
	e.ask("disconnect", map[string]any{"terminateDebuggee": true})
	in.Close()
	for range e.from { // until the adapter is gone
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("cb debug ended with %v\n%s", err, said.String())
	}
	if said.Len() != 0 {
		t.Errorf("cb debug wrote\n%s", said.String())
	}
	if e.beside != nil {
		e.beside.Wait() // its status is that of the program
		e.wrote.WriteString(e.terminal.String())
	}
	left, _ := os.ReadDir(own)
	for _, one := range left {
		if one.Name() != "lldb" { // which the LLDB of macOS makes for itself, and leaves
			t.Errorf("the folder of the session is still there: %v", left)
			break
		}
	}
	if e.wrote.Len() != 0 {
		e.out.WriteString("The program wrote:\n")
		for _, line := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(e.wrote.String(), "\r\n", "\n"), "\n"), "\n") {
			e.line("| " + line)
		}
	}
	return e.out.String()
}

// line writes an answer, without the folder of this run.
func (e *debugging) line(text string) {
	e.out.WriteString(strings.TrimRight("  "+strings.ReplaceAll(strings.ReplaceAll(text, e.dir+"/", ""), e.dir, "the folder"), " ") + "\n")
}

// read hands on what the adapter sends. What the program writes is kept apart.
func (e *debugging) read(out io.Reader) {
	defer close(e.from)
	r := bufio.NewReader(out)
	for {
		size := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line = strings.TrimSpace(line); line == "" {
				break
			}
			if n, is := strings.CutPrefix(strings.ToLower(line), "content-length:"); is {
				size, _ = strconv.Atoi(strings.TrimSpace(n))
			}
		}
		body := make([]byte, max(size, 0))
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			e.t.Errorf("no JSON: %v\n%s", err, body)
			return
		}
		if b := objectIn(m, "body"); m["event"] == "output" && (b["category"] == "stdout" || b["category"] == "stderr") {
			if text, _ := b["output"].(string); !strings.HasPrefix(text, "error[E") {
				e.wrote.WriteString(text)
				continue
			}
		}
		e.from <- m
	}
}

func objectIn(m map[string]any, name string) map[string]any {
	out, _ := m[name].(map[string]any)
	return out
}

func each(v any) []map[string]any {
	all, _ := v.([]any)
	out := []map[string]any{}
	for _, one := range all {
		m, _ := one.(map[string]any)
		out = append(out, m)
	}
	return out
}

func numbered(v any) int {
	n, _ := v.(float64)
	return int(n)
}

// send asks for something, and returns the number of the request.
func (e *debugging) send(command string, arguments map[string]any) int {
	return e.write(map[string]any{"type": "request", "command": command, "arguments": arguments})
}

// write sends a message, and returns its number.
func (e *debugging) write(m map[string]any) int {
	e.asked++
	m["seq"] = e.asked
	body, err := json.Marshal(m)
	if err != nil {
		e.t.Fatal(err)
	}
	fmt.Fprintf(e.to, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return e.asked
}

// until reads what comes until something fits, and returns that. What the adapter says to the person is written down.
func (e *debugging) until(what string, fits func(m map[string]any) bool) map[string]any {
	e.t.Helper()
	limit := time.After(2 * time.Minute)
	for {
		select {
		case m, more := <-e.from:
			if !more {
				e.t.Fatalf("the adapter is gone, and %s has not come\n%s", what, e.out.String())
			}
			switch m["event"] {
			case "output":
				e.console(objectIn(m, "body"))
			case "stopped", "exited", "terminated":
				e.stops = append(e.stops, m)
			}
			if m["type"] == "request" && m["command"] == "runInTerminal" {
				e.inTerminal(m)
			}
			if fits(m) {
				return m
			}
		case <-limit:
			e.t.Fatalf("%s does not come\n%s", what, e.out.String())
		}
	}
}

// inTerminal starts what the adapter wants an editor to start in a terminal. It reads the file `input`, and what it writes
// is kept as what the program writes is.
func (e *debugging) inTerminal(request map[string]any) {
	e.t.Helper()
	asked := objectIn(request, "arguments")
	line, _ := asked["args"].([]any)
	words := []string{}
	for _, word := range line {
		words = append(words, fmt.Sprint(word))
	}
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Dir, _ = asked["cwd"].(string)
	for name, value := range objectIn(asked, "env") {
		cmd.Env = append(cmd.Environ(), fmt.Sprintf("%s=%v", name, value))
	}
	input, err := os.Open(filepath.Join(e.dir, "input"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer input.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, &e.terminal, &e.terminal
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	e.line("in a terminal of the editor")
	e.beside = cmd
	e.write(map[string]any{"type": "response", "request_seq": request["seq"], "success": true, "command": "runInTerminal", "body": map[string]any{"processId": cmd.Process.Pid}})
}

// console writes down what cb says in the debug console. What LLDB says there by itself has other words in each version.
func (e *debugging) console(body map[string]any) {
	text, _ := body["output"].(string)
	if body["category"] == "console" {
		return
	}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		e.line(": " + line)
	}
}

func (e *debugging) answer(number int) map[string]any {
	e.t.Helper()
	return e.until("an answer", func(m map[string]any) bool { return m["type"] == "response" && numbered(m["request_seq"]) == number })
}

func (e *debugging) ask(command string, arguments map[string]any) map[string]any {
	e.t.Helper()
	return objectIn(e.answer(e.send(command, arguments)), "body")
}

func (e *debugging) say(word string, rest string) {
	e.t.Helper()
	if !e.stands && word != "break" && word != "launch" && word != "disk" && word != "restart" && word != "panics" {
		e.t.Fatalf("the program does not stand still for `%s`\n%s", word, e.out.String())
	}
	switch word {
	case "break":
		found := false
		for _, name := range e.files {
			text, err := os.ReadFile(filepath.Join(e.dir, name))
			if err != nil || !strings.HasSuffix(name, ".cb") && !strings.HasSuffix(name, ".c") {
				continue
			}
			for i, line := range strings.Split(string(text), "\n") {
				if strings.Contains(line, rest) {
					e.breaks[name], found = append(e.breaks[name], i+1), true
				}
			}
		}
		if !found {
			e.t.Fatalf("no line has the text %q", rest)
		}
		if e.begun {
			e.setBreaks()
		}
	case "launch":
		e.launch = map[string]any{"type": "comeback", "request": "launch", "name": "a session", "program": "main.cb", "cwd": e.dir}
		if rest != "" {
			if err := json.Unmarshal([]byte(rest), &e.launch); err != nil {
				e.t.Fatalf("launch: %v", err)
			}
		}
		number := e.send("launch", e.launch)
		m := e.until("the launch", func(m map[string]any) bool {
			return m["event"] == "initialized" || m["type"] == "response" && numbered(m["request_seq"]) == number
		})
		if m["success"] == false {
			e.failed(m)
			return
		}
		e.begun = true
		e.setBreaks()
		e.ask("setExceptionBreakpoints", map[string]any{"filters": e.filters})
		e.send("configurationDone", map[string]any{})
		e.send("threads", map[string]any{}) // as VS Code does: lldb-dap has the first answer from before the start
		e.stop()
	case "clear":
		for name := range e.breaks {
			e.breaks[name] = []int{}
		}
		e.setBreaks()
	case "restart":
		number := e.send("restart", map[string]any{"arguments": e.launch})
		if m := e.answer(number); m["success"] == false {
			e.failed(m)
			return
		}
		e.setBreaks()
		e.stop()
	case "panics": // whether the program stops at them
		e.filters = []string{}
		if rest == "on" {
			e.filters = []string{"panic"}
		}
		if e.begun {
			e.ask("setExceptionBreakpoints", map[string]any{"filters": e.filters})
		}
	case "disk":
		name, text, _ := strings.Cut(rest, " ")
		plain, err := strconv.Unquote(text)
		if err != nil {
			e.t.Fatalf("disk: %v", err)
		}
		writeIn(e.t, e.dir, name, plain)
	case "next", "go", "step", "out":
		command := map[string]string{"next": "next", "go": "continue", "step": "stepIn", "out": "stepOut"}[word]
		if m := e.answer(e.send(command, map[string]any{"threadId": e.thread})); m["success"] == false {
			e.failed(m)
			return
		}
		e.stands = false
		e.stop()
	case "calls":
		for _, f := range e.frames() {
			// Where the system begins a program is no frame on each processor, and has another name on macOS.
			if f["presentationHint"] != "subtle" && f["name"] != "_start" && f["name"] != "start" {
				e.line(standsAt(f))
			}
		}
	case "threads":
		for _, t := range each(e.ask("threads", map[string]any{})["threads"]) {
			name, _ := t["name"].(string)
			if strings.HasPrefix(name, "goroutine ") { // the system's threads are as many as they are
				e.line(name)
			}
		}
	case "variables":
		e.variables(rest)
	case "console":
		shown, _ := e.ask("evaluate", map[string]any{"expression": "`" + rest, "context": "repl", "frameId": e.frame()["id"]})["result"].(string)
		for _, line := range strings.Split(strings.TrimRight(shown, "\n"), "\n") {
			e.line(regexp.MustCompile(`thread #\d+`).ReplaceAllString(line, "thread #N"))
		}
	default:
		e.t.Fatalf("no such word: %s", word)
	}
}

// failed writes down why the adapter does not do what it was asked for.
func (e *debugging) failed(m map[string]any) {
	text, _ := m["message"].(string)
	if format, is := objectIn(objectIn(m, "body"), "error")["format"].(string); is {
		text = format
	}
	e.line("no: " + text)
}

// setBreaks tells the adapter of the breakpoints, each file by itself.
func (e *debugging) setBreaks() {
	for _, name := range e.files {
		if _, has := e.breaks[name]; !has {
			continue
		}
		lines := []map[string]any{}
		for _, n := range e.breaks[name] {
			lines = append(lines, map[string]any{"line": n})
		}
		for _, b := range each(e.ask("setBreakpoints", map[string]any{"source": map[string]any{"path": filepath.Join(e.dir, name)}, "breakpoints": lines})["breakpoints"]) {
			if b["verified"] != true {
				e.line(fmt.Sprintf("no place for the breakpoint in %s: %v", name, b["message"]))
			}
		}
	}
}

// stop goes to the next stop of the program, or to its end, and writes down what it is.
func (e *debugging) stop() {
	if len(e.stops) == 0 {
		e.until("a stop", func(m map[string]any) bool { return len(e.stops) != 0 })
	}
	m := e.stops[0]
	e.stops = e.stops[1:]
	body := objectIn(m, "body")
	switch m["event"] {
	case "exited":
		e.line(fmt.Sprintf("the program ended with status %d", numbered(body["exitCode"])))
		return
	case "terminated":
		e.line("the session is over")
		return
	}
	e.stands, e.thread = true, body["threadId"]
	why, more := fmt.Sprint(body["reason"]), fmt.Sprint(body["description"])
	if why == "exception" {
		info := e.ask("exceptionInfo", map[string]any{"threadId": e.thread})
		why = fmt.Sprintf("%v: %v", info["exceptionId"], info["description"])
	} else if body["description"] != nil && why == "breakpoint" {
		why = fmt.Sprintf("breakpoint, %v", more)
	}
	e.line("stopped, " + why + ": " + standsAt(e.frame()))
}

// frames returns the calls of the thread that is looked at.
func (e *debugging) frames() []map[string]any {
	return each(e.ask("stackTrace", map[string]any{"threadId": e.thread, "startFrame": 0, "levels": 200})["stackFrames"])
}

// frame returns the one that an editor opens.
func (e *debugging) frame() map[string]any {
	all := e.frames()
	for _, f := range all {
		if f["presentationHint"] != "subtle" {
			return f
		}
	}
	if len(all) == 0 {
		e.t.Fatalf("there is no frame\n%s", e.out.String())
	}
	return all[0]
}

func standsAt(f map[string]any) string {
	name, _ := f["name"].(string)
	path, _ := objectIn(f, "source")["path"].(string)
	if strings.Contains(filepath.Base(path), "`") {
		return name // the instructions of a function without a source
	}
	if i := strings.Index(path, "/cb/"); i >= 0 {
		path = "cb:" + path[i+len("/cb/"):] // cb's own sources, in the folder of the session
	}
	return fmt.Sprintf("%s, %s:%d", name, path, numbered(f["line"]))
}

// variables writes down what a scope has, or a value, given the names that lead to it with dots between them.
func (e *debugging) variables(path string) {
	scopes := each(e.ask("scopes", map[string]any{"frameId": e.frame()["id"]})["scopes"])
	if len(scopes) == 0 {
		e.line("(no scope)")
		return
	}
	in := func(reference any) []map[string]any {
		return each(e.ask("variables", map[string]any{"variablesReference": reference})["variables"])
	}
	all := in(scopes[0]["variablesReference"])
	if path != "" {
		for _, name := range strings.Split(path, ".") {
			found := map[string]any(nil)
			for _, v := range all {
				if v["name"] == name {
					found = v
				}
			}
			if found == nil {
				e.line("there is no `" + name + "`")
				return
			}
			all = in(found["variablesReference"])
		}
	}
	for _, v := range all {
		e.line(regexp.MustCompile(`0x[0-9a-f]{6,}`).ReplaceAllString(fmt.Sprintf("%v %v = %v", v["name"], v["type"], v["value"]), "0xN"))
	}
}
