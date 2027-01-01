package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/lsp"
)

// TestConversations plays the conversations in tests/lsp with the language server. Such a file begins with the files
// that are on the disk, each behind a line `-- NAME --`. Behind the line `-- talk --` stands what the editor says, one
// line behind `>` for each message, and below it what the server answers. Lines and characters count from 1, as in the
// messages of cb. Use `just golden`, and `just golden-update` to write the answers anew.
//
//	> open FILE                 the file is shown, with the text that the disk has
//	> open FILE "TEXT"          with another text
//	> close FILE
//	> change FILE 3:1-3:4 "TEXT"
//	> disk FILE "TEXT"          the file is written by somebody else, or `disk FILE` for one that is taken away
//	> hover FILE 3:1            and definition, type, references, highlight, prepare
//	> rename FILE 3:1 NAME
//	> fixes FILE 3:1            the changes offered there; `fixes FILE 3:1-5:1` for a part of the text
//	> fixall FILE
//	> symbols FILE              and inlay, tokens
//	> settings JSON
//	> raw JSON                  a message as it goes over the wire
//
// A line that begins with `>>` is sent together with the next one: the server has not looked at it by then. Behind `>.`
// it has, and no time has gone by: what waits for the text to rest is still to be done. A line
// `> start JSON` at the beginning says what the client can do; without it, it can do everything.
func TestConversations(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	whole(t)
	cases, err := filepath.Glob("lsp/*.txt")
	if err != nil || len(cases) == 0 {
		t.Fatalf("no conversations: %v", err)
	}
	for _, path := range cases {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".txt"), func(t *testing.T) {
			t.Parallel()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := play(t, string(text))
			if *update && got != string(text) {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if got != string(text) {
				t.Errorf("the conversation goes another way now:\n%s", firstDifference(string(text), got))
			}
		})
	}
}

// firstDifference shows where two texts part, with a few lines around it.
func firstDifference(want string, got string) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(i-4, 0)
	return "line " + strconv.Itoa(i+1) + ", expected\n" + strings.Join(a[from:min(i+8, len(a))], "\n") + "\ngot\n" + strings.Join(b[from:min(i+8, len(b))], "\n")
}

// everything is what a client can do that can do all that the server asks for.
const everything = `{"textDocument":{"publishDiagnostics":{"relatedInformation":true},"documentSymbol":{"hierarchicalDocumentSymbolSupport":true},"rename":{"prepareSupport":true}},"workspace":{"workspaceEdit":{"documentChanges":true}}}`

// talk is one conversation as it is played.
type talk struct {
	t      *testing.T
	dir    string
	server lsp.Server
	now    int
	asked  int
	what   map[int]string // the word of each request, by its number
	open   map[string]int // the version of each open file
	files  map[string]string
	out    strings.Builder
}

func play(t *testing.T, text string) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	head, script, is := strings.Cut(text, "-- talk --\n")
	if !is {
		t.Fatal("there is no line `-- talk --`")
	}
	k := &talk{t: t, dir: dir, server: lsp.New(build.Options{}, "test"), what: map[int]string{}, open: map[string]int{}, files: map[string]string{}}
	name, body := "", ""
	write := func() {
		if name != "" {
			k.write(name, body)
		}
	}
	header := regexp.MustCompile(`^-- (.*) --\n$`)
	for _, line := range strings.SplitAfter(head, "\n") {
		if m := header.FindStringSubmatch(line); m != nil {
			write()
			name, body = m[1], ""
			continue
		}
		body += line
	}
	write()
	k.out.WriteString(head + "-- talk --\n")
	started := false
	for _, line := range strings.Split(strings.TrimSuffix(script, "\n"), "\n") {
		say, together := strings.CutPrefix(line, ">> ")
		at := false
		if !together {
			say, at = strings.CutPrefix(line, ">. ")
		}
		if !together && !at {
			say, is = strings.CutPrefix(line, "> ")
			if !is {
				if strings.HasPrefix(line, "#") {
					k.out.WriteString(line + "\n")
				}
				continue
			}
		}
		word, rest, _ := strings.Cut(say, " ")
		k.out.WriteString(line + "\n")
		if !started {
			started = true
			can := everything
			if word == "start" {
				can = rest
			}
			k.ask("initialize", `{"capabilities":`+can+`}`, "start")
			k.tell("initialized", `{}`)
			if word == "start" {
				k.rest(true)
				continue
			}
			k.server.Step(k.now)
			k.server.Written()
		}
		k.say(word, rest)
		if !together {
			k.rest(!at)
		}
	}
	return k.out.String()
}

func (k *talk) write(name string, text string) {
	path := filepath.Join(k.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		k.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		k.t.Fatal(err)
	}
	k.files[name] = text
}

// rest lets the server work until it waits for the next message, and writes down what it says. Without long no time
// goes by.
func (k *talk) rest(long bool) {
	for wait := 0; wait == 0 || long && wait > 0; {
		wait = k.server.Step(k.now)
		if long {
			k.now += max(wait, 0)
		}
	}
	text := k.server.Written()
	for text != "" {
		head, body, _ := strings.Cut(text, "\r\n\r\n")
		n, err := strconv.Atoi(strings.TrimPrefix(head, "Content-Length: "))
		if err != nil {
			k.t.Fatalf("what the server writes is no message: %.200q", text)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(body[:n]), &m); err != nil {
			k.t.Fatalf("what the server writes is no JSON: %v", err)
		}
		k.shows(m)
		text = body[n:]
	}
}

func (k *talk) send(text string) {
	k.server.Take("Content-Length: " + strconv.Itoa(len(text)) + "\r\n\r\n" + text)
}

func (k *talk) tell(method string, params string) {
	k.send(`{"jsonrpc":"2.0","method":"` + method + `","params":` + params + `}`)
}

func (k *talk) ask(method string, params string, what string) {
	k.asked++
	k.what[k.asked] = what
	k.send(`{"jsonrpc":"2.0","id":` + strconv.Itoa(k.asked) + `,"method":"` + method + `","params":` + params + `}`)
}

func asJSON(v any) string {
	text, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(text)
}

func (k *talk) uri(name string) string { return "file://" + filepath.Join(k.dir, name) }

// point turns `3:1` into a place of the protocol.
func (k *talk) point(text string) map[string]int {
	line, character, _ := strings.Cut(text, ":")
	l, wrong := strconv.Atoi(line)
	c, err := strconv.Atoi(character)
	if wrong != nil || err != nil {
		k.t.Fatalf("%q is no place", text)
	}
	return map[string]int{"line": l - 1, "character": c - 1}
}

func (k *talk) part(text string) map[string]any {
	from, to, is := strings.Cut(text, "-")
	if !is {
		to = from
	}
	return map[string]any{"start": k.point(from), "end": k.point(to)}
}

func (k *talk) unquoted(text string) string {
	s, err := strconv.Unquote(text)
	if err != nil {
		k.t.Fatalf("%s is no text in quotes", text)
	}
	return s
}

// say sends what one line of a conversation says.
func (k *talk) say(word string, rest string) {
	if word == "raw" {
		k.send(strings.ReplaceAll(rest, "DIR", k.dir))
		return
	}
	if word == "settings" {
		k.tell("workspace/didChangeConfiguration", `{"settings":{"comeback":`+rest+`}}`)
		return
	}
	name, rest, _ := strings.Cut(rest, " ")
	doc := map[string]any{"uri": k.uri(name)}
	about := func(place string) string {
		return asJSON(map[string]any{"textDocument": doc, "position": k.point(place), "context": map[string]any{"includeDeclaration": true}})
	}
	switch word {
	case "open":
		text := k.files[name]
		if rest != "" {
			text = k.unquoted(rest)
		}
		k.open[name] = 1
		k.tell("textDocument/didOpen", asJSON(map[string]any{"textDocument": map[string]any{"uri": k.uri(name), "languageId": "comeback", "version": 1, "text": text}}))
	case "close":
		delete(k.open, name)
		k.tell("textDocument/didClose", asJSON(map[string]any{"textDocument": doc}))
	case "change":
		k.open[name]++
		doc["version"] = k.open[name]
		where, text, _ := strings.Cut(rest, " ")
		k.tell("textDocument/didChange", asJSON(map[string]any{"textDocument": doc, "contentChanges": []any{map[string]any{"range": k.part(where), "text": k.unquoted(text)}}}))
	case "disk":
		_, was := k.files[name]
		kind := 1
		if was {
			kind = 2
		}
		if rest == "" {
			kind = 3
			if err := os.Remove(filepath.Join(k.dir, name)); err != nil {
				k.t.Fatal(err)
			}
			delete(k.files, name)
		} else {
			k.write(name, k.unquoted(rest))
		}
		k.tell("workspace/didChangeWatchedFiles", asJSON(map[string]any{"changes": []any{map[string]any{"uri": k.uri(name), "type": kind}}}))
	case "hover":
		k.ask("textDocument/hover", about(rest), word)
	case "definition":
		k.ask("textDocument/definition", about(rest), word)
	case "type":
		k.ask("textDocument/typeDefinition", about(rest), word)
	case "references":
		k.ask("textDocument/references", about(rest), word)
	case "highlight":
		k.ask("textDocument/documentHighlight", about(rest), word)
	case "prepare":
		k.ask("textDocument/prepareRename", about(rest), word)
	case "rename":
		place, to, _ := strings.Cut(rest, " ")
		k.ask("textDocument/rename", asJSON(map[string]any{"textDocument": doc, "position": k.point(place), "newName": to}), word)
	case "fixes":
		k.ask("textDocument/codeAction", asJSON(map[string]any{"textDocument": doc, "range": k.part(rest), "context": map[string]any{"diagnostics": []any{}}}), word)
	case "fixall":
		k.ask("textDocument/codeAction", asJSON(map[string]any{"textDocument": doc, "range": k.part("1:1"), "context": map[string]any{"diagnostics": []any{}, "only": []string{"source.fixAll"}}}), word)
	case "symbols":
		k.ask("textDocument/documentSymbol", asJSON(map[string]any{"textDocument": doc}), word)
	case "inlay":
		k.ask("textDocument/inlayHint", asJSON(map[string]any{"textDocument": doc, "range": k.part("1:1-9999:1")}), word)
	case "tokens":
		k.ask("textDocument/semanticTokens/full", asJSON(map[string]any{"textDocument": doc}), word)
	default:
		k.t.Fatalf("there is no word %q in a conversation", word)
	}
}

// name returns the name of a file that the server speaks of.
func (k *talk) name(uri any) string {
	return strings.TrimPrefix(fmt.Sprint(uri), "file://"+k.dir+"/")
}

func place(v any) string {
	p := v.(map[string]any)
	return strconv.Itoa(int(p["line"].(float64))+1) + ":" + strconv.Itoa(int(p["character"].(float64))+1)
}

func span(v any) string {
	r := v.(map[string]any)
	return place(r["start"]) + "-" + place(r["end"])
}

func (k *talk) line(indent int, text string) {
	text = strings.ReplaceAll(text, k.dir+"/", "")
	text = strings.ReplaceAll(text, "a file for `"+runtime.GOOS+"`", "a file for `linux`") // the same on every machine
	pad := strings.Repeat("  ", indent)
	for i, one := range strings.Split(text, "\n") {
		if i == 1 {
			pad += "  "
		}
		k.out.WriteString(strings.TrimRight(pad+one, " ") + "\n")
	}
}

// shows writes down what one message of the server says.
func (k *talk) shows(m map[string]any) {
	if method, is := m["method"].(string); is {
		params, _ := m["params"].(map[string]any)
		if method != "textDocument/publishDiagnostics" {
			k.line(1, method+" "+asJSON(params))
			return
		}
		list := params["diagnostics"].([]any)
		title := k.name(params["uri"])
		if version, has := params["version"]; has {
			title += " (version " + fmt.Sprint(version) + ")"
		}
		if len(list) == 0 {
			k.line(1, title+": nothing to say")
			return
		}
		k.line(1, title)
		for _, one := range list {
			d := one.(map[string]any)
			severity := map[float64]string{1: "error", 2: "warning", 4: "hint"}[d["severity"].(float64)]
			k.line(2, span(d["range"])+" "+severity+" "+fmt.Sprint(d["code"])+"\n"+fmt.Sprint(d["message"]))
			related, _ := d["relatedInformation"].([]any)
			for _, r := range related {
				at := r.(map[string]any)["location"].(map[string]any)
				k.line(3, "see "+k.name(at["uri"])+" "+span(at["range"])+": "+fmt.Sprint(r.(map[string]any)["message"]))
			}
		}
		return
	}
	if wrong, is := m["error"].(map[string]any); is {
		k.line(1, "refused ("+fmt.Sprint(wrong["code"])+"): "+fmt.Sprint(wrong["message"]))
		return
	}
	id, _ := m["id"].(float64)
	switch result, what := m["result"], k.what[int(id)]; {
	case what == "" || result == nil:
		k.line(1, "answer "+asJSON(result))
	case what == "start":
		k.line(1, "positions in "+fmt.Sprint(result.(map[string]any)["capabilities"].(map[string]any)["positionEncoding"]))
	case what == "hover":
		r := result.(map[string]any)
		k.line(1, span(r["range"])+"\n"+fmt.Sprint(r["contents"].(map[string]any)["value"]))
	case what == "definition" || what == "type":
		k.location(result)
	case what == "references":
		for _, one := range result.([]any) {
			k.location(one)
		}
	case what == "highlight":
		for _, one := range result.([]any) {
			k.line(1, span(one.(map[string]any)["range"]))
		}
	case what == "prepare":
		r := result.(map[string]any)
		k.line(1, span(r["range"])+" "+fmt.Sprint(r["placeholder"]))
	case what == "rename":
		k.edit(1, result)
	case what == "fixes" || what == "fixall":
		if len(result.([]any)) == 0 {
			k.line(1, "none")
		}
		for _, one := range result.([]any) {
			a := one.(map[string]any)
			title := fmt.Sprint(a["kind"]) + ": " + fmt.Sprint(a["title"])
			if a["isPreferred"] == true {
				title += " (preferred)"
			}
			k.line(1, title)
			k.edit(2, a["edit"])
		}
	case what == "symbols":
		k.symbols(1, result.([]any))
	case what == "inlay" && len(result.([]any)) == 0:
		k.line(1, "none")
	case what == "inlay":
		for _, one := range result.([]any) {
			k.line(1, place(one.(map[string]any)["position"])+" "+fmt.Sprint(one.(map[string]any)["label"]))
		}
	case what == "tokens":
		k.tokens(result.(map[string]any)["data"].([]any))
	}
}

func (k *talk) location(v any) {
	at := v.(map[string]any)
	k.line(1, k.name(at["uri"])+" "+span(at["range"]))
}

func (k *talk) edit(indent int, v any) {
	edits := func(name string, list []any) {
		for _, e := range list {
			k.line(indent, name+" "+span(e.(map[string]any)["range"])+" "+strconv.Quote(fmt.Sprint(e.(map[string]any)["newText"])))
		}
	}
	files, _ := v.(map[string]any)["documentChanges"].([]any)
	for _, one := range files {
		d := one.(map[string]any)["textDocument"].(map[string]any)
		name := k.name(d["uri"])
		if d["version"] != nil {
			name += " (version " + fmt.Sprint(d["version"]) + ")"
		}
		edits(name, one.(map[string]any)["edits"].([]any))
	}
	changes, _ := v.(map[string]any)["changes"].(map[string]any)
	names := []string{}
	for uri := range changes {
		names = append(names, uri)
	}
	sort.Strings(names)
	for _, uri := range names {
		edits(k.name(uri), changes[uri].([]any))
	}
}

func (k *talk) symbols(indent int, list []any) {
	kinds := map[float64]string{6: "method", 8: "field", 10: "enum", 11: "interface", 12: "function", 13: "variable", 14: "constant", 22: "member", 23: "struct", 26: "type"}
	for _, one := range list {
		v := one.(map[string]any)
		text := kinds[v["kind"].(float64)] + " " + fmt.Sprint(v["name"])
		if v["detail"] != nil {
			text += " " + fmt.Sprint(v["detail"])
		}
		if v["location"] != nil {
			k.line(indent, text+" "+span(v["location"].(map[string]any)["range"]))
			continue
		}
		k.line(indent, text+" "+span(v["selectionRange"])+" in "+span(v["range"]))
		children, _ := v["children"].([]any)
		k.symbols(indent+1, children)
	}
}

// tokens writes one line for each line of the file that has any: each token as its first column, its length, and what
// it is.
func (k *talk) tokens(data []any) {
	kinds := []string{"namespace", "type", "typeParameter", "parameter", "variable", "property", "function", "method"}
	modifiers := []string{"declaration", "readonly", "defaultLibrary", "owner", "borrow", "moved"}
	line, character, text := 0, 0, ""
	for i := 0; i+5 <= len(data); i += 5 {
		n := []int{}
		for _, v := range data[i : i+5] {
			n = append(n, int(v.(float64)))
		}
		if n[0] > 0 {
			if text != "" {
				k.line(1, strconv.Itoa(line+1)+":"+text)
			}
			line, character, text = line+n[0], 0, ""
		}
		character += n[1]
		text += " " + strconv.Itoa(character+1) + "+" + strconv.Itoa(n[2]) + " " + kinds[n[3]]
		for bit, word := range modifiers {
			if n[4]&(1<<bit) != 0 {
				text += "." + word
			}
		}
	}
	if text != "" {
		k.line(1, strconv.Itoa(line+1)+":"+text)
	}
}
