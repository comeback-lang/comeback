package debug

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/wire"
)

// heard returns the messages that the editor gets while f runs.
func heard(t *testing.T, f func()) []string {
	t.Helper()
	from, to, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	keep := os.Stdout
	os.Stdout = to
	f()
	os.Stdout = keep
	_ = to.Close()
	text, err := io.ReadAll(from)
	if err != nil {
		t.Fatal(err)
	}
	return messages(t, string(text))
}

// messages takes some messages apart.
func messages(t *testing.T, text string) []string {
	t.Helper()
	out := []string{}
	for text != "" {
		one, rest, how := wire.Cut(text)
		if how != wire.Whole {
			t.Fatalf("%q is no message", text)
		}
		out, text = append(out, one), rest
	}
	return out
}

// nothing reads no command line: these tests launch no program.
func nothing([]string) (build.Options, string) { return build.Options{}, "no program" }

// told returns what lldb-dap gets for a message of the editor.
func told(t *testing.T, a *adapter, text string) []string {
	t.Helper()
	out, more := a.next(wire.Framed(text), true, []string{}, nothing)
	if !more && !a.left {
		t.Fatalf("the session ends at %s", text)
	}
	return messages(t, out)
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nand not\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestNumbersFromZero: lldb-dap does not answer a request with the number 0, so that of an editor which begins there is one
// more on its way, and one less on the way back.
func TestNumbersFromZero(t *testing.T) {
	a := adapter{}
	same(t, "the first request", told(t, &a, `{"seq":0,"type":"request","command":"configurationDone"}`), `{"type":"request","command":"configurationDone","seq":1}`)
	same(t, "the next one", told(t, &a, `{"seq":1,"type":"request","command":"pause"}`), `{"type":"request","command":"pause","seq":2}`)
	same(t, "the answers", heard(t, func() {
		a.said(wire.Framed(`{"request_seq":1,"type":"response","command":"configurationDone"}`) + wire.Framed(`{"event":"process","type":"event"}`))
	}), `{"type":"response","command":"configurationDone","request_seq":0}`, `{"event":"process","type":"event"}`)

	b := adapter{}
	same(t, "a request of an editor that counts from 1", told(t, &b, `{"seq":1,"type":"request","command":"pause"}`), `{"seq":1,"type":"request","command":"pause"}`)
}

// TestStops: a stop waits until LLDB has said the reason, and is told as what it is.
func TestStops(t *testing.T) {
	const stop = `{"type":"event","event":"stopped","body":{"reason":"breakpoint","description":"breakpoint 7.1","text":"breakpoint 7.1","threadId":5,"allThreadsStopped":true}}`
	for _, c := range []struct {
		name    string
		asked   string // the settings of the launch
		stood   bool   // the program has stopped before
		answers string
		want    string
	}{
		{"a breakpoint", `{}`, true, ``, `{"reason":"breakpoint","threadId":5,"allThreadsStopped":true}`},
		{"the end of a step", `{}`, true, `(lldb) reason 5\nstep\n`, `{"threadId":5,"allThreadsStopped":true,"reason":"step"}`},
		{"the start of main", `{"stopOnEntry":true}`, false, ``, `{"threadId":5,"allThreadsStopped":true,"reason":"entry"}`},
		{"the start of a large main", `{"stopOnEntry":true}`, false, `step\n`, `{"threadId":5,"allThreadsStopped":true,"reason":"entry"}`},
		{"a breakpoint after the start", `{"stopOnEntry":true}`, true, ``, `{"reason":"breakpoint","threadId":5,"allThreadsStopped":true}`},
		{"a panic", `{}`, true, `panic: empty\n`, `{"threadId":5,"allThreadsStopped":true,"reason":"exception","description":"panic","text":"empty"}`},
		{"a fatal error", `{}`, true, `fatal error: stack overflow\n`, `{"threadId":5,"allThreadsStopped":true,"reason":"exception","description":"fatal error","text":"stack overflow"}`},
	} {
		asked, err := json.Parse(c.asked)
		if err != nil {
			t.Fatal(err)
		}
		a := adapter{asked: asked, stood: c.stood}
		reply := ""
		same(t, c.name+" before the reason is known", heard(t, func() { reply = a.said(wire.Framed(stop)) }))
		same(t, c.name+", the question", messages(t, reply), `{"seq":1073741825,"type":"request","command":"evaluate","arguments":{"expression":"`+"`"+`reason 5","context":"repl"}}`)
		same(t, c.name, heard(t, func() {
			a.said(wire.Framed(`{"type":"response","command":"evaluate","request_seq":1073741825,"body":{"result":"` + c.answers + `"}}`))
		}), `{"type":"event","event":"stopped","body":`+c.want+`}`)
	}

	// Any other stop is told as it is.
	a := adapter{}
	heard(t, func() { a.said(wire.Framed(strings.Replace(stop, `"reason":"breakpoint"`, `"reason":"step"`, 1))) })
	same(t, "a step", heard(t, func() {
		a.said(wire.Framed(`{"type":"response","command":"evaluate","request_seq":1073741825,"body":{"result":""}}`))
	}), strings.Replace(stop, `"reason":"breakpoint"`, `"reason":"step"`, 1))
}

// TestExceptionInfo: cb answers by itself what is asked of a panic, for the goroutine that has it.
func TestExceptionInfo(t *testing.T) {
	a := adapter{raised: raised{thread: "5", kind: "panic", says: "empty"}}
	ask := `{"seq":9,"type":"request","command":"exceptionInfo","arguments":{"threadId":5}}`
	lldb := []string{"unset"}
	same(t, "the answer", heard(t, func() { lldb = told(t, &a, ask) }),
		`{"type":"response","request_seq":9,"success":true,"command":"exceptionInfo","body":{"exceptionId":"panic","description":"empty","breakMode":"always"},"seq":1}`)
	same(t, "what lldb-dap hears of it", lldb)
	other := strings.Replace(ask, `"threadId":5`, `"threadId":6`, 1)
	same(t, "the question for another goroutine", told(t, &a, other), other)
}

// TestThreads: an editor that asks for the threads at a stop first hears of those that there are, since lldb-dap is asked
// twice. Goroutines come before threads that run none.
func TestThreads(t *testing.T) {
	const ask = `{"seq":4,"type":"request","command":"threads"}`
	a := adapter{}
	same(t, "asked before any stop", told(t, &a, ask), ask)
	a = adapter{stood: true}
	same(t, "asked at a stop", told(t, &a, ask), `{"seq":1073741825,"type":"request","command":"threads","arguments":{}}`, ask)
	same(t, "asked again", told(t, &a, ask), ask)
	same(t, "the answers", heard(t, func() {
		a.said(wire.Framed(`{"type":"response","command":"threads","request_seq":1073741825,"body":{"threads":[]}}`) +
			wire.Framed(`{"type":"response","command":"threads","request_seq":4,"body":{"threads":[{"id":1,"name":"a thread without a goroutine"},{"id":2,"name":"goroutine 1, running"},{"id":3,"name":"goroutine 2, waiting"}]}}`))
	}), `{"type":"response","command":"threads","request_seq":4,"body":{"threads":[{"id":2,"name":"goroutine 1, running"},{"id":3,"name":"goroutine 2, waiting"},{"id":1,"name":"a thread without a goroutine"}]}}`)
}

// TestHiddenCalls: the source of a call that LLDB hides is marked as well, and nothing else changes.
func TestHiddenCalls(t *testing.T) {
	a := adapter{}
	same(t, "the calls", heard(t, func() {
		a.said(wire.Framed(`{"type":"response","command":"stackTrace","body":{"stackFrames":[{"name":"runtime.raise","source":{"name":"unwind.cb"},"presentationHint":"subtle"},{"name":"_start","presentationHint":"subtle"},{"name":"main.main","source":{"name":"main.cb"}}]}}`))
	}), `{"type":"response","command":"stackTrace","body":{"stackFrames":[{"name":"runtime.raise","presentationHint":"subtle","source":{"name":"unwind.cb","presentationHint":"deemphasize"}},{"name":"_start","presentationHint":"subtle"},{"name":"main.main","source":{"name":"main.cb"}}]}}`)
}

// TestPanicFilter: whether the program stops at a panic is between the editor and cb. lldb-dap hears of the exceptions that
// it knows alone.
func TestPanicFilter(t *testing.T) {
	ask := func(filters string) string {
		return `{"seq":3,"type":"request","command":"setExceptionBreakpoints","arguments":{` + filters + `}}`
	}
	command := func(n string, text string) string {
		return `{"seq":107374182` + n + `,"type":"request","command":"evaluate","arguments":{"expression":"` + "`" + text + `","context":"repl"}}`
	}
	a := adapter{}
	same(t, "on before the launch", told(t, &a, ask(`"filters":["panic","cpp_throw"]`)), ask(`"filters":["cpp_throw"]`))
	same(t, "off before the launch", told(t, &a, ask(`"filters":[]`)), ask(`"filters":[]`))
	if !a.passes {
		t.Error("a launch would stop at a panic")
	}
	a.begun = true
	same(t, "on again", told(t, &a, ask(`"filters":[],"filterOptions":[{"filterId":"panic"}]`)), ask(`"filters":[],"filterOptions":[]`), command("5", "breakpoint enable panic"))
	same(t, "the same again", told(t, &a, ask(`"filters":["panic"]`)), ask(`"filters":[]`))
	same(t, "off", told(t, &a, ask(`"filters":[]`)), ask(`"filters":[]`), command("6", "breakpoint disable panic"))
	a.asked = json.New().With("commandEscapePrefix", json.Str(""))
	same(t, "with another mark for commands", told(t, &a, ask(`"filters":["panic"]`)), ask(`"filters":[]`), strings.Replace(command("7", "breakpoint enable panic"), "`", "", 1))
}

// TestNotLetIn: where macOS keeps the debugger out of a program in a terminal, the editor is told that, and what to do.
func TestNotLetIn(t *testing.T) {
	m, err := json.Parse(`{"body":{"error":{"format":"Failed to attach to the target process. Timed out trying to get messages from the runInTerminal launcher","id":3,"showUser":true}},"command":"launch","request_seq":2,"seq":0,"success":false,"type":"response"}`)
	if err != nil {
		t.Fatal(err)
	}
	got := notLetIn(m)
	for _, text := range []string{got.Get("message").Text, got.At("body", "error", "format").Text} {
		if !strings.Contains(text, "macOS did not let the debugger into the program") || !strings.Contains(text, `"console": "internalConsole"`) || strings.Contains(text, "Timed out") {
			t.Errorf("the editor shows %q", text)
		}
	}
	for _, other := range []string{
		`{"command":"launch","request_seq":2,"seq":0,"success":true,"type":"response"}`,
		`{"body":{"error":{"format":"there is no such file","id":3,"showUser":true}},"command":"launch","request_seq":2,"seq":0,"success":false,"type":"response"}`,
	} {
		if m, err := json.Parse(other); err != nil || notLetIn(m).Write() != other {
			t.Errorf("an answer that says something else is changed: %v %s", err, notLetIn(m).Write())
		}
	}
}

// TestWithoutDebugging: no breakpoint reaches lldb-dap then.
func TestWithoutDebugging(t *testing.T) {
	a := adapter{asked: json.New().With("noDebug", json.Flag(true))}
	lldb := []string{"unset"}
	same(t, "the answer", heard(t, func() {
		lldb = told(t, &a, `{"seq":5,"type":"request","command":"setBreakpoints","arguments":{"breakpoints":[{"line":1},{"line":2}]}}`)
	}), `{"type":"response","request_seq":5,"success":true,"command":"setBreakpoints","body":{"breakpoints":[{"verified":false},{"verified":false}]},"seq":1}`)
	same(t, "what lldb-dap hears of it", lldb)
}

// TestNoMessage: what is no message of the protocol ends the session, and an answer of lldb-dap that is none is shown.
func TestNoMessage(t *testing.T) {
	a := adapter{}
	if out, more := a.next("b main.main\n\r\n\r\n", true, []string{}, nothing); out != "" || more {
		t.Errorf("the session goes on with %q", out)
	}
	a = adapter{}
	if out, more := a.next(wire.Framed(`{"seq":1,"type":"request","command":"disconnect"}`), true, []string{}, nothing); more || !a.left || len(messages(t, out)) != 1 {
		t.Errorf("after a disconnect the session goes on, or lldb-dap does not hear of it: %q", out)
	}
}
