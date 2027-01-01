package lsp

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/meaning"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// unit is what is checked together: a package, or one file where the files of a directory are programs of their own.
type unit struct {
	key     string
	dir     string   // the directory of the package
	sources []string // what cb check would be given: the directory, or the files
	on      target.Target
	stale   bool
	asked   bool // it was checked once
	due     int  // when it is checked, where it is stale
	open    build.Opened
	names   meaning.Table
	files   []string // the files that were read, by their paths from the root
	said    []said
}

// said is a message of cb as the editor gets it, and the file that it stands in.
type said struct {
	path    string
	value   json.Value
	text    string
	mistake string // its place and its code
}

// kinds of machines whose files an editor may have open while cb runs on another one.
var elsewhere = [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}}

// planned returns the unit that a file belongs to, without anything known of it.
func (s *Server) planned(path string) unit {
	dir, name := filepath.Dir(path), filepath.Base(path)
	texts := s.texts()
	text, _ := texts.Read(path)
	u := unit{dir: dir, sources: []string{path}, on: target.Or(s.opts.Target), stale: true}
	test := strings.HasSuffix(name, "_test"+build.Extension)
	if load.WhyLeftOut(name, text, u.on) != "" {
		others := []target.Target{}
		for _, on := range elsewhere {
			other := target.Native
			other.System, other.Processor, other.Name = on[0], on[1], on[0]+"/"+on[1]
			others = append(others, other)
		}
		others = append(others, target.Others()...)
		for _, on := range others {
			if load.WhyLeftOut(name, text, on) == "" {
				u.on = on
				break
			}
		}
	}
	entries, err := texts.List(dir)
	hidden := strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")
	if err != nil || hidden {
		return u.keyed()
	}
	files, programs := []string{}, 0
	for _, e := range entries {
		if e.Dir || !strings.HasSuffix(e.Name, build.Extension) || strings.HasPrefix(e.Name, "_") || strings.HasPrefix(e.Name, ".") || strings.HasSuffix(e.Name, "_test"+build.Extension) {
			continue
		}
		text, err := texts.Read(filepath.Join(dir, e.Name))
		if err != nil || load.WhyLeftOut(e.Name, text, u.on) != "" {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name))
		if strings.HasPrefix(text, "func main(") || strings.Contains(text, "\nfunc main(") {
			programs++
		}
		if programs > 1 {
			break
		}
	}
	switch {
	case programs > 1:
		return u.keyed() // each file is a program of its own
	case test:
		files = append(files, path)
		u.sources = files
	default:
		u.sources = []string{dir}
	}
	return u.keyed()
}

func (u unit) keyed() unit {
	u.key = u.on.Name + "\n" + strings.Join(u.sources, "\n")
	return u
}

// place puts an open file into its unit, which is made where there is none yet.
func (s *Server) place(i int, rest int) {
	u := s.planned(s.docs[i].path)
	was := s.docs[i].unit
	s.docs[i].unit = u.key
	if s.unitOf(u.key) < 0 {
		u.due = s.now + rest
		s.units = append(s.units, u)
	}
	if was != "" && was != u.key {
		s.leave(was)
	}
}

// leave drops a unit of which no file is open any more, with what was said of its files.
func (s *Server) leave(key string) {
	for _, d := range s.docs {
		if d.unit == key {
			return
		}
	}
	left, touched := []unit{}, []string{}
	for _, u := range s.units {
		if u.key != key {
			left = append(left, u)
			continue
		}
		touched = s.concerned(u)
	}
	s.units = left
	s.publish(touched)
}

// unitFor returns the unit that says something of an open file: its own, or the first that reads it.
func (s *Server) unitFor(doc int) int {
	if s.docs[doc].source() {
		return s.unitOf(s.docs[doc].unit)
	}
	for i, u := range s.units {
		for _, file := range u.files {
			if file == s.docs[doc].path {
				return i
			}
		}
	}
	return -1
}

func (s *Server) unitOf(key string) int {
	for i, u := range s.units {
		if u.key == key {
			return i
		}
	}
	return -1
}

// staleFor has the units checked again that a file may have a part in. fresh is set for one that is new or gone: what
// was not found before may be there now.
func (s *Server) staleFor(path string, fresh bool, rest int) {
	dir := filepath.Dir(path)
	for i, u := range s.units {
		reads := fresh || u.dir == dir || filepath.Base(path) == load.ModFile
		for _, f := range u.files {
			reads = reads || filepath.Dir(f) == dir
		}
		if reads {
			s.units[i].stale, s.units[i].due = true, s.now+rest
		}
	}
}

func (s *Server) staleAll() {
	for i := range s.units {
		s.units[i].stale, s.units[i].due = true, s.now
	}
}

// refresh checks a unit, and tells the editor what cb says.
func (s *Server) refresh(at int) {
	key := s.units[at].key
	// The files of the directory may be one package now, or no longer.
	for i, d := range s.docs {
		if d.unit == key {
			s.place(i, 0)
		}
	}
	at = s.unitOf(key)
	if at < 0 {
		return
	}
	u := s.units[at]
	touched := s.concerned(u)
	u = s.checked(u)
	s.units[at] = u
	touched = append(touched, s.concerned(u)...)
	s.publish(touched)
	s.askAnew(key)
}

// checked returns a unit with what cb says of it now.
func (s *Server) checked(u unit) unit {
	opts := s.opts
	opts.Source, opts.More, opts.Target, opts.Texts = s.shown(u.sources[0]), []string{}, u.on, s.texts()
	for _, more := range u.sources[1:] {
		opts.More = append(opts.More, s.shown(more))
	}
	u.stale, u.asked = false, true
	u.open = build.Open(opts)
	u.names = meaning.Of(u.open.Tree, u.open.Info)
	files := []string{}
	for _, part := range u.open.File.Parts() {
		if !part.Held {
			files = append(files, absolute(part.Path))
		}
	}
	if len(files) > 0 {
		u.files = files // what could not be read is not forgotten
	}
	u.said = []said{}
	texts := make([]lines, len(u.open.File.Parts()))
	for _, d := range u.open.Diags {
		u.said = append(u.said, s.say(u, d, texts))
	}
	return u
}

// shown returns the path of a file as cb check would be given it, so that messages name files as they do there.
func (s *Server) shown(path string) string {
	if cwd, err := host.WorkingDirectory(); err == nil {
		if short, err := filepath.Rel(cwd, path); err == nil && short != ".." && !strings.HasPrefix(short, "../") {
			return short
		}
	}
	return path
}

func absolute(path string) string {
	if full, err := host.Abs(path); err == nil {
		return full
	}
	return path
}

// say returns a message as the protocol has it. The text is what cb prints without the lines of the program: the
// headline, what stands at the place, the notes and the helps.
func (s *Server) say(u unit, d diag.Diagnostic, texts []lines) said {
	file, text := u.open.File, []string{d.Message}
	path, where := u.sources[0], json.New().With("start", point(0, 0)).With("end", point(0, 0))
	if at := s.docIn(u); at >= 0 {
		path = s.docs[at].path
	}
	if !d.Unlocated {
		if part := file.Part(d.Primary.Span.Start); part.Held {
			text = append(text, named(file, d.Primary.Span))
		} else {
			path, where = absolute(part.Path), textAt(file, d.Primary.Span, texts).rangeOf(file.Local(d.Primary.Span), s.wide)
		}
		if d.Primary.Text != "" {
			text = append(text, d.Primary.Text)
		}
	}
	related := []json.Value{}
	for _, label := range d.Related {
		part := file.Part(label.Span.Start)
		if part.Held || !s.related {
			line := named(file, label.Span)
			if label.Text != "" {
				line += ": " + label.Text
			}
			text = append(text, line)
			continue
		}
		at := json.New().With("uri", json.Str(s.uri(absolute(part.Path)))).With("range", textAt(file, label.Span, texts).rangeOf(file.Local(label.Span), s.wide))
		related = append(related, json.New().With("location", at).With("message", json.Str(label.Text)))
	}
	for _, note := range d.Notes {
		text = append(text, "note: "+note)
	}
	for _, help := range d.Help {
		text = append(text, "help: "+help)
	}
	for _, fix := range d.Fixes {
		if fix.Text != "" {
			text = append(text, "help: "+fix.Text)
		}
	}
	severity := 1
	switch {
	case d.Hint:
		severity = 4
	case d.Warning:
		severity = 2
	}
	v := json.New().
		With("range", where).
		With("severity", json.Int(severity)).
		With("code", json.Str(d.Code)).
		With("source", json.Str("cb")).
		With("message", json.Str(strings.Join(text, "\n")))
	if len(related) > 0 {
		v = v.With("relatedInformation", json.List(related))
	}
	return said{path: path, value: v, text: v.Write(), mistake: where.Write() + d.Code}
}

func point(line int, character int) json.Value {
	return json.New().With("line", json.Int(line)).With("character", json.Int(character))
}

// named returns a place as cb names it.
func named(file source.File, span source.Span) string {
	path, line, column := file.Where(span.Start)
	return "at " + path + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
}

// textAt returns the text of the file that a place is in, whose lines are found once for all messages.
func textAt(file source.File, span source.Span, texts []lines) lines {
	at := file.Index(span.Start)
	if at < 0 || at >= len(texts) {
		return linesOf(file.Text)
	}
	if len(texts[at].starts) == 0 {
		texts[at] = linesOf(file.Parts()[at].Text)
	}
	return texts[at]
}

// docIn returns an open file of a unit, or -1.
func (s *Server) docIn(u unit) int {
	for i, d := range s.docs {
		if d.unit == u.key {
			return i
		}
	}
	return -1
}

// uri returns the URI of a file: as the editor writes it, where the file is open there.
func (s *Server) uri(path string) string {
	if i := s.docAt(path); i >= 0 {
		return s.docs[i].uri
	}
	return uriOf(path)
}

// concerned returns the files whose messages may be others after a unit was checked or dropped: those that it has
// something to say of, and those of its directory that another one speaks of, which it decides over.
func (s *Server) concerned(u unit) []string {
	paths := []string{}
	for _, one := range u.said {
		paths = append(paths, one.path)
	}
	for _, other := range s.units {
		for _, one := range other.said {
			if filepath.Dir(one.path) == u.dir {
				paths = append(paths, one.path)
			}
		}
	}
	return paths
}

// publish tells the editor what is said of some files, of each where it is not what it was told before.
func (s *Server) publish(paths []string) {
	sort.Strings(paths)
	for i, path := range paths {
		if i > 0 && paths[i-1] == path {
			continue
		}
		list, text := s.messages(path)
		known, was := -1, ""
		for k, p := range s.published {
			if p.path == path {
				known, was = k, p.text
			}
		}
		if text == was {
			continue
		}
		if known < 0 {
			s.published = append(s.published, published{path: path, text: text})
		} else {
			s.published[known].text = text
		}
		params := json.New().With("uri", json.Str(s.uri(path)))
		if at := s.docAt(path); at >= 0 {
			params = params.With("version", json.Int(s.docs[at].version))
		}
		s.send(notice("textDocument/publishDiagnostics", params.With("diagnostics", json.List(list))))
	}
}

// messages returns what is said of a file, each message once. The units of its own directory decide where there are any:
// what another package says of it may be from before a change. Where the file is checked with the tests of its package as
// well, a second message about a mistake that the package has said already is left out: it can be worded in another way.
func (s *Server) messages(path string) ([]json.Value, string) {
	own := false
	for _, u := range s.units {
		own = own || u.dir == filepath.Dir(path) && u.asked
	}
	list, texts, seen := []json.Value{}, []string{}, map[string]bool{}
	for _, whole := range []bool{true, false} {
		for _, u := range s.units {
			if own && u.dir != filepath.Dir(path) || (u.sources[0] == u.dir) != whole {
				continue
			}
			here := []string{}
			for _, one := range u.said {
				if one.path != path || seen[one.text] || seen[one.mistake] {
					continue
				}
				seen[one.text] = true
				here = append(here, one.mistake)
				list = append(list, one.value)
				texts = append(texts, one.text)
			}
			for _, mistake := range here {
				seen[mistake] = true
			}
		}
	}
	return list, strings.Join(texts, "\n")
}
