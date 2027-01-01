package lsp

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/meaning"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// The kinds of code action.
const (
	quickFix = "quickfix"
	fixAll   = "source.fixAll.comeback"
)

// place is what a request is about: an open file, the unit that it is checked in, and where the file begins in the text
// of the unit.
type place struct {
	doc   int
	unit  int
	start int
	known bool // the unit was read, and the file is a part of it
}

// request does what a request asks for, and answers it.
func (s *Server) request(m message) {
	patient := false
	switch m.method {
	case "initialize":
		s.send(answer(m.id, s.greet(m.params)))
		return
	case "shutdown":
		s.over = true
		s.send(answer(m.id, json.Nothing()))
		return
	case "textDocument/documentSymbol":
		// The declarations are read from the text alone, so they are there while a program is written.
		if at := s.docOf(m.params.At("textDocument", "uri").Text); at >= 0 && s.docs[at].source() {
			s.send(answer(m.id, s.symbols(s.docs[at])))
			return
		}
		s.send(answer(m.id, json.Nothing()))
		return
	case "textDocument/codeAction", "textDocument/inlayHint", "textDocument/semanticTokens/full", "textDocument/documentHighlight":
		patient = true // the editor asks by itself, after every change
	case "textDocument/hover", "textDocument/definition", "textDocument/typeDefinition", "textDocument/references", "textDocument/rename", "textDocument/prepareRename":
	default:
		s.send(refusal(m.id, methodNotFound, "cb lsp does not know the request `"+m.method+"`"))
		return
	}
	doc := s.docOf(m.params.At("textDocument", "uri").Text)
	if doc < 0 || s.docs[doc].path == "" || !s.docs[doc].source() && m.method != "textDocument/codeAction" {
		s.send(answer(m.id, json.Nothing()))
		return
	}
	if at := s.unitFor(doc); at >= 0 && s.units[at].stale {
		if patient {
			s.waiting = append(s.waiting, m)
			return
		}
		s.refresh(at)
	}
	p := s.placeOf(doc)
	switch m.method {
	case "textDocument/codeAction":
		s.send(answer(m.id, s.actions(p, m.params)))
	case "textDocument/inlayHint", "textDocument/semanticTokens/full":
		if !p.known || !s.units[p.unit].open.Read || len(s.units[p.unit].names.Names) == 0 && diag.Failed(s.units[p.unit].open.Diags) {
			// The editor keeps what it shows until the text can be read again.
			s.send(refusal(m.id, serverCancelled, "the program cannot be read as it is"))
			return
		}
		s.docs[doc].shown = true
		if m.method == "textDocument/inlayHint" {
			s.send(answer(m.id, s.inlayHints(p, m.params.Get("range"))))
			return
		}
		s.send(answer(m.id, s.tokens(p)))
	default:
		s.aboutName(m, p)
	}
}

// placeOf finds an open file in what was read for its unit.
func (s *Server) placeOf(doc int) place {
	p := place{doc: doc, unit: s.unitFor(doc)}
	if p.unit < 0 {
		return p
	}
	for _, part := range s.units[p.unit].open.File.Parts() {
		if !part.Held && absolute(part.Path) == s.docs[doc].path && part.Text == s.docs[doc].text.text {
			p.start, p.known = part.Start, true
		}
	}
	return p
}

// aboutName answers a request about the name at a place.
func (s *Server) aboutName(m message, p place) {
	at, is := s.docs[p.doc].text.offsetOf(m.params.Get("position"), s.wide)
	if !is {
		s.send(refusal(m.id, invalidParams, "the request names no place"))
		return
	}
	if !p.known {
		if m.method == "textDocument/rename" {
			s.send(refusal(m.id, requestFailed, "a name can be given to nothing in a program that `cb` cannot read"))
			return
		}
		s.send(answer(m.id, json.Nothing()))
		return
	}
	u := s.units[p.unit]
	n, found := u.names.At(p.start + at)
	if found && u.open.File.Part(n.Span.Start).Start != p.start {
		found = false
	}
	if !found {
		if m.method == "textDocument/rename" {
			s.send(refusal(m.id, requestFailed, "there is no name here that `cb` knows"))
			return
		}
		s.send(answer(m.id, json.Nothing()))
		return
	}
	switch m.method {
	case "textDocument/hover":
		text := json.New().With("kind", json.Str("markdown")).With("value", json.Str(s.about(u, n)))
		s.send(answer(m.id, json.New().With("contents", text).With("range", s.rangeIn(u, n.Span))))
	case "textDocument/definition":
		s.send(answer(m.id, s.location(u, u.names.Things[n.Thing])))
	case "textDocument/typeDefinition":
		s.send(answer(m.id, s.location(u, typeOf(u, n))))
	case "textDocument/documentHighlight":
		list := []json.Value{}
		for _, use := range u.names.Uses(n.Thing) {
			if u.open.File.Part(use.Span.Start).Start == p.start {
				list = append(list, json.New().With("range", s.rangeIn(u, use.Span)))
			}
		}
		s.send(answer(m.id, json.List(list)))
	case "textDocument/references":
		list := []json.Value{}
		for _, use := range s.everywhere(p.unit, n.Thing).uses {
			if !use.declares || m.params.At("context", "includeDeclaration").True {
				list = append(list, json.New().With("uri", json.Str(s.uri(use.path))).With("range", use.where.rangeOf(use.span, s.wide)))
			}
		}
		s.send(answer(m.id, json.List(list)))
	case "textDocument/prepareRename":
		if why := s.unnamable(u, u.names.Things[n.Thing]); why != "" {
			s.send(refusal(m.id, requestFailed, why))
			return
		}
		s.send(answer(m.id, json.New().With("range", s.rangeIn(u, n.Span)).With("placeholder", json.Str(u.open.File.Slice(n.Span)))))
	case "textDocument/rename":
		edit, why := s.rename(p.unit, n.Thing, m.params.Get("newName").Text)
		if why != "" {
			s.send(refusal(m.id, requestFailed, why))
			return
		}
		s.send(answer(m.id, edit))
	}
}

// rangeIn returns a span of a unit's text as a range in the file that it is in.
func (s *Server) rangeIn(u unit, span source.Span) json.Value {
	return linesOf(u.open.File.Part(span.Start).Text).rangeOf(u.open.File.Local(span), s.wide)
}

// location returns where a thing is declared, or nothing for what no file of the program declares.
func (s *Server) location(u unit, thing meaning.Thing) json.Value {
	if thing.At.End == 0 || thing.Held {
		return json.Nothing()
	}
	path := absolute(u.open.File.Part(thing.At.Start).Path)
	return json.New().With("uri", json.Str(s.uri(path))).With("range", s.rangeIn(u, thing.At))
}

// actions returns the changes that the messages at a place offer, and, where the client asks for it, all changes that
// cb fix would make.
func (s *Server) actions(p place, params json.Value) json.Value {
	list := []json.Value{}
	if !p.known {
		return json.List(list)
	}
	wanted := func(kind string) bool {
		only := params.At("context", "only").Items
		for _, one := range only {
			if one.Text == kind || strings.HasPrefix(kind, one.Text+".") {
				return true
			}
		}
		return len(only) == 0 && kind == quickFix // what changes the whole file is made when it is asked for
	}
	u := s.units[p.unit]
	at, is := s.docs[p.doc].text.spanOf(params.Get("range"), s.wide)
	for i, d := range u.open.Diags {
		if !is || !wanted(quickFix) || d.Unlocated {
			continue
		}
		span := source.Span{Start: d.Primary.Span.Start - p.start, End: d.Primary.Span.End - p.start}
		if span.Start > at.End || span.End < at.Start {
			continue
		}
		sure, only := d.Sure()
		for _, fix := range d.Fixes {
			edits := []change{s.changeOf(u.open.File, fix.Span, fix.Replacement)}
			for _, e := range fix.Also {
				edits = append(edits, s.changeOf(u.open.File, e.Span, e.Replacement))
			}
			title := fix.Text
			if title == "" {
				title = d.Message
			}
			if text := strings.TrimSpace(fix.Replacement); len(fix.Also) == 0 && text != "" && len(text) <= 40 && !strings.Contains(text, "\n") && !strings.Contains(title, "`") {
				title += ": `" + text + "`" // the editor shows the title alone
			}
			action := json.New().
				With("title", json.Str(title)).
				With("kind", json.Str(quickFix)).
				With("diagnostics", json.List([]json.Value{u.said[i].value}))
			if only && sure.Span == fix.Span {
				action = action.With("isPreferred", json.Flag(true))
			}
			list = append(list, action.With("edit", s.edit(edits)))
		}
	}
	if wanted(fixAll) {
		opts := s.opts
		opts.Source, opts.More, opts.Target, opts.Texts = s.shown(u.sources[0]), []string{}, u.on, s.texts()
		for _, more := range u.sources[1:] {
			opts.More = append(opts.More, s.shown(more))
		}
		edits := []change{}
		for _, file := range build.Mended(opts) {
			start, end, text := difference(file.Before, file.After)
			edits = append(edits, change{path: absolute(file.Path), where: linesOf(file.Before), span: source.Span{Start: start, End: end}, text: text})
		}
		if len(edits) > 0 {
			list = append(list, json.New().With("title", json.Str("make every change that `cb fix` makes")).With("kind", json.Str(fixAll)).With("edit", s.edit(edits)))
		}
	}
	return json.List(list)
}

// difference returns the part of a text that another one has in another way, and what stands there.
func difference(before string, after string) (int, int, string) {
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	for start > 0 && !starts(before, start) {
		start--
	}
	end, behind := len(before), len(after)
	for end > start && behind > start && before[end-1] == after[behind-1] {
		end--
		behind--
	}
	for end < len(before) && !starts(before, end) {
		end++
		behind++
	}
	return start, end, after[start:behind]
}

// starts reports whether a character begins at an offset.
func starts(text string, at int) bool {
	return at >= len(text) || text[at]&0xC0 != 0x80
}

// change is one change of a file.
type change struct {
	path  string
	where lines
	span  source.Span
	text  string
}

func (s *Server) changeOf(file source.File, span source.Span, text string) change {
	part := file.Part(span.Start)
	return change{path: absolute(part.Path), where: linesOf(part.Text), span: file.Local(span), text: text}
}

// edit returns the changes of one or several files as the protocol has them.
func (s *Server) edit(changes []change) json.Value {
	paths, edits := []string{}, [][]json.Value{}
	for _, c := range changes {
		at := -1
		for i, path := range paths {
			if path == c.path {
				at = i
			}
		}
		if at < 0 {
			at = len(paths)
			paths = append(paths, c.path)
			edits = append(edits, []json.Value{})
		}
		edits[at] = append(edits[at], json.New().With("range", c.where.rangeOf(c.span, s.wide)).With("newText", json.Str(c.text)))
	}
	if !s.changes {
		files := json.New()
		for i, path := range paths {
			files = files.With(s.uri(path), json.List(edits[i]))
		}
		return json.New().With("changes", files)
	}
	files := []json.Value{}
	for i, path := range paths {
		version := json.Nothing()
		if at := s.docAt(path); at >= 0 {
			version = json.Int(s.docs[at].version)
		}
		files = append(files, json.New().
			With("textDocument", json.New().With("uri", json.Str(s.uri(path))).With("version", version)).
			With("edits", json.List(edits[i])))
	}
	return json.New().With("documentChanges", json.List(files))
}

// use is a place that names a thing.
type use struct {
	path     string
	where    lines
	span     source.Span // in the file
	declares bool
}

// found is every use of a thing that the server can see, and the units that were asked for it.
type found struct {
	uses  []use
	units []unit
	wrong string // a file that names it and cannot be checked, which leaves the list open
}

// everywhere returns the places that name a thing. What only its own unit can name is found there. What other packages
// and other files of the directory can name is asked of all units that write the name, made for this where no file of
// them is open.
func (s *Server) everywhere(at int, thing int32) found {
	u := s.units[at]
	t := u.names.Things[thing]
	out := found{uses: usesIn(u, thing), units: []unit{u}}
	if t.Held || t.At.End == 0 || local(u, t) {
		return out
	}
	home := u.open.File.Part(t.At.Start)
	path, span := absolute(home.Path), u.open.File.Local(t.At)
	seen := map[string]bool{}
	for _, f := range u.files {
		seen[f] = true
	}
	if len(u.sources) == 1 && u.sources[0] != u.dir {
		return out // a file that is a program by itself
	}
	for _, file := range s.naming(t.Name, path) {
		if seen[file] {
			continue
		}
		other := s.planned(file)
		if known := s.unitOf(other.key); known >= 0 && !s.units[known].stale {
			other = s.units[known]
		} else {
			other = s.checked(other)
		}
		names := false
		for i, one := range other.names.Things {
			if one.At.End > 0 && !one.Held && other.open.File.Local(one.At) == span && absolute(other.open.File.Part(one.At.Start).Path) == path {
				names = true
				for _, found := range usesIn(other, int32(i)) {
					known := false
					for _, have := range out.uses {
						known = known || have.path == found.path && have.span == found.span
					}
					if !known {
						out.uses = append(out.uses, found)
					}
				}
			}
		}
		if diag.Failed(other.open.Diags) {
			out.wrong = file
		}
		if names || diag.Failed(other.open.Diags) {
			out.units = append(out.units, other)
		}
		for _, f := range other.files {
			seen[f] = true
		}
	}
	return out
}

func usesIn(u unit, thing int32) []use {
	out := []use{}
	for _, n := range u.names.Uses(thing) {
		part := u.open.File.Part(n.Span.Start)
		out = append(out, use{path: absolute(part.Path), where: linesOf(part.Text), span: u.open.File.Local(n.Span), declares: n.Declares})
	}
	return out
}

// local reports whether only the function that declares a thing can name it, or only the file that imports it.
func local(u unit, t meaning.Thing) bool {
	switch t.Kind {
	case meaning.Label, meaning.TypeParam, meaning.Package, meaning.Failure, meaning.Predeclared:
		return true
	case meaning.Var, meaning.Const, meaning.Type:
		return t.Object == 0 || u.open.Info.Objects[t.Object].Func >= 0
	}
	return false
}

// naming returns the source files that write a name: those of the module, or of the directory for a program without one.
func (s *Server) naming(name string, path string) []string {
	const most = 5000 // directories
	texts, root := s.texts(), filepath.Dir(path)
	for dir := root; ; dir = filepath.Dir(dir) {
		if _, err := texts.Read(filepath.Join(dir, "cb.mod")); err == nil {
			root = dir
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	_, err := texts.Read(filepath.Join(root, "cb.mod"))
	out, dirs := []string{}, []string{root}
	for i := 0; i < len(dirs) && i < most; i++ {
		entries, _ := texts.List(dirs[i])
		for _, e := range entries {
			full := filepath.Join(dirs[i], e.Name)
			if e.Dir {
				if err == nil && !strings.HasPrefix(e.Name, ".") && !strings.HasPrefix(e.Name, "_") {
					dirs = append(dirs, full)
				}
				continue
			}
			if !strings.HasSuffix(e.Name, build.Extension) || strings.HasPrefix(e.Name, "_") || strings.HasPrefix(e.Name, ".") {
				continue
			}
			if text, err := texts.Read(full); err == nil && writes(text, name) {
				out = append(out, full)
			}
		}
	}
	return out
}

// writes reports whether a text has a name as a word of its own.
func writes(text string, name string) bool {
	if !strings.Contains(text, name) {
		return false
	}
	file := source.New("", text)
	toks, _ := syntax.Lex(file)
	for _, t := range toks {
		if t.Kind == syntax.Ident && file.Slice(t.Span) == name {
			return true
		}
	}
	return false
}
