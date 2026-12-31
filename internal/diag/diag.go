// Package diag defines compiler diagnostics and how they are shown.
//
// A diagnostic is data from the moment it is created: a code, a headline, the places in the
// source it is about, notes and fixes. No phase of the compiler formats an error as text.
// Render turns a diagnostic into the text a programmer reads, and JSON into the form an
// editor reads; both carry the same information.
package diag

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/sha256"
	"github.com/comeback-lang/comeback/internal/source"
)

// Label is a place in the source with a few words about what happens there.
type Label struct {
	Span source.Span
	Text string
}

// Fix is a change that repairs the program: replace the text of Span with Replacement.
// A fix is offered only when the result is code the compiler accepts.
type Fix struct {
	Span        source.Span
	Replacement string
	Text        string // what the change does, as a short phrase; the changed code is shown below it
	// Choice is set where only the programmer can say that the change is meant: it takes a name that is
	// no more than similar, discards an error or a case, leaves the function without a word, copies data,
	// vouches for an `unsafe` operation, has a call see another value, takes out or prints what does nothing,
	// or has a change reach the value itself where it was lost in a copy. See Sure.
	Choice bool
	// Also has what goes with the change in other places, as the calls of a function whose parameter is
	// declared in another mode: the fix is all of it, and the message shows the first few places.
	Also []Edit
}

// Edit is one more place of a fix: replace the text of Span with Replacement.
type Edit struct {
	Span        source.Span
	Replacement string
}

// alsoShown is how many of the further places of a fix a message shows.
const alsoShown = 3

// Diagnostic is one message from the compiler.
type Diagnostic struct {
	Code      string   // stable code, as E0101; see the catalog
	Message   string   // the headline: one sentence in the program's own names
	Unlocated bool     // true when the problem is not at a place in a source file
	Primary   Label    // where the problem is
	Related   []Label  // the other places a reader needs to see
	Notes     []string // the rule that was broken, when the headline does not say it
	Help      []string // advice in words
	Fixes     []Fix    // advice as changes to the source
	// HelpAt is where the code that the help proposes is written, when that is not where
	// the problem is: what a name means there decides what the help may name. It is no part
	// of what is shown.
	HelpAt source.Span
	// Warning is set for what does not stop a build. Its code starts with a W.
	Warning bool
	// Hint is set beside it for what is no mistake at all: a way to ask for less, or to say more.
	Hint bool
}

// kind is the word that a message starts with.
func (d Diagnostic) kind() string {
	if d.Hint {
		return "hint"
	}
	if d.Warning {
		return "warning"
	}
	return "error"
}

// Failed reports whether one of some diagnostics is an error, and not a warning.
func Failed(diags []Diagnostic) bool {
	for _, d := range diags {
		if !d.Warning {
			return true
		}
	}
	return false
}

// Sort orders diagnostics by where they point, keeping those without a place first and
// keeping the order of diagnostics that point at the same place.
func Sort(diags []Diagnostic) {
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if a.Unlocated != b.Unlocated {
			return a.Unlocated
		}
		return !a.Unlocated && a.Primary.Span.Start < b.Primary.Span.Start
	})
}

const tabWidth = 4

// mark is one underlined stretch of a source line.
type mark struct {
	line    int
	column  int // display column, 0 based
	width   int
	primary bool
	changed bool // a mark of a fix under text that replaces other text, drawn with `~`
	text    string
}

// Render returns the text form of a diagnostic, ending in a newline:
//
//	error[E0201]: undefined name `prinln`
//	  at hello.cb:4:5
//	  |
//	4 |     prinln("Hello")
//	  |     ^^^^^^ nothing with this name is declared
//	  |
//	help: a builtin with a similar name exists
//	  |
//	4 |     println("Hello")
//	  |         +
//
// A fix is shown as the source would read after it, with `+` under what it adds. A fix
// that only removes text is shown on the source as it is, with `-` under what goes.
func Render(file source.File, d Diagnostic) string {
	return render(file, d, false)
}

// RenderColor is Render with terminal colors. Only the colors differ: with the escape
// sequences removed, the text is the same.
func RenderColor(file source.File, d Diagnostic) string {
	return render(file, d, true)
}

// The styles of the colored form, as ANSI escape sequences.
const (
	styleError = "\x1b[1;31m" // the word error with its code, and the marks of the primary place
	styleWarn  = "\x1b[1;33m" // the same of a warning
	styleBold  = "\x1b[1m"    // the headline, and the words note and help
	styleFrame = "\x1b[34m"   // line numbers, the gutter and the location
	styleOther = "\x1b[36m"   // the marks of related places
	styleAdded = "\x1b[32m"   // the marks under what a fix adds
	styleGone  = "\x1b[31m"   // the marks under what a fix removes
	styleSwap  = "\x1b[33m"   // the marks under what a fix puts in place of other text
	styleReset = "\x1b[0m"
)

func paint(color bool, style string, text string) string {
	if !color || text == "" {
		return text
	}
	return style + text + styleReset
}

// excerpt is the part of a message that shows one file: the file, the marks on its
// lines, and the offset in it that the line `at file:line:column` names.
type excerpt struct {
	part  source.File
	marks []mark
	at    int
}

// excerpts sorts the labels of a diagnostic by the file they lie in: the file of the
// primary label first, then the others in the order of the build. A build of one file
// has one excerpt.
func excerpts(file source.File, d Diagnostic) []excerpt {
	out := []excerpt{}
	labels := []Label{d.Primary}
	labels = append(labels, d.Related...)
	for i, label := range labels {
		part := file.Part(label.Span.Start)
		local := Label{Span: source.Span{Start: label.Span.Start - part.Start, End: label.Span.End - part.Start}, Text: label.Text}
		at := -1
		for k := range out {
			if out[k].part.Start == part.Start {
				at = k
			}
		}
		if at < 0 {
			out = append(out, excerpt{part: part, marks: []mark{}, at: local.Span.Start})
			at = len(out) - 1
		}
		out[at].marks = append(out[at].marks, makeMark(part, local, i == 0))
		out[at].at = min(out[at].at, local.Span.Start)
	}
	if len(out) > 0 {
		// The line under the headline names the place of the problem itself.
		first := file.Part(d.Primary.Span.Start)
		out[0].at = d.Primary.Span.Start - first.Start
		rest := out[1:]
		sort.SliceStable(rest, func(a, b int) bool { return rest[a].part.Start < rest[b].part.Start })
	}
	return out
}

func render(file source.File, d Diagnostic, color bool) string {
	var b strings.Builder
	strong := styleError
	if d.Warning {
		strong = styleWarn
	}
	b.WriteString(paint(color, strong, d.kind()+"["+d.Code+"]") + paint(color, styleBold, ": "+d.Message) + "\n")

	// One gutter width for the whole diagnostic: the widest line number it shows.
	shown := []excerpt{}
	edits := [][]mark{}
	places := []string{}
	last := 0
	if !d.Unlocated {
		shown = excerpts(file, d)
		for _, e := range shown {
			for _, m := range e.marks {
				last = max(last, m.line)
			}
		}
		for _, fix := range d.Fixes {
			part := file.Part(fix.Span.Start)
			local := fix
			local.Span = source.Span{Start: fix.Span.Start - part.Start, End: fix.Span.End - part.Start}
			edit := fixMarks(part, local)
			for i, e := range fix.Also {
				if i < alsoShown && file.Part(e.Span.Start).Start == part.Start {
					local.Span, local.Replacement = source.Span{Start: e.Span.Start - part.Start, End: e.Span.End - part.Start}, e.Replacement
					edit = append(edit, fixMarks(part, local)...)
				}
			}
			for _, m := range edit {
				last = max(last, m.line)
			}
			edits = append(edits, edit)
			// A fix in another file than the problem says which file it changes.
			place := ""
			if len(shown) > 0 && part.Start != shown[0].part.Start && len(edit) > 0 {
				place = part.Path + ":" + strconv.Itoa(edit[0].line)
			}
			places = append(places, place)
		}
	}
	gutter := len(strconv.Itoa(last))
	blank := paint(color, styleFrame, strings.Repeat(" ", gutter)+" |")

	for _, e := range shown {
		renderSource(&b, e, gutter, color, strong)
	}
	if len(shown) > 0 && len(d.Notes)+len(d.Help)+len(d.Fixes) > 0 {
		b.WriteString(blank + "\n")
	}
	for _, note := range d.Notes {
		b.WriteString(paint(color, styleBold, "note:") + " " + note + "\n")
	}
	for _, help := range d.Help {
		b.WriteString(paint(color, styleBold, "help:") + " " + help + "\n")
	}
	for i, fix := range d.Fixes {
		b.WriteString(paint(color, styleBold, "help:") + " " + fix.Text + "\n")
		if d.Unlocated || len(edits[i]) == 0 {
			continue
		}
		if places[i] != "" {
			b.WriteString("  " + paint(color, styleFrame, "at") + " " + places[i] + "\n")
		}
		b.WriteString(blank + "\n")
		shown, column := 0, 0
		shift, limit := 0, 0
		for _, m := range edits[i] {
			if m.line != shown {
				// A new line of source; marks on the same line share one row below it.
				if shown != 0 {
					b.WriteString("\n")
				}
				number := strconv.Itoa(m.line)
				b.WriteString(paint(color, styleFrame, strings.Repeat(" ", gutter-len(number))+number+" |"))
				from, to := 0, 0
				for _, other := range edits[i] {
					if other.line == m.line {
						if to == 0 {
							from = other.column
						}
						from, to = min(from, other.column), max(to, other.column+other.width)
					}
				}
				text := ""
				text, shift, limit = fit(m.text, from, to)
				if text != "" {
					b.WriteString(" " + text)
				}
				b.WriteString("\n" + blank + " ")
				shown, column = m.line, 0
			}
			m = moved(m, shift, limit)
			symbol, style := "+", styleAdded
			if m.changed {
				symbol, style = "~", styleSwap
			}
			if !m.primary {
				symbol, style = "-", styleGone
			}
			b.WriteString(strings.Repeat(" ", max(m.column-column, 0)) + paint(color, style, strings.Repeat(symbol, m.width)))
			column = m.column + m.width
		}
		b.WriteString("\n")
	}
	return turned(b.String())
}

// turned returns a message with U+FFFD in place of each character that would turn a line around on
// the screen: the message may name a file, quote a line or hold a word of the program.
func turned(text string) string {
	return strings.Map(func(r rune) rune {
		if source.TurnsText(r) {
			return '\uFFFD'
		}
		return r
	}, text)
}

// fixMarks works out how to show a fix. Unless the fix wraps the old text, it first drops what the old and the new text
// have in common at both ends, so that the marks sit under what really changes. If text
// is added, the result is the lines of the fixed source that hold it, each with the
// stretch to mark with `+` (primary set), or with `~` (changed set) where the new text
// takes the place of old text, as Rust marks it. If text is only removed, the result
// is the lines of the source as it is, each with the stretch to mark with `-`. In the marks it
// returns, text is the whole line to show.
func fixMarks(file source.File, fix Fix) []mark {
	start := min(max(fix.Span.Start, 0), len(file.Text))
	end := min(max(fix.Span.End, start), len(file.Text))
	old, replacement := file.Text[start:end], fix.Replacement

	// A fix that wraps the text it replaces, as `println(` and `)` around a value, adds
	// on both sides of it: mark the two additions and leave what stays unmarked.
	if at := strings.LastIndex(replacement, old); old != "" && at > 0 && at+len(old) < len(replacement) {
		fixed := source.New(file.Path, file.Text[:start]+replacement+file.Text[end:])
		marks := spanMarks(fixed, start, start+at, true)
		marks = append(marks, spanMarks(fixed, start+at+len(old), start+len(replacement), true)...)
		return marks
	}

	prefix := 0
	for prefix < len(old) && prefix < len(replacement) {
		r, width := utf8.DecodeRuneInString(old[prefix:])
		other, otherWidth := utf8.DecodeRuneInString(replacement[prefix:])
		if r != other || width != otherWidth {
			break
		}
		prefix += width
	}
	suffix := 0
	for suffix < len(old)-prefix && suffix < len(replacement)-prefix {
		r, width := utf8.DecodeLastRuneInString(old[:len(old)-suffix])
		other, otherWidth := utf8.DecodeLastRuneInString(replacement[:len(replacement)-suffix])
		if r != other || width != otherWidth {
			break
		}
		suffix += width
	}
	if strings.Contains(replacement[len(replacement)-suffix:], "\n") && suffix < len(replacement)-prefix {
		// What the two texts share at the end runs over a line break: a fix that
		// puts several lines in a block ends with the same `}` on a line of its own
		// as the statement it wraps. Left out, the lines shown would end one line
		// early, on a block that is never closed, so the new text is shown to its
		// end.
		suffix = 0
	}
	removed := len(old) - prefix - suffix
	added := len(replacement) - prefix - suffix
	if removed == 0 && added == 0 {
		return []mark{}
	}
	if added == 0 {
		return spanMarks(file, start+prefix, start+prefix+removed, false)
	}
	fixed := source.New(file.Path, file.Text[:start]+replacement+file.Text[end:])
	marks := spanMarks(fixed, start+prefix, start+prefix+added, true)
	if removed > 0 {
		for i := range marks {
			marks[i].changed = true
		}
	}
	return marks
}

// spanMarks returns one mark for each line that a stretch of a file touches.
func spanMarks(file source.File, start int, end int, added bool) []mark {
	marks := []mark{}
	first, lastLine := file.LineOf(start), file.LineOf(max(end-1, start))
	for line := first; line <= lastLine; line++ {
		text := file.Line(line)
		lineStart := file.LineStart(line)
		from := min(max(start-lineStart, 0), len(text))
		to := min(max(end-lineStart, from), len(text))
		// Marks under indentation say nothing: when the stretch holds more than white
		// space, mark only from its first to its last visible character.
		if inner := strings.Trim(text[from:to], " \t"); inner != "" {
			from += strings.Index(text[from:to], inner)
			to = from + len(inner)
		}
		width := displayWidth(text[from:to])
		if width == 0 {
			if line != first && strings.TrimSpace(text) == "" {
				continue // an empty line inside the stretch has nothing to mark
			}
			width = 1
		}
		marks = append(marks, mark{line: line, column: displayWidth(text[:from]), width: width, primary: added, text: text})
	}
	return marks
}

// renderSource writes what a message shows of one file: the line that names the place,
// and the lines of source with their marks. strong is the style of the marks of the primary place.
func renderSource(b *strings.Builder, e excerpt, gutter int, color bool, strong string) {
	file, marks := e.part, e.marks
	line, column := file.Position(e.at)
	b.WriteString("  " + paint(color, styleFrame, "at") + " " + file.Path + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column) + "\n")

	sort.SliceStable(marks, func(i, j int) bool {
		if marks[i].line != marks[j].line {
			return marks[i].line < marks[j].line
		}
		return marks[i].column < marks[j].column
	})

	blank := paint(color, styleFrame, strings.Repeat(" ", gutter)+" |")
	b.WriteString(blank + "\n")
	shown := 0
	shift, limit := 0, 0
	for _, m := range marks {
		if m.line != shown {
			if shown != 0 && m.line-shown == 2 {
				text, _, _ := fit(file.Line(shown+1), 0, 0)
				writeSourceLine(b, shown+1, text, gutter, color)
			} else if shown != 0 && m.line-shown > 2 {
				b.WriteString(paint(color, styleFrame, strings.Repeat(" ", gutter)+"...") + "\n")
			}
			from, to := m.column, m.column+m.width
			for _, other := range marks {
				if other.line == m.line {
					from, to = min(from, other.column), max(to, other.column+other.width)
				}
			}
			text := ""
			text, shift, limit = fit(file.Line(m.line), from, to)
			writeSourceLine(b, m.line, text, gutter, color)
			shown = m.line
		}
		m = moved(m, shift, limit)
		symbol, style := "~", styleOther
		if m.primary {
			symbol, style = "^", strong
		}
		text := strings.Repeat(symbol, m.width)
		if m.text != "" {
			text += " " + m.text
		}
		b.WriteString(blank + " " + strings.Repeat(" ", m.column) + paint(color, style, text) + "\n")
	}
}

// writeSourceLine writes one line of source as fit returned it.
func writeSourceLine(b *strings.Builder, line int, text string, gutter int, color bool) {
	number := strconv.Itoa(line)
	b.WriteString(paint(color, styleFrame, strings.Repeat(" ", gutter-len(number))+number+" |"))
	if text != "" {
		b.WriteString(" " + text)
	}
	b.WriteString("\n")
}

// The widest stretch of a source line that a message shows, in columns, and how much
// of the line is kept before the first mark when the line is cut.
const (
	maxSource = 120
	lead      = 24
	cut       = "..."
)

// fit returns a source line as a message shows it: tabs as spaces, and a line that is
// wider than maxSource cut down to the stretch its marks stand under, with `...` where
// text was left out. from and to are the columns of the first and of the end of the
// last mark on the line. shift is what a mark's column moves by, and limit the column
// after the last one shown, or 0 when the line is whole.
func fit(text string, from int, to int) (shown string, shift int, limit int) {
	whole := strings.ReplaceAll(text, "\t", strings.Repeat(" ", tabWidth))
	width := displayWidth(text)
	if width <= maxSource {
		return whole, 0, 0
	}
	start := 0
	if to > maxSource-len(cut) {
		// The marks do not all stand in the first stretch: begin a little before them.
		start = max(from-lead, 0)
	}
	end := start + maxSource
	var b strings.Builder
	column := 0
	for _, r := range whole {
		w := runeWidth(r)
		if column >= start && column+w <= end {
			b.WriteRune(r)
		}
		column += w
	}
	shown = b.String()
	if start > 0 {
		shown = cut + shown
		shift = len(cut) - start
	} else {
		shift = 0
	}
	if end < width {
		shown += cut
	}
	return shown, shift, end + shift
}

// moved returns a mark as it stands under a line that fit has cut: moved with the
// text, and ending where the text shown ends. A mark that stood wholly in what was
// left out is put under the `...` that stands for it.
func moved(m mark, shift int, limit int) mark {
	if limit == 0 {
		return m
	}
	m.column += shift
	if m.column >= limit {
		m.column, m.width = limit, len(cut)
		return m
	}
	if m.column < 0 {
		m.width += m.column
		m.column = 0
	}
	m.width = max(min(m.width, limit-m.column), 1)
	return m
}

// makeMark places a label on the line where its span starts. A span that runs past the end
// of that line is marked up to the end of the line, and an empty span gets one mark.
func makeMark(file source.File, label Label, primary bool) mark {
	line := file.LineOf(label.Span.Start)
	lineStart := file.LineStart(line)
	text := file.Line(line)
	from := min(max(label.Span.Start-lineStart, 0), len(text))
	to := min(max(label.Span.End-lineStart, from), len(text))
	// A mark that combines with the character before it has no column of its own: a
	// label that starts at one is shown under that character.
	for from > 0 {
		if r, _ := utf8.DecodeRuneInString(text[from:]); from == len(text) || !unicode.In(r, unicode.Mn, unicode.Me) {
			break
		}
		_, w := utf8.DecodeLastRuneInString(text[:from])
		from -= w
	}
	width := displayWidth(text[from:to])
	if width == 0 {
		width = 1
	}
	return mark{line: line, column: displayWidth(text[:from]), width: width, primary: primary, text: label.Text}
}

// displayWidth returns how many columns a piece of a source line takes on screen.
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		width += runeWidth(r)
	}
	return width
}

// runeWidth returns the number of terminal columns a character takes: none for marks
// that combine with the character before them, two for the wide characters of East Asian
// scripts and for emoji, and one for everything else. A tab counts as tabWidth because
// source lines are shown with tabs replaced by that many spaces. A character that controls
// the direction of text counts as the one that is shown in its place.
func runeWidth(r rune) int {
	switch {
	case r == '\t':
		return tabWidth
	case r < 0x300 || source.TurnsText(r):
		return 1
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1100 && r <= 0x115F, // Hangul Jamo
		r >= 0x2E80 && r <= 0x303E,   // CJK radicals, punctuation
		r >= 0x3041 && r <= 0x33FF,   // Hiragana, Katakana, CJK compatibility
		r >= 0x3400 && r <= 0x4DBF,   // CJK extension A
		r >= 0x4E00 && r <= 0x9FFF,   // CJK unified ideographs
		r >= 0xA000 && r <= 0xA4CF,   // Yi
		r >= 0xAC00 && r <= 0xD7A3,   // Hangul syllables
		r >= 0xF900 && r <= 0xFAFF,   // CJK compatibility ideographs
		r >= 0xFE30 && r <= 0xFE4F,   // CJK compatibility forms
		r >= 0xFF00 && r <= 0xFF60,   // fullwidth forms
		r >= 0xFFE0 && r <= 0xFFE6,   // fullwidth signs
		r >= 0x1F300 && r <= 0x1F64F, // pictographs and emoticons
		r >= 0x1F900 && r <= 0x1F9FF, // supplemental pictographs
		r >= 0x20000 && r <= 0x3FFFD: // CJK extensions B and later
		return 2
	}
	return 1
}

// JSON returns the structured form of a diagnostic as one line of JSON, without a newline.
// Lines and columns are 1 based and columns count characters; offsets count bytes. Each
// place gives the size and the SHA-256 of the file it is in, as Digests computes them.
func JSON(file source.File, d Diagnostic) string {
	return JSONWith(file, d, Digests(file, []Diagnostic{d}))
}

// Digests returns the size and the SHA-256 of the text of each file of a build that a
// place of the diagnostics is in, as the fields JSON gives each place, by where the file
// starts in the build. A tool compares them with the file it holds, so that it maps a
// place, and applies a fix, only on the text cb read. Each file is hashed once, however
// many places it holds.
func Digests(file source.File, diags []Diagnostic) map[int]string {
	out := map[int]string{}
	for _, d := range diags {
		spans := []source.Span{}
		if !d.Unlocated {
			spans = append(spans, d.Primary.Span)
		}
		for _, label := range d.Related {
			spans = append(spans, label.Span)
		}
		for _, fix := range d.Fixes {
			spans = append(spans, fix.Span)
			for _, e := range fix.Also {
				spans = append(spans, e.Span)
			}
		}
		for _, span := range spans {
			part := file.Part(span.Start)
			if _, done := out[part.Start]; !done {
				out[part.Start] = `"size":` + strconv.Itoa(len(part.Text)) + `,"sha256":"` + sha256.Sum(part.Text) + `"`
			}
		}
	}
	return out
}

// JSONWith is JSON with the digests of the files already computed, for a run that
// writes many diagnostics.
func JSONWith(file source.File, d Diagnostic, digests map[int]string) string {
	var b strings.Builder
	b.WriteString(`{"severity":` + quote(d.kind()) + `,"code":` + quote(d.Code) + `,"message":` + quote(d.Message))
	if !d.Unlocated {
		b.WriteString(`,"file":` + quote(file.Part(d.Primary.Span.Start).Path))
		b.WriteString(`,"primary":` + labelJSON(file, d.Primary.Span, d.Primary.Text, digests))
	}
	b.WriteString(`,"related":[`)
	for i, label := range d.Related {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(labelJSON(file, label.Span, label.Text, digests))
	}
	b.WriteString(`],"notes":` + stringsJSON(d.Notes) + `,"help":` + stringsJSON(d.Help) + `,"fixes":[`)
	_, sure := d.Sure()
	for i, fix := range d.Fixes {
		if i > 0 {
			b.WriteString(",")
		}
		body := labelJSON(file, fix.Span, fix.Text, digests)
		b.WriteString(body[:len(body)-1] + `,"replacement":` + quote(fix.Replacement))
		if len(fix.Also) > 0 {
			b.WriteString(`,"also":[`)
			for j, e := range fix.Also {
				if j > 0 {
					b.WriteString(",")
				}
				place := labelJSON(file, e.Span, "", digests)
				b.WriteString(place[:len(place)-1] + `,"replacement":` + quote(e.Replacement) + "}")
			}
			b.WriteString("]")
		}
		if !sure {
			b.WriteString(`,"choice":true`)
		}
		b.WriteString("}")
	}
	b.WriteString("]}")
	return b.String()
}

// Sure returns the change that `cb fix` makes for a message, and whether there is one. It is the only help
// that the message gives: where there is another way, in words or as a change, the programmer says which
// one is meant, and so it is where the one change is a choice by itself.
func (d Diagnostic) Sure() (Fix, bool) {
	if len(d.Fixes) != 1 || len(d.Help) > 0 || d.Fixes[0].Choice {
		return Fix{}, false
	}
	return d.Fixes[0], true
}

// labelJSON returns a span with its text. The file is the one that holds the start of
// the span, given with its size and SHA-256, and lines, columns and offsets count in
// that file.
func labelJSON(file source.File, span source.Span, text string, digests map[int]string) string {
	part := file.Part(span.Start)
	return `{"file":` + quote(part.Path) + `,` + digests[part.Start] + `,"start":` + positionJSON(part, span.Start-part.Start) + `,"end":` + positionJSON(part, span.End-part.Start) +
		`,"label":` + quote(text) + "}"
}

func positionJSON(file source.File, offset int) string {
	line, column := file.Position(offset)
	return `{"line":` + strconv.Itoa(line) + `,"column":` + strconv.Itoa(column) +
		`,"offset":` + strconv.Itoa(offset) + "}"
}

func stringsJSON(items []string) string {
	var b strings.Builder
	b.WriteString("[")
	for i, item := range items {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(quote(item))
	}
	b.WriteString("]")
	return b.String()
}

// quote returns a JSON string literal.
func quote(s string) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.WriteString(`"`)
	for i, r := range s {
		if source.TurnsText(r) {
			b.WriteString(`\u` + strconv.FormatInt(int64(r), 16)) // whoever shows the JSON sees what it holds
			continue
		}
		if r >= utf8.RuneSelf {
			_, width := utf8.DecodeRuneInString(s[i:])
			b.WriteString(s[i : i+width])
			continue
		}
		c := s[i]
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xf])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString(`"`)
	return b.String()
}
