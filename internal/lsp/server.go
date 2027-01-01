// Package lsp is the language server of cb: `cb lsp` speaks the Language Server Protocol, version 3.17, with an editor
// over its standard input and output.
//
// The server is one thread, and everything that it knows is in one value, a Server, which changes only when a message
// arrives or when it does the work that is due. It never waits by itself: Serve reads what arrives, hands it over, and
// writes what comes back. So a test can play a conversation without a clock.
package lsp

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/wire"
)

// How long the text has to rest before it is checked, in milliseconds: after a change, and after a file was opened.
const (
	restChanged = 200
	restOpened  = 30
)

// doc is a file that is open in the editor.
type doc struct {
	uri     string // as the editor writes it
	path    string // from the root, or empty for what is no file
	version int
	text    lines
	unit    string // the key of the unit that it is checked in
	shown   bool   // the editor was given inlay hints or tokens of this text
}

// source reports whether a file is one of a package. The editor opens cb.mod as well, which is a part of every program of
// its module, and has no names.
func (d doc) source() bool {
	return strings.HasSuffix(d.path, build.Extension)
}

// Server is the state of the language server.
type Server struct {
	opts    build.Options
	version string

	arrived string    // the bytes that have arrived and are no whole message yet
	queue   []message // what has arrived and is not done
	waiting []message // requests that are answered when the text has been checked
	out     []string  // what is to be written

	started bool // the client has said what it can do
	over    bool // it has asked for the end
	done    bool // the server ends
	code    int  // with this status

	wide      bool    // characters are counted in UTF-16
	related   bool    // the client shows places that belong to a message
	changes   bool    // it takes changes of several files with the version of each
	watches   bool    // it can be asked to tell of files that change on the disk
	asksAnew  [2]bool // it asks again for inlay hints, and for tokens, when it is told to
	nested    bool    // it shows the declarations of a file as a tree
	prepares  bool    // it asks whether a name can be renamed
	inlay     inlays
	asked     int // how many requests the server has made
	now       int // the time of the last step, in milliseconds
	docs      []doc
	units     []unit
	published []published
}

// published is what the editor was last told of a file.
type published struct {
	path string
	text string
}

// New returns a server that has not heard anything yet. The options say how a program is read, as those of cb check do.
func New(opts build.Options, version string) Server {
	return Server{
		opts: opts, version: version, wide: true, code: 1, inlay: inlays{moved: true, freed: true},
		queue: []message{}, waiting: []message{}, out: []string{}, docs: []doc{}, units: []unit{}, published: []published{},
	}
}

// Serve speaks with the editor until it says that it has had enough, or until nothing more can arrive. It returns the
// status that cb ends with.
func Serve(opts build.Options, version string) int {
	s, goes := New(opts, version), true
	for {
		wait := s.Step(host.Milliseconds())
		if text := s.Written(); text != "" {
			host.Stdout(text)
		}
		if s.done || !goes && wait != 0 {
			return s.code
		}
		if goes {
			text := ""
			text, goes = host.ReadInput(wait)
			s.Take(text)
		}
	}
}

// Take hands over bytes that have arrived.
func (s *Server) Take(text string) {
	s.arrived += text
	for {
		body, rest, how := wire.Cut(s.arrived)
		if how == wire.Partly {
			return
		}
		if how == wire.Broken {
			// Nothing says where the next message begins.
			s.arrived, s.done = "", true
			host.Stderr("cb lsp: what arrives on the standard input is no message of the language server protocol; an editor starts this command by itself\n")
			return
		}
		s.arrived = rest
		m, wrong := read(body)
		if wrong != 0 {
			s.send(refusal(m.id, wrong, "this is no message of the protocol"))
			continue
		}
		if m.method != "" { // else it answers a request of the server, which needs none of the answers
			s.queue = append(s.queue, m)
		}
	}
}

// Written returns what is to be written to the editor, and forgets it.
func (s *Server) Written() string {
	text := strings.Join(s.out, "")
	s.out = []string{}
	return text
}

func (s *Server) send(message json.Value) {
	s.out = append(s.out, wire.Framed(message.Write()))
}

// Step does one piece of work, and returns how long the server can wait for the next message, in milliseconds: 0 where
// there is more to do, and less than 0 where there is nothing until one arrives.
func (s *Server) Step(now int) int {
	s.now = now
	if len(s.queue) > 0 {
		m := s.queue[0]
		left := []message{}
		left = append(left, s.queue[1:]...)
		s.queue = left
		s.handle(m)
		return 0
	}
	due, at := -1, 0
	for i, u := range s.units {
		if u.stale && (due < 0 || u.due < at) {
			due, at = i, u.due
		}
	}
	switch {
	case due < 0 && len(s.waiting) > 0:
		s.answerWaiting()
		return 0
	case due < 0:
		return -1
	case at > now:
		return at - now
	}
	s.refresh(due)
	s.answerWaiting()
	return 0
}

// handle does what one message asks for.
func (s *Server) handle(m message) {
	if m.asks {
		if code, why := s.refused(m); code != 0 {
			s.send(refusal(m.id, code, why))
			return
		}
		s.request(m)
		return
	}
	switch {
	case m.method == "exit":
		s.done = true
		if s.over {
			s.code = 0
		}
	case !s.started || s.over:
		// Nothing counts before the greeting and after the farewell.
	case m.method == "initialized":
		s.watch()
	case m.method == "$/cancelRequest":
		s.giveUp(func(waits message) bool { return same(waits.id, m.params.Get("id")) }, requestCancelled, "the request was cancelled")
	case m.method == "textDocument/didOpen":
		s.opened(m.params.Get("textDocument"))
	case m.method == "textDocument/didChange":
		s.changed(m.params)
	case m.method == "textDocument/didClose":
		s.closed(m.params.At("textDocument", "uri").Text)
	case m.method == "workspace/didChangeWatchedFiles":
		s.touched(m.params.Get("changes").Items)
	case m.method == "workspace/didChangeConfiguration":
		hints, inlay := s.opts.Hints, s.inlay
		s.configure(m.params.At("settings", "comeback"))
		// An editor sends the settings at its start too, and whenever another one of them changes.
		if s.opts.Hints != hints {
			s.staleAll()
		}
		if s.inlay != inlay && s.asksAnew[0] {
			s.ask("workspace/inlayHint/refresh", json.Nothing())
		}
	}
}

// refused returns why a request gets no answer, or 0. What has arrived behind it is looked at: a request that was
// cancelled, or that is about a text which has changed since, needs no work.
func (s *Server) refused(m message) (int, string) {
	switch {
	case s.over:
		return invalidRequest, "the server was told to end"
	case !s.started && m.method != "initialize":
		return notInitialized, "the first request is `initialize`"
	case s.started && m.method == "initialize":
		return invalidRequest, "the server is started already"
	}
	uri := m.params.At("textDocument", "uri").Text
	for _, later := range s.queue {
		if later.method == "$/cancelRequest" && same(later.params.Get("id"), m.id) {
			return requestCancelled, "the request was cancelled"
		}
		if (later.method == "textDocument/didChange" || later.method == "textDocument/didClose") && uri != "" && later.params.At("textDocument", "uri").Text == uri {
			return contentModified, changedSince
		}
	}
	return 0, ""
}

const changedSince = "the text has changed since"

// same reports whether two requests have one number.
func same(a json.Value, b json.Value) bool {
	return a.Kind == b.Kind && a.Text == b.Text
}

// giveUp refuses those of the waiting requests that need no answer any more.
func (s *Server) giveUp(which func(m message) bool, code int, why string) {
	left := []message{}
	for _, m := range s.waiting {
		if which(m) {
			s.send(refusal(m.id, code, why))
			continue
		}
		left = append(left, m)
	}
	s.waiting = left
}

// outdated refuses the requests that wait for a check of a text that has changed, or that is no longer open.
func (s *Server) outdated(uri string) {
	s.giveUp(func(m message) bool { return m.params.At("textDocument", "uri").Text == uri }, contentModified, changedSince)
}

// answerWaiting answers the requests that waited for a check, those whose text is checked by now.
func (s *Server) answerWaiting() {
	list := s.waiting
	s.waiting = []message{}
	for _, m := range list {
		s.handle(m)
	}
}

// greet answers `initialize`: what the client can do is noted, and it is told what the server can.
func (s *Server) greet(params json.Value) json.Value {
	s.started = true
	can := params.Get("capabilities")
	for _, encoding := range can.At("general", "positionEncodings").Items {
		s.wide = s.wide && encoding.Text != "utf-8"
	}
	text := can.Get("textDocument")
	s.related = text.At("publishDiagnostics", "relatedInformation").True
	s.nested = text.At("documentSymbol", "hierarchicalDocumentSymbolSupport").True
	s.prepares = text.At("rename", "prepareSupport").True
	s.changes = can.At("workspace", "workspaceEdit", "documentChanges").True
	s.watches = can.At("workspace", "didChangeWatchedFiles", "dynamicRegistration").True
	s.asksAnew = [2]bool{can.At("workspace", "inlayHint", "refreshSupport").True, can.At("workspace", "semanticTokens", "refreshSupport").True}
	s.configure(params.Get("initializationOptions"))
	encoding := "utf-8"
	if s.wide {
		encoding = "utf-16"
	}
	yes := json.Flag(true)
	rename := yes
	if s.prepares {
		rename = json.New().With("prepareProvider", yes)
	}
	server := json.New().
		With("positionEncoding", json.Str(encoding)).
		With("textDocumentSync", json.New().With("openClose", yes).With("change", json.Int(2))).
		With("codeActionProvider", json.New().With("codeActionKinds", json.Strings([]string{quickFix, fixAll}))).
		With("hoverProvider", yes).
		With("definitionProvider", yes).
		With("typeDefinitionProvider", yes).
		With("referencesProvider", yes).
		With("documentHighlightProvider", yes).
		With("documentSymbolProvider", yes).
		With("renameProvider", rename).
		With("inlayHintProvider", yes).
		With("semanticTokensProvider", json.New().
			With("legend", json.New().With("tokenTypes", json.Strings(tokenTypes)).With("tokenModifiers", json.Strings(tokenModifiers))).
			With("full", yes))
	return json.New().
		With("capabilities", server).
		With("serverInfo", json.New().With("name", json.Str("cb")).With("version", json.Str(s.version)))
}

// configure takes the settings that are named in what the client sends.
func (s *Server) configure(v json.Value) {
	switch v.Get("hints").Text {
	case "off":
		s.opts.Hints = build.NoHints
	case "own":
		s.opts.Hints = build.OwnHints
	case "all":
		s.opts.Hints = build.AllHints
	}
	if moved := v.At("inlayHints", "moved"); moved.Kind == json.Bool {
		s.inlay.moved = moved.True
	}
	if freed := v.At("inlayHints", "freed"); freed.Kind == json.Bool {
		s.inlay.freed = freed.True
	}
}

// watch asks the client to tell of files that change on the disk, where it can be asked.
func (s *Server) watch() {
	if !s.watches {
		return
	}
	watchers := []json.Value{}
	for _, glob := range []string{"**/*" + build.Extension, "**/" + load.ModFile, "**/*.h", "**/*.c"} {
		watchers = append(watchers, json.New().With("globPattern", json.Str(glob)))
	}
	registration := json.New().
		With("id", json.Str("files")).
		With("method", json.Str("workspace/didChangeWatchedFiles")).
		With("registerOptions", json.New().With("watchers", json.List(watchers)))
	s.ask("client/registerCapability", json.New().With("registrations", json.List([]json.Value{registration})))
}

// ask sends a request to the client. Nothing depends on what it answers.
func (s *Server) ask(method string, params json.Value) {
	s.asked++
	m := json.New().With("jsonrpc", json.Str("2.0")).With("id", json.Int(s.asked)).With("method", json.Str(method))
	if params.Kind != json.Null {
		m = m.With("params", params)
	}
	s.send(m)
}

// askAnew has the client ask again for what it shows between the words and for their colours, where a check may have
// changed that for a file whose text is as it was.
func (s *Server) askAnew(key string) {
	any := false
	for i, d := range s.docs {
		if d.unit == key && d.shown {
			s.docs[i].shown, any = false, true
		}
	}
	for i, method := range []string{"workspace/inlayHint/refresh", "workspace/semanticTokens/refresh"} {
		if any && s.asksAnew[i] {
			s.ask(method, json.Nothing())
		}
	}
}

// opened takes a file that the editor shows. The editor has its text from here on, and not the disk.
func (s *Server) opened(d json.Value) {
	uri := d.Get("uri").Text
	version, _ := d.Get("version").Int()
	path, _ := pathOf(uri)
	s.closed(uri) // an editor that opens a file twice has made a mistake
	was, onDisk := s.texts().Read(path)
	s.docs = append(s.docs, doc{uri: uri, path: path, version: version, text: linesOf(d.Get("text").Text)})
	if path == "" {
		return
	}
	if onDisk != nil || was != d.Get("text").Text {
		s.staleFor(path, onDisk != nil, restOpened)
	}
	if s.docs[len(s.docs)-1].source() {
		s.place(len(s.docs)-1, restOpened)
	}
}

// changed takes the changes of a text, each made to what the one before it left.
func (s *Server) changed(params json.Value) {
	i := s.docOf(params.At("textDocument", "uri").Text)
	if i < 0 {
		return
	}
	s.outdated(s.docs[i].uri)
	d := s.docs[i]
	d.shown = false
	d.version, _ = params.At("textDocument", "version").Int()
	for _, change := range params.Get("contentChanges").Items {
		text := change.Get("text").Text
		if span, part := d.text.spanOf(change.Get("range"), s.wide); part {
			text = d.text.text[:span.Start] + text + d.text.text[span.End:]
		}
		d.text = linesOf(text)
	}
	s.docs[i] = d
	if d.path != "" {
		s.staleFor(d.path, false, restChanged)
	}
}

// closed forgets a file: the disk has its text again.
func (s *Server) closed(uri string) {
	i := s.docOf(uri)
	if i < 0 {
		return
	}
	s.outdated(uri)
	d, left := s.docs[i], []doc{}
	for k, other := range s.docs {
		if k != i {
			left = append(left, other)
		}
	}
	s.docs = left
	if d.path == "" {
		return
	}
	if text, err := s.texts().Read(d.path); err != nil || text != d.text.text {
		s.staleFor(d.path, err != nil, restChanged)
	}
	s.leave(d.unit)
}

// touched takes what has happened to files on the disk. What is open in the editor has its text from there.
func (s *Server) touched(changes []json.Value) {
	const changed = 2
	for _, change := range changes {
		path, is := pathOf(change.Get("uri").Text)
		if !is || s.docAt(path) >= 0 {
			continue
		}
		kind, _ := change.Get("type").Int()
		s.staleFor(path, kind != changed, restChanged)
	}
}

// docOf returns the place of an open file in the list, by its URI, or -1.
func (s *Server) docOf(uri string) int {
	for i, d := range s.docs {
		if d.uri == uri {
			return i
		}
	}
	return -1
}

// docAt is docOf by the path of the file.
func (s *Server) docAt(path string) int {
	for i, d := range s.docs {
		if d.path != "" && d.path == path {
			return i
		}
	}
	return -1
}

// texts returns what the open files hold, for the passes that read them.
func (s *Server) texts() load.Texts {
	texts := s.opts.Texts
	for _, d := range s.docs {
		if d.path != "" {
			texts = texts.With(d.path, d.text.text)
		}
	}
	return texts
}
