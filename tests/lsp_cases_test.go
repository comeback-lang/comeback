package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/lsp"
	"github.com/comeback-lang/comeback/tests/golden"
)

// editor speaks with a language server as an editor does, and keeps what the server has said of each file.
type editor struct {
	t      *testing.T
	server lsp.Server
	now    int
	asked  int
	said   map[string][]any // the messages about a file, by its URI
	answer map[string]any   // the last answer
}

func newEditor(t *testing.T, opts build.Options) *editor {
	e := &editor{t: t, server: lsp.New(opts, "test"), said: map[string][]any{}}
	e.ask("initialize", map[string]any{"capabilities": map[string]any{}})
	e.tell("initialized", map[string]any{})
	return e
}

// send hands over a message and lets the server work until it waits for the next one.
func (e *editor) send(m map[string]any) {
	e.t.Helper()
	m["jsonrpc"] = "2.0"
	body, err := json.Marshal(m)
	if err != nil {
		e.t.Fatal(err)
	}
	e.server.Take("Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + string(body))
	for wait := 0; wait >= 0; {
		wait = e.server.Step(e.now)
		e.now += max(wait, 0)
	}
	text := e.server.Written()
	for text != "" {
		head, rest, _ := strings.Cut(text, "\r\n\r\n")
		n, err := strconv.Atoi(strings.TrimPrefix(head, "Content-Length: "))
		if err != nil {
			e.t.Fatalf("what the server writes is no message: %.200q", text)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(rest[:n]), &got); err != nil {
			e.t.Fatalf("what the server writes is no JSON: %v", err)
		}
		if got["method"] == "textDocument/publishDiagnostics" {
			params := got["params"].(map[string]any)
			e.said[params["uri"].(string)] = params["diagnostics"].([]any)
		} else if got["id"] != nil && got["method"] == nil {
			e.answer = got
		}
		text = rest[n:]
	}
}

func (e *editor) tell(method string, params any) {
	e.t.Helper()
	e.send(map[string]any{"method": method, "params": params})
}

// ask returns the answer to a request, and why there is none.
func (e *editor) ask(method string, params any) (any, string) {
	e.t.Helper()
	e.asked++
	e.answer = nil
	e.send(map[string]any{"id": e.asked, "method": method, "params": params})
	if e.answer == nil || e.answer["id"] != float64(e.asked) {
		e.t.Fatalf("the server does not answer %s", method)
	}
	if wrong, is := e.answer["error"].(map[string]any); is {
		return nil, fmt.Sprint(wrong["message"])
	}
	return e.answer["result"], ""
}

func (e *editor) open(uri string, text string) {
	e.t.Helper()
	e.tell("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "comeback", "version": 1, "text": text}})
}

func (e *editor) change(uri string, version int, text string) {
	e.t.Helper()
	e.tell("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": version}, "contentChanges": []any{map[string]any{"text": text}}})
}

// pointIn returns a place in a text as the protocol has it, which counts in UTF-16.
func pointIn(text string, offset int) map[string]any {
	line := strings.Count(text[:offset], "\n")
	start := strings.LastIndex(text[:offset], "\n") + 1
	return map[string]any{"line": line, "character": len(utf16.Encode([]rune(text[start:offset])))}
}

// placeIn returns the offset of a place that the server speaks of.
func placeIn(t *testing.T, text string, at any) int {
	t.Helper()
	p := at.(map[string]any)
	offset := 0
	for range int(p["line"].(float64)) {
		next := strings.Index(text[offset:], "\n")
		if next < 0 {
			t.Fatalf("the place %v is not in the text", at)
		}
		offset += next + 1
	}
	for units := int(p["character"].(float64)); units > 0; {
		r, size := utf8.DecodeRuneInString(text[offset:])
		if size == 0 || r == '\n' {
			t.Fatalf("the place %v is not in the text", at)
		}
		units -= utf16.RuneLen(r)
		offset += size
	}
	return offset
}

// editOf is a change of a text, by offsets.
type editOf struct {
	from, to int
	text     string
}

func editedBy(t *testing.T, text string, edits []editOf) string {
	t.Helper()
	edits = slices.Clone(edits)
	slices.SortStableFunc(edits, func(a, b editOf) int { return a.from - b.from })
	out, at := "", 0
	for _, e := range edits {
		if e.from < at || e.to < e.from {
			t.Fatalf("two changes lie on each other: %v", edits)
		}
		out += text[at:e.from] + e.text
		at = e.to
	}
	return out + text[at:]
}

// saidByCheck is what the test reads of a line of cb check --diagnostics=json.
type saidByCheck struct {
	Severity, Code, Message, File string
	Primary                       placeOfCheck
	Fixes                         []fixOfCheck
}

type placeOfCheck struct {
	File       string
	Start, End struct{ Offset int }
}

type fixOfCheck struct {
	placeOfCheck
	Replacement string
	Also        []fixOfCheck
}

// TestServerSaysWhatCheckSays opens the cases of the suites in a language server, each as an editor would. What the
// server says of a program is what cb check says of it: the same messages, at the same places, with the same changes.
// The places of the protocol are counted in another way, so the test counts them again by itself.
func TestServerSaysWhatCheckSays(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	total := 0
	for _, kind := range []string{"fail", "warn", "hint"} {
		cases, err := golden.Discover(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range inPart(part(t), cases) {
			if c.Dir || len(c.Flags()) > 0 || withHeader(c.Name) {
				continue
			}
			total++
			t.Run(kind+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				data, err := os.ReadFile(c.Source)
				if err != nil {
					t.Fatal(err)
				}
				if !utf8.Valid(data) {
					t.Skip("an editor has no such text")
				}
				opts := build.Options{}
				if kind == "hint" {
					opts.Hints = build.AllHints
				}
				full, err := filepath.Abs(c.Source)
				if err != nil {
					t.Fatal(err)
				}
				saysWhatCheckSays(t, opts, full, string(data))
			})
		}
	}
	fmt.Printf("server%s: %d cases say what cb check says\n", ofPart(part(t)), total)
}

func saysWhatCheckSays(t *testing.T, opts build.Options, path string, text string) {
	e, uri := newEditor(t, opts), "file://"+path
	e.open(uri, text)
	opts.Source, opts.JSON = path, true
	said, _ := build.Check(opts)
	want, fixes := []string{}, []string{}
	for _, line := range strings.Split(strings.TrimSpace(said), "\n") {
		if line == "" {
			continue
		}
		var d saidByCheck
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		if d.File == "" {
			want = append(want, d.Severity+" "+d.Code+" 0 0 "+d.Message) // it has no place, and stands at the start of the file
			continue
		}
		want = append(want, fmt.Sprint(d.Severity, " ", d.Code, " ", d.Primary.Start.Offset, " ", d.Primary.End.Offset, " ", d.Message))
		for _, fix := range d.Fixes {
			edits := []editOf{{fix.Start.Offset, fix.End.Offset, fix.Replacement}}
			for _, also := range fix.Also {
				edits = append(edits, editOf{also.Start.Offset, also.End.Offset, also.Replacement})
			}
			fixes = append(fixes, editedBy(t, text, edits))
		}
	}
	got := []string{}
	for _, one := range e.said[uri] {
		d := one.(map[string]any)
		where := d["range"].(map[string]any)
		headline, _, _ := strings.Cut(d["message"].(string), "\n")
		severity := map[float64]string{1: "error", 2: "warning", 4: "hint"}[d["severity"].(float64)]
		got = append(got, fmt.Sprint(severity, " ", d["code"], " ", placeIn(t, text, where["start"]), " ", placeIn(t, text, where["end"]), " ", headline))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the server says\n%s\nand cb check\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	everything := map[string]any{"start": pointIn(text, 0), "end": pointIn(text, len(text))}
	actions, why := e.ask("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri}, "range": everything, "context": map[string]any{"diagnostics": []any{}}})
	if why != "" {
		t.Fatal(why)
	}
	offered := []string{}
	for _, one := range actions.([]any) {
		edits := []editOf{}
		changes := one.(map[string]any)["edit"].(map[string]any)["changes"].(map[string]any)
		for file, list := range changes {
			if file != uri {
				t.Fatalf("a change of `%s`", file)
			}
			for _, one := range list.([]any) {
				edit := one.(map[string]any)
				where := edit["range"].(map[string]any)
				edits = append(edits, editOf{placeIn(t, text, where["start"]), placeIn(t, text, where["end"]), edit["newText"].(string)})
			}
		}
		offered = append(offered, editedBy(t, text, edits))
	}
	if !slices.Equal(offered, fixes) {
		t.Errorf("the server offers %d changes, and cb check %d, or others", len(offered), len(fixes))
	}
}

var word = regexp.MustCompile(`[\pL_][\pL\pN_]*`)

// TestServerIsAskedEverything opens programs that are right, and asks for everything that the server can say, at some
// sixty words of each. Then a name gets another one and its own again, or the same is asked while the text is broken, as
// it is while somebody writes. No question may bring the server down, what is right has to hold together, and in the end
// the server says nothing of the program, as it did in the beginning.
func TestServerIsAskedEverything(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, c := range inPart(part(t), cases) {
		if c.Dir || len(c.Flags()) > 0 || withHeader(c.Name) {
			continue
		}
		total++
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(c.Source)
			if err != nil {
				t.Fatal(err)
			}
			full, err := filepath.Abs(c.Source)
			if err != nil {
				t.Fatal(err)
			}
			text, uri := string(data), "file://"+full
			e := newEditor(t, build.Options{})
			e.open(uri, text)
			if len(e.said[uri]) > 0 {
				t.Fatalf("the server says something of a program that is right: %v", e.said[uri])
			}
			words := word.FindAllStringIndex(text, -1)
			names := 0
			for k, at := range words {
				if k%(1+len(words)/60) == i%(1+len(words)/60) && e.about(uri, text, at) {
					names++
				}
			}
			if names == 0 {
				t.Error("the server knows no name of the program")
			}
			e.whole(uri, text)
			// One program in three gets another name and its own again, one loses its end, and one loses a part of its
			// middle, each at a place that is another one in each case.
			version := 2
			at := words[i*7%len(words)]
			broken := ""
			switch i % 3 {
			case 0:
				for _, at := range words[i*13%len(words):] {
					if e.renamed(uri, text, at, &version) {
						break
					}
				}
				return
			case 1:
				broken = text[:at[0]]
			case 2:
				broken = text[:at[0]] + text[min(at[1]+20, len(text)):]
			}
			broken = strings.ToValidUTF8(broken, "")
			e.change(uri, version, broken)
			version++
			e.whole(uri, broken)
			near := word.FindAllStringIndex(broken, -1)
			for _, at := range near[max(len(near)-10, 0):] {
				e.about(uri, broken, at)
			}
			e.change(uri, version, text)
			if len(e.said[uri]) > 0 {
				t.Errorf("the text is as it was, and the server says something of it: %v", e.said[uri])
			}
		})
	}
	fmt.Printf("server%s: asked everything of %d programs\n", ofPart(part(t)), total)
}

// renamed gives the name at a place another one, and then its own again: the program is right in between, and it is what
// it was in the end. It reports false where the server says that the name stays.
func (e *editor) renamed(uri string, text string, at []int, version *int) bool {
	e.t.Helper()
	rename := func(text string, at int, name string) (string, int, string) {
		e.t.Helper()
		answer, why := e.ask("textDocument/rename", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pointIn(text, at), "newName": name})
		if why != "" {
			return "", 0, why
		}
		edits, moved := []editOf{}, at
		for file, list := range answer.(map[string]any)["changes"].(map[string]any) {
			if file != uri {
				e.t.Fatalf("a change of `%s`", file)
			}
			for _, one := range list.([]any) {
				where := one.(map[string]any)["range"].(map[string]any)
				edit := editOf{placeIn(e.t, text, where["start"]), placeIn(e.t, text, where["end"]), name}
				edits = append(edits, edit)
				if edit.from < at {
					moved += len(name) - (edit.to - edit.from)
				}
			}
		}
		return editedBy(e.t, text, edits), moved, ""
	}
	name := text[at[0]:at[1]]
	other, there, why := rename(text, at[0], "renamedByTest")
	if why != "" {
		return false
	}
	if strings.Count(other, "renamedByTest") == 0 {
		e.t.Errorf("`%s` at %v: nothing has the new name", name, pointIn(text, at[0]))
	}
	e.change(uri, *version, other)
	if len(e.said[uri]) > 0 {
		e.t.Errorf("`%s` at %v has another name, and the program is not right: %v", name, pointIn(text, at[0]), e.said[uri])
	}
	back, _, why := rename(other, there, name)
	if back != text {
		e.t.Errorf("`%s` at %v has another name, and gets its own back in another way: %s", name, pointIn(text, at[0]), why)
	}
	e.change(uri, *version+1, text)
	*version += 2
	if len(e.said[uri]) > 0 {
		e.t.Errorf("`%s` at %v has its name again, and the program is not right: %v", name, pointIn(text, at[0]), e.said[uri])
	}
	return true
}

// about asks for what there is to say of one word, and reports whether it is a name that the program declares.
func (e *editor) about(uri string, text string, at []int) bool {
	e.t.Helper()
	params := map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pointIn(text, at[0]), "context": map[string]any{"includeDeclaration": true}}
	asked := func(method string) any {
		e.t.Helper()
		answer, why := e.ask(method, params)
		if why != "" {
			e.t.Errorf("%s at %v: %s", method, params["position"], why)
		}
		return answer
	}
	name := text[at[0]:at[1]]
	hover, definition := asked("textDocument/hover"), asked("textDocument/definition")
	asked("textDocument/typeDefinition")
	marked, _ := asked("textDocument/documentHighlight").([]any)
	used, _ := asked("textDocument/references").([]any)
	if hover == nil {
		return false
	}
	itself := false
	for _, one := range marked {
		where := one.(map[string]any)["range"].(map[string]any)
		itself = itself || placeIn(e.t, text, where["start"]) == at[0]
	}
	if !itself || len(used) != len(marked) {
		e.t.Errorf("`%s` at %v: it is not among its own uses, or the lists are not the same: %d and %d", name, params["position"], len(marked), len(used))
	}
	if definition == nil {
		return false
	}
	where := definition.(map[string]any)["range"].(map[string]any)
	declared := text[placeIn(e.t, text, where["start"]):placeIn(e.t, text, where["end"])]
	// A package is declared by the path in its import, and `err` by the `or` that has the error.
	if declared != name && !strings.HasPrefix(declared, "\"") && name != "err" {
		e.t.Errorf("`%s` at %v is declared as `%s`", name, params["position"], declared)
	}
	return true
}

// whole asks for what there is to say of a whole file.
func (e *editor) whole(uri string, text string) {
	e.t.Helper()
	doc := map[string]any{"uri": uri}
	everything := map[string]any{"start": pointIn(text, 0), "end": pointIn(text, len(text))}
	if _, why := e.ask("textDocument/documentSymbol", map[string]any{"textDocument": doc}); why != "" {
		e.t.Error(why)
	}
	if _, why := e.ask("textDocument/codeAction", map[string]any{"textDocument": doc, "range": everything, "context": map[string]any{"diagnostics": []any{}}}); why != "" {
		e.t.Error(why)
	}
	hints, why := e.ask("textDocument/inlayHint", map[string]any{"textDocument": doc, "range": everything})
	if why != "" {
		if len(e.said[uri]) == 0 {
			e.t.Error(why)
		}
		return
	}
	for _, one := range hints.([]any) {
		placeIn(e.t, text, one.(map[string]any)["position"])
	}
	tokens, why := e.ask("textDocument/semanticTokens/full", map[string]any{"textDocument": doc})
	if why != "" {
		e.t.Error(why)
		return
	}
	line, character := 0, 0
	data := tokens.(map[string]any)["data"].([]any)
	for i := 0; i+5 <= len(data); i += 5 {
		if down := int(data[i].(float64)); down > 0 {
			line, character = line+down, 0
		}
		character += int(data[i+1].(float64))
		start := placeIn(e.t, text, map[string]any{"line": float64(line), "character": float64(character)})
		end := placeIn(e.t, text, map[string]any{"line": float64(line), "character": float64(character) + data[i+2].(float64)})
		if !word.MatchString(text[start:end]) || word.FindString(text[start:end]) != text[start:end] {
			e.t.Errorf("the token `%s` in line %d is no name", text[start:end], line+1)
		}
	}
}
