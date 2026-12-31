package build

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/hint"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/repair"
	"github.com/comeback-lang/comeback/internal/source"
)

// maxRounds is how often Fix checks the package anew once it has made changes. Each round leaves a text
// that was not there before, so the end comes by itself long before: the limit is for changes that make
// work for each other without end.
const maxRounds = 100

// Fixed is what Fix did to a package.
type Fixed struct {
	Changes string // for standard output: a line for each change, or the changes as a diff
	Report  string // for standard error: the messages that are left
	OK      bool   // the package is correct now
}

// Fix checks a package as Check does and makes the changes that its errors offer, for as long as there are
// some to make. A change is made where it is the only help that a message gives, and where it is no choice
// of the programmer's (see Sure of package diag). The package is checked again after every step, in
// memory, and a step that does not repair what it was made for is not kept. The files are written once, at
// the end; with show they are left as they are, and the changes come back as a diff.
func Fix(opts Options, show bool) Fixed {
	m := mend(opts)
	return finish(m.opts, m.file, m.diags, m.before, m.made, show)
}

// Rewritten is a file that Mended has changed.
type Rewritten struct {
	Path   string // as the messages show it
	Before string
	After  string
}

// Mended does what Fix does, and hands over what the files would hold, for an editor that writes them itself.
func Mended(opts Options) []Rewritten {
	m, out := mend(opts), []Rewritten{}
	for _, path := range repair.Files(m.made) {
		after, _ := m.opts.Texts.Held(path)
		out = append(out, Rewritten{Path: path, Before: m.before[path], After: after})
	}
	return out
}

// mending is what came of the changes that a package offers: the options hold the texts as they are then.
type mending struct {
	opts   Options
	file   source.File
	diags  []diag.Diagnostic // what is left
	made   []repair.Change
	before map[string]string // the texts that were read, of the files that are changed
}

func mend(opts Options) mending {
	_, file, diags := analyze(opts, false)
	made, refused := []repair.Change{}, []repair.Change{}
	seen := map[string]bool{inMemory(opts.Texts): true}
	before := map[string]string{}
	for round := 0; round < maxRounds; round++ {
		step := repair.Together(open(file, diags, opts, refused))
		if len(step) == 0 {
			break
		}
		for len(step) > 0 {
			after := opts
			for _, path := range repair.Files(step) {
				after.Texts = after.Texts.With(path, repair.Apply(path, textOf(file, path), step))
			}
			state := inMemory(after.Texts)
			if !seen[state] {
				_, next, left := analyze(after, false)
				if repaired(step, diags, left) {
					for _, path := range repair.Files(step) {
						if _, known := before[path]; !known {
							before[path] = textOf(file, path)
						}
					}
					made = repair.Follow(made, step)
					made = append(made, repair.Follow(step, step)...)
					refused = repair.Follow(refused, step)
					seen[state] = true
					opts, file, diags = after, next, left
					break
				}
			}
			// Half of the changes are tried, until the one is found that has to be left out.
			if len(step) == 1 {
				refused = append(refused, step[0])
			}
			step = repair.Start(step, len(step)/2)
		}
	}
	return mending{opts: opts, file: file, diags: diags, made: made, before: before}
}

// open returns the changes that Fix may make but for those that it tried and gave up.
func open(file source.File, diags []diag.Diagnostic, opts Options, refused []repair.Change) []repair.Change {
	out := []repair.Change{}
	for _, c := range offered(file, diags, opts) {
		if !repair.Has(refused, c) {
			out = append(out, c)
		}
	}
	return out
}

// finish writes the files that were changed, or shows how, and says what is left.
func finish(opts Options, file source.File, diags []diag.Diagnostic, before map[string]string, made []repair.Change, show bool) Fixed {
	paths := repair.Files(made)
	out := Fixed{Report: Report(file, diags, opts), OK: !diag.Failed(diags)}
	var b strings.Builder
	if show {
		for _, path := range paths {
			text, _ := opts.Texts.Held(path)
			b.WriteString(repair.Diff(path, before[path], text))
		}
		out.Changes = b.String()
		return out
	}
	for _, path := range paths {
		if text, err := host.ReadSource(path); err != nil || text != before[path] {
			d := diag.Diagnostic{
				Code:      diag.FileError,
				Message:   "`" + path + "` was changed while `cb fix` was at work, so nothing is written",
				Unlocated: true,
				Help:      []string{"run `cb fix` again"},
			}
			if err != nil {
				d.Notes = []string{"the operating system reported: " + err.Error()}
			}
			return Fixed{Report: Report(file, []diag.Diagnostic{d}, opts)}
		}
	}
	for i, path := range paths {
		text, _ := opts.Texts.Held(path)
		if err := host.RewriteFile(path, text); err != nil {
			failed := fileError("cannot write `"+path+"`", err)
			if i > 0 {
				failed[0].Notes = append(failed[0].Notes, "these files were written before that: `"+strings.Join(paths[:i], "`, `")+"`")
			}
			return Fixed{Report: Report(file, failed, opts)}
		}
	}
	for _, c := range repair.Sorted(made) {
		at := c.Edits[0]
		text, _ := opts.Texts.Held(at.Path)
		line, _ := source.New(at.Path, text).Position(at.Span.Start)
		b.WriteString(at.Path + ":" + strconv.Itoa(line) + ": " + c.Code + ": " + c.Text + "\n")
	}
	out.Changes = b.String()
	return out
}

// tried returns the messages of a correct program without the hints whose change does not compile, or makes a program
// that does something else. The changes are made in memory: those that go together at once, as cb fix makes them, and
// where that does not go well one after the other, each with those before it that went well. What meets one of them is
// for the next step, and is tried by itself.
func tried(opts Options, program mir.Program, file source.File, diags []diag.Diagnostic) []diag.Diagnostic {
	out, left := []diag.Diagnostic{}, []repair.Change{}
	for _, d := range diags {
		if d.Hint {
			left = append(left, change(file, d, d.Fixes[0]))
		}
	}
	works := func(step []repair.Change) bool {
		after := opts
		after.Hints = NoHints
		for _, path := range repair.Files(step) {
			after.Texts = after.Texts.With(path, repair.Apply(path, textOf(file, path), step))
		}
		changed, files, found := analyze(after, false)
		return !diag.Failed(found) && hint.SameDeeds(program, file, changed, files)
	}
	fails := []repair.Change{}
	for {
		good, all := []repair.Change{}, []repair.Change{}
		for _, c := range left {
			if !repair.Has(fails, c) {
				all = append(all, c)
			}
		}
		step := repair.Together(all)
		if len(step) == 0 || works(step) {
			left = []repair.Change{}
			for _, c := range all {
				if !repair.Has(step, c) {
					left = append(left, c)
				}
			}
			break
		}
		for _, c := range step {
			with := []repair.Change{}
			with = append(with, good...)
			with = append(with, c)
			if works(with) {
				good = with
				continue
			}
			fails = append(fails, c)
		}
	}
	for _, c := range left {
		if !works([]repair.Change{c}) {
			fails = append(fails, c)
		}
	}
	for _, d := range diags {
		if !d.Hint || !repair.Has(fails, change(file, d, d.Fixes[0])) {
			out = append(out, d)
		}
	}
	return out
}

// offered returns the changes that Fix may make for the errors of a package: those that the programmer
// has no choice in, and that lie in a file of the package that was named, or in the `cb.mod` of its
// module.
func offered(file source.File, diags []diag.Diagnostic, opts Options) []repair.Change {
	out := []repair.Change{}
	for _, d := range diags {
		fix, sure := d.Sure()
		if d.Warning && !d.Hint || !sure {
			continue
		}
		part := file.Part(fix.Span.Start)
		if part.Held || !named(part.Path, opts) {
			continue
		}
		out = append(out, change(file, d, fix))
	}
	return out
}

// change returns what one fix of a message does with the files.
func change(file source.File, d diag.Diagnostic, fix diag.Fix) repair.Change {
	edits := []repair.Edit{{Path: file.Part(fix.Span.Start).Path, Span: file.Local(fix.Span), Replacement: fix.Replacement}}
	for _, e := range fix.Also {
		edits = append(edits, repair.Edit{Path: file.Part(e.Span.Start).Path, Span: file.Local(e.Span), Replacement: e.Replacement})
	}
	return repair.Change{Edits: edits, Text: fix.Text, Code: d.Code, Message: d.Message}
}

// mendable returns the last line of cb check: how many of the errors offer a change that cb fix makes. JSON has the
// changes themselves, and no such line.
func mendable(file source.File, diags []diag.Diagnostic, opts Options) string {
	n, said, command := len(offered(file, diags, opts)), 0, "cb: `cb fix`"
	for _, d := range diags {
		if !d.Warning || d.Hint {
			said++
		}
	}
	if !diag.Failed(diags) {
		command = "cb: `cb fix --hints`"
	}
	switch {
	case n == 0 || opts.JSON:
		return ""
	case said == 1:
		return command + " can make the change that it offers\n"
	case n == 1:
		return command + " can make the change that one of them offers\n"
	case n == said:
		return command + " can make the changes that they offer\n"
	}
	return command + " can make the changes that " + strconv.Itoa(n) + " of them offer\n"
}

// named reports whether a file belongs to what the command line names: to the directory of the package,
// or to the files, or whether it is the `cb.mod` of the module.
func named(path string, opts Options) bool {
	if filepath.Base(path) == load.ModFile {
		return true
	}
	if !strings.HasSuffix(path, Extension) {
		return false // a header or a C file
	}
	full, err := host.Abs(path)
	if err != nil {
		return false
	}
	sources := []string{opts.Source}
	sources = append(sources, opts.More...)
	for _, name := range sources {
		at, err := host.Abs(name)
		if err == nil && (at == full || at == filepath.Dir(full) && host.IsDirectory(at)) {
			return true
		}
	}
	return false
}

// textOf returns the text of a file as the package was read with it.
func textOf(file source.File, path string) string {
	for _, part := range file.Parts() {
		if part.Path == path && !part.Held {
			return part.Text
		}
	}
	return file.Text // one file, which has no parts
}

// inMemory returns what is in memory as one text, to know a state of the files again.
func inMemory(texts load.Texts) string {
	var b strings.Builder
	// The files stand in the order of their names: the order of the changes makes no other state.
	for _, path := range repair.InOrder(texts.Paths()) {
		text, _ := texts.Held(path)
		b.WriteString(path + "\n" + strconv.Itoa(len(text)) + "\n" + text)
	}
	return b.String()
}

// repaired reports whether a step did what it was made for: of every message that it answers there are
// fewer than before, and what is wrong now is found by no earlier pass than what was wrong before. A
// repaired error may uncover others, in the same pass or in a later one, and those are for the next step.
func repaired(step []repair.Change, before []diag.Diagnostic, after []diag.Diagnostic) bool {
	for _, c := range step {
		if alike(after, c) >= alike(before, c) {
			return false
		}
	}
	if !diag.Failed(before) {
		return !diag.Failed(after) // the change of a hint, in a program that was correct
	}
	return !diag.Failed(after) || pass(after) >= pass(before)
}

// alike counts the messages that say the same as the one that a change answers.
func alike(diags []diag.Diagnostic, c repair.Change) int {
	n := 0
	for _, d := range diags {
		if d.Code == c.Code && d.Message == c.Message {
			n++
		}
	}
	return n
}

// pass says how far a program came with these errors: which pass found the first of them, told by its
// code. The pass that reads the text is 0, the one that finds the files 1, the checker 2, and the
// ownership checker, some of whose codes the checker reports as well, 3.
func pass(diags []diag.Diagnostic) int {
	first := 3
	for _, d := range diags {
		if d.Warning || len(d.Code) < 3 {
			continue
		}
		at := 2
		switch d.Code[:3] {
		case "E00", "E01":
			at = 0
		case "E09":
			at = 1
			if d.Code == diag.UnusedImport || d.Code == diag.NotExported || d.Code == diag.NotInPackage {
				at = 2 // an import that is not used, and names that a package does not have
			}
		case "E07", "E08", "E15":
			at = 3
		}
		first = min(first, at)
	}
	return first
}
