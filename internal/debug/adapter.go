package debug

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/internal/wire"
)

// An editor speaks with a debugger through a program, the adapter, and the Debug Adapter Protocol. That of LLDB is called
// lldb-dap. cb stands between the two and hands on nearly all of what they say. The editor names a package, which cb
// builds, and lldb-dap is told of the executable. And lldb-dap knows of the exceptions of C++, where a program of comeback
// has panics: cb offers the editor to stop at those, and has a stop at one shown as an exception.

// adapter is the state between the two.
type adapter struct {
	arrived string     // the bytes of the editor that are no whole message yet
	session session    // the program that is debugged
	begun   bool       // there is one
	asked   json.Value // what the editor said of it
	left    bool       // the editor has said that it ends, or is gone
	sent    int        // how many messages cb has sent by itself
	passes  bool       // the program is not to stop at a panic
	coming  string     // the bytes of lldb-dap that are no whole message yet
	first   string     // the request that cb makes to lldb-dap by itself in front of that of the editor
	command string     // and the one behind it
	own     int        // how many of them there were
	stood   bool       // the program has stopped once
	listed  bool       // the editor has asked for the threads
	zero    bool       // the editor gave its first request the number 0
	raised  raised
	// A stop that the editor has not heard of yet, and the number of the request that asks LLDB for the reason.
	held  json.Value
	holds int
	reply string // what lldb-dap is told next
}

// raised is the panic, or the fatal error, that the program stopped at last. It has no kind where that was something else.
type raised struct {
	thread string
	kind   string
	says   string
}

// ours is the number of the first request that cb makes by itself. No editor comes as far.
const ours = 1 << 30

// settings reads what stands on a command line of cb: the flags, and the package. It says what is wrong with it.
type settings = func(args []string) (build.Options, string)

// Serve speaks with an editor over the standard input and output until one of both has had enough. flags has those that
// cb was started with, which hold for every program that the editor names.
func Serve(flags []string, read settings) int {
	program, diags := toolchain.FindLLDB(true)
	if len(diags) > 0 {
		why := build.Report(source.New("", ""), diags, build.Options{})
		host.Stderr(why)
		refuseAll(why)
		return 1
	}
	a := adapter{}
	out, err := host.RunBetween(program, []string{}, func(text string, more bool) (string, bool) { return a.next(text, more, flags, read) }, a.said)
	said := ""
	if a.begun {
		said = a.session.end()
	}
	switch {
	case err != nil:
		said = "cb debug: `" + program + "` could not be started: " + err.Error() + "\n" + said
		refuseAll(said)
	case a.left:
		// Nobody is there any more who would want to know how lldb-dap has ended. Older versions crash then.
		host.Stderr(said)
		return 0
	case out.Code < 0:
		said = "cb debug: lldb-dap was stopped before it finished: " + out.Cause + "\n" + said
	}
	host.Stderr(said)
	if err != nil || out.Code < 0 {
		return 1
	}
	return out.Code
}

// next takes what comes from the editor, and returns what lldb-dap is told and whether more may follow.
func (a *adapter) next(text string, more bool, flags []string, read settings) (string, bool) {
	a.arrived += text
	a.left = a.left || !more
	out := ""
	for {
		body, rest, how := wire.Cut(a.arrived)
		if how == wire.Partly {
			return out, !a.left
		}
		if how == wire.Broken {
			host.Stderr("cb debug: what arrives on the standard input is no message of the debug adapter protocol; an editor starts `cb debug --dap` by itself\n")
			return out, false
		}
		a.arrived = rest
		told := a.told(body, flags, read)
		if a.first != "" {
			out += wire.Framed(a.first)
			a.first = ""
		}
		if told != "" {
			out += wire.Framed(a.counted(told))
		}
		if a.command != "" {
			out += wire.Framed(a.command)
			a.command = ""
		}
	}
}

// told returns what lldb-dap is told where the editor sent a message, or nothing where cb has answered by itself.
func (a *adapter) told(body string, flags []string, read settings) string {
	m, err := json.Parse(body)
	if err != nil || m.Get("type").Text != "request" {
		return body
	}
	a.zero = a.zero || m.Get("seq").Text == "0"
	switch m.Get("command").Text {
	case "launch":
		asked := m.Get("arguments")
		ready, why := a.launch(asked, flags, read)
		if why != "" {
			a.refuse(m, why)
			return ""
		}
		a.asked = asked
		return replaced(m, "arguments", ready).Write()
	case "restart":
		// The same program again, built anew: its files may have changed. An editor sends the settings of the launch
		// along when it has changed them.
		if !a.begun {
			return body
		}
		asked := m.At("arguments", "arguments")
		if asked.Kind != json.Object {
			asked = a.asked
		}
		ready, why := a.launch(asked, flags, read)
		if why != "" {
			a.refuse(m, why)
			return ""
		}
		a.asked = asked
		return replaced(m, "arguments", json.New().With("arguments", ready)).Write()
	case "threads":
		// The first time lldb-dap says which threads there were when the program was started. An editor that asks at the
		// first stop, as Helix does, would hear of those.
		if a.stood && !a.listed {
			a.first = a.request("threads", json.New())
		}
		a.listed = true
	case "setExceptionBreakpoints":
		return a.stopsAt(m)
	case "exceptionInfo":
		if a.raised.kind != "" && m.At("arguments", "threadId").Write() == a.raised.thread {
			a.answer(m, json.New().With("exceptionId", json.Str(a.raised.kind)).With("description", json.Str(a.raised.says)).With("breakMode", json.Str("always")))
			return ""
		}
	case "setBreakpoints", "setFunctionBreakpoints":
		if !a.asked.Get("noDebug").True {
			return body
		}
		// The program runs without being debugged, and lldb-dap would stop it all the same.
		none := []json.Value{}
		for range m.At("arguments", "breakpoints").Items {
			none = append(none, json.New().With("verified", json.Flag(false)))
		}
		a.answer(m, json.New().With("breakpoints", json.List(none)))
		return ""
	case "disconnect":
		a.left = true
	}
	return body
}

// counted returns a message of the editor with the number that lldb-dap gets. The protocol counts from 1, and lldb-dap
// does not answer a request with the number 0, which Helix begins with.
func (a *adapter) counted(body string) string {
	m, err := json.Parse(body)
	n, is := m.Get("seq").Int()
	if !a.zero || err != nil || !is {
		return body
	}
	return replaced(m, "seq", json.Int(n+1)).Write()
}

// launch builds the program that an editor wants to run, and returns what lldb-dap is told of it, or why there is none.
func (a *adapter) launch(asked json.Value, flags []string, read settings) (json.Value, string) {
	line := []string{}
	line = append(line, flags...)
	for _, flag := range asked.Get("buildFlags").Items {
		line = append(line, flag.Text)
	}
	program := asked.Get("program").Text
	if program == "" {
		program = "."
	}
	if folder := asked.Get("cwd").Text; folder != "" && !filepath.IsAbs(program) {
		program = filepath.Join(folder, program)
	}
	line = append(line, program)
	opts, problem := read(line)
	if problem == "" && strings.HasSuffix(program, build.Extension) {
		// An editor names the file that is open, which stands for the program that it belongs to.
		if whole := load.Together(opts.Texts, program, target.Or(opts.Target)); len(whole) == 1 {
			opts.Source = whole[0]
		}
	}
	if problem != "" {
		return json.Value{}, problem
	}
	opts.JSON, opts.Color = false, false
	said, ok := "", false
	if a.begun {
		a.session, said, ok = a.session.built(opts)
	} else {
		a.session, said, ok = begin(opts)
		a.begun = ok
	}
	if said != "" {
		a.tell(said, !ok)
	}
	if !ok {
		return json.Value{}, "`" + filepath.Base(program) + "` was not built: the debug console says why"
	}
	return a.ready(asked), ""
}

// ready returns the settings of a launch as lldb-dap wants them.
func (a *adapter) ready(asked json.Value) json.Value {
	out := json.New()
	for i, name := range asked.Names {
		switch name {
		case "program", "buildFlags", "stopOnEntry", "initCommands", "sourceMap":
			// They are written below.
		default:
			out = out.With(name, asked.Items[i])
		}
	}
	first := []json.Value{}
	for _, c := range a.session.commands() {
		first = append(first, json.Str(c))
	}
	first = append(first, json.Str(inOneLine))
	if a.passes || asked.Get("noDebug").True {
		first = append(first, json.Str(goesOn))
	}
	if asked.Get("stopOnEntry").True {
		first = append(first, json.Str(atEntry)) // where lldb-dap would stop, nothing of the program has run
	}
	switch asked.Get("console").Text {
	case "integratedTerminal", "externalTerminal":
		out = out.With("runInTerminal", json.Flag(true)) // as an older lldb-dap calls it
	}
	first = append(first, asked.Get("initCommands").Items...)
	if asked.Get("customThreadFormat").Kind == json.Missing {
		out = out.With("customThreadFormat", json.Str(threadNames))
	}
	out = out.With("program", json.Str(a.session.program)).With("initCommands", json.List(first))
	// lldb-dap would put the folders of the editor in the place of those that the commands have named.
	if more := asked.Get("sourceMap"); more.Kind != json.Missing {
		folders := []json.Value{}
		for _, m := range a.session.sources {
			folders = append(folders, json.Strings([]string{m.from, m.to}))
		}
		if more.Kind == json.Object {
			for i, from := range more.Names {
				folders = append(folders, json.Strings([]string{from, more.Items[i].Text}))
			}
		}
		folders = append(folders, moreFolders(more)...)
		out = out.With("sourceMap", json.List(folders))
	}
	return out
}

// moreFolders returns the pairs of folders in a setting that is written as a list.
func moreFolders(setting json.Value) []json.Value {
	if setting.Kind != json.Array {
		return []json.Value{}
	}
	return setting.Items
}

// replaced returns an object with another value under one of its names.
func replaced(v json.Value, name string, item json.Value) json.Value {
	out := json.New()
	for i, n := range v.Names {
		if n != name {
			out = out.With(n, v.Items[i])
		}
	}
	return out.With(name, item)
}

// stopsAt takes from an editor at which exceptions the program stops, and returns what lldb-dap is told: whether that is
// so at a panic is the business of cb, which has LLDB stop there by a breakpoint.
func (a *adapter) stopsAt(m json.Value) string {
	asked, panics := m.Get("arguments"), false
	for _, name := range []string{"filters", "filterOptions"} {
		kept := []json.Value{}
		for _, filter := range asked.Get(name).Items {
			if filter.Text == panicFilter || filter.Get("filterId").Text == panicFilter {
				panics = true
				continue
			}
			kept = append(kept, filter)
		}
		if asked.Get(name).Kind == json.Array {
			asked = replaced(asked, name, json.List(kept))
		}
	}
	out := replaced(m, "arguments", asked).Write()
	if a.passes == !panics || a.asked.Get("noDebug").True {
		return out
	}
	a.passes = !panics
	if !a.begun {
		return out // the program will be told when it is there
	}
	command := "breakpoint enable panic"
	if a.passes {
		command = goesOn
	}
	a.command = a.commanded(command)
	return out
}

// commanded returns the request that has LLDB carry out a command.
func (a *adapter) commanded(command string) string {
	mark := "`"
	if set := a.asked.Get("commandEscapePrefix"); set.Kind == json.String {
		mark = set.Text
	}
	return a.request("evaluate", json.New().With("expression", json.Str(mark+command)).With("context", json.Str("repl")))
}

// request returns a request that cb makes by itself. Its answer does not reach the editor: see shown.
func (a *adapter) request(command string, arguments json.Value) string {
	a.own++
	return json.New().With("seq", json.Int(ours+a.own)).With("type", json.Str("request")).With("command", json.Str(command)).With("arguments", arguments).Write()
}

// ---- What lldb-dap says

// panicFilter is the name that the stop at a panic has among the exceptions that an editor can choose from.
const panicFilter = "panic"

// said hands on what lldb-dap says, and returns what it is told for it.
func (a *adapter) said(text string) string {
	a.coming += text
	a.reply = ""
	for {
		body, rest, how := wire.Cut(a.coming)
		switch how {
		case wire.Partly:
			return a.reply
		case wire.Broken:
			host.Stdout(a.coming) // the editor sees that it is no message
			a.coming = ""
			return a.reply
		}
		a.coming = rest
		told := a.shown(body)
		if told == "" {
			continue
		}
		if m, err := json.Parse(told); a.zero && err == nil {
			if n, is := m.Get("request_seq").Int(); is {
				told = replaced(m, "request_seq", json.Int(n-1)).Write() // see counted
			}
		}
		host.Stdout(wire.Framed(told))
	}
}

// shown returns what the editor gets of a message of lldb-dap, or nothing for an answer that cb has asked for by itself.
// Nearly every message goes on as it is, and is not even read.
func (a *adapter) shown(body string) string {
	read := a.own > 0 && strings.Contains(body, `"evaluate"`)
	for _, word := range []string{`"stopped"`, `"exceptionBreakpointFilters"`, `"subtle"`, `"threads"`, notAttached} {
		read = read || strings.Contains(body, word)
	}
	if !read {
		return body
	}
	m, err := json.Parse(body)
	if err != nil {
		return body
	}
	switch {
	case m.Get("type").Text == "response" && m.Get("command").Text == "initialize":
		filter := json.New().With("filter", json.Str(panicFilter)).With("label", json.Str("Panics")).With("default", json.Flag(true)).
			With("description", json.Str("Stop where a panic is raised, or a fatal error, before anything of the function is left"))
		can := replaced(m.Get("body"), "exceptionBreakpointFilters", json.List([]json.Value{filter}))
		return replaced(m, "body", replaced(can, "supportsExceptionInfoRequest", json.Flag(true))).Write()
	case m.Get("command").Text == "launch" && host.OS() == "darwin":
		return notLetIn(m).Write()
	case m.Get("type").Text == "response" && m.Get("command").Text == "stackTrace":
		return replaced(m, "body", behind(m.Get("body"))).Write()
	case m.Get("type").Text == "response":
		if n, is := m.Get("request_seq").Int(); is && n > ours {
			if n != a.holds {
				return ""
			}
			a.holds = 0
			return replaced(a.held, "body", a.stopped(a.held.Get("body"), m.At("body", "result").Text)).Write()
		}
		if m.Get("command").Text == "threads" {
			return replaced(m, "body", goroutinesFirst(m.Get("body"))).Write()
		}
	case m.Get("event").Text == "stopped":
		// LLDB before version 23 describes a panic as any other breakpoint, and the commands that a person writes may be
		// about another goroutine there than the one that has stopped: the command sees to both.
		a.reply += wire.Framed(a.commanded("reason " + m.At("body", "threadId").Write()))
		a.held, a.holds = m, ours+a.own
		return ""
	}
	return body
}

// notAttached is what lldb-dap says where it could not take over the program that the editor has started in a terminal.
const notAttached = "Failed to attach to the target process"

// notLetIn words the answer to a launch for macOS, where lldb-dap says of a program in a terminal that its time has run
// out, and not why.
func notLetIn(m json.Value) json.Value {
	if m.Get("success").True || !strings.Contains(m.Write(), notAttached) {
		return m
	}
	why := "macOS did not let the debugger into the program in the terminal. It asks for that at the screen, so it refuses in a session without one, as over SSH. " +
		"With `\"console\": \"internalConsole\"` the program runs without a terminal, and the debugger starts it by itself"
	wrong := json.New().With("id", json.Int(1)).With("format", json.Str(why)).With("showUser", json.Flag(true))
	return replaced(replaced(m, "message", json.Str(why)), "body", json.New().With("error", wrong))
}

// goroutinesFirst returns the list of the threads with the goroutines in front of the threads that run none.
func goroutinesFirst(body json.Value) json.Value {
	first, others := []json.Value{}, []json.Value{}
	for _, thread := range body.Get("threads").Items {
		if strings.HasPrefix(thread.Get("name").Text, "goroutine ") {
			first = append(first, thread)
			continue
		}
		others = append(others, thread)
	}
	first = append(first, others...)
	return replaced(body, "threads", json.List(first))
}

// behind returns the calls of a goroutine with the sources of those that LLDB hides marked as well. An editor shows an
// exception at the first call whose source is not.
func behind(body json.Value) json.Value {
	frames := []json.Value{}
	for _, frame := range body.Get("stackFrames").Items {
		if frame.Get("presentationHint").Text == "subtle" && frame.Get("source").Kind == json.Object {
			frame = replaced(frame, "source", replaced(frame.Get("source"), "presentationHint", json.Str("deemphasize")))
		}
		frames = append(frames, frame)
	}
	return replaced(body, "stackFrames", json.List(frames))
}

// stopped returns what the editor is told of a stop, and of the reason that LLDB gives for it. A panic is shown as an
// exception, and a breakpoint without the number that LLDB gives it, which no editor shows.
func (a *adapter) stopped(body json.Value, why string) json.Value {
	first, step := !a.stood, false
	a.raised, a.stood = raised{}, true
	if body.Get("reason").Text != "breakpoint" {
		return body
	}
	for _, line := range strings.Split(why, "\n") { // some versions of lldb-dap write the command too
		step = step || line == "step"
		for _, kind := range []string{"panic", "fatal error"} {
			if what, is := strings.CutPrefix(line, kind); is {
				a.raised = raised{thread: body.Get("threadId").Write(), kind: kind, says: strings.TrimPrefix(what, ": ")}
				return replaced(replaced(replaced(body, "reason", json.Str("exception")), "description", json.Str(kind)), "text", json.Str(a.raised.says))
			}
		}
	}
	out := json.New()
	for i, name := range body.Names {
		if name != "description" && name != "text" {
			out = out.With(name, body.Items[i])
		}
	}
	switch {
	case first && a.asked.Get("stopOnEntry").True:
		return replaced(out, "reason", json.Str("entry"))
	case step:
		return replaced(out, "reason", json.Str("step"))
	}
	return out
}

// ---- What cb says to the editor by itself

// tell shows a text in the console of the editor.
func (a *adapter) tell(text string, wrong bool) {
	kind := "console"
	if wrong {
		kind = "stderr"
	}
	body := json.New().With("category", json.Str(kind)).With("output", json.Str(text))
	a.send(json.New().With("type", json.Str("event")).With("event", json.Str("output")).With("body", body))
}

// answer answers a request in the place of lldb-dap.
func (a *adapter) answer(request json.Value, body json.Value) {
	a.send(json.New().With("type", json.Str("response")).With("request_seq", request.Get("seq")).With("success", json.Flag(true)).
		With("command", request.Get("command")).With("body", body))
}

// refuse answers a request with what is wrong.
func (a *adapter) refuse(request json.Value, why string) {
	wrong := json.New().With("id", json.Int(1)).With("format", json.Str(why)).With("showUser", json.Flag(true))
	a.send(json.New().With("type", json.Str("response")).With("request_seq", request.Get("seq")).With("success", json.Flag(false)).
		With("command", request.Get("command")).With("message", json.Str(why)).With("body", json.New().With("error", wrong)))
}

func (a *adapter) send(m json.Value) {
	a.sent++
	host.Stdout(wire.Framed(m.With("seq", json.Int(a.sent)).Write()))
}

// refuseAll answers the first request of an editor where there is no debugger to hand it to, so that the editor shows why.
func refuseAll(why string) {
	a := adapter{}
	for more := true; more; {
		text := ""
		text, more = host.ReadInput(-1)
		a.arrived += text
		body, _, how := wire.Cut(a.arrived)
		if how == wire.Partly {
			continue
		}
		if m, err := json.Parse(body); how == wire.Whole && err == nil {
			a.refuse(m, strings.TrimSpace(why))
		}
		return
	}
}
