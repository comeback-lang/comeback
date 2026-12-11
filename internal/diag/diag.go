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
}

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
	styleBold  = "\x1b[1m"    // the headline, and the words note and help
	styleFrame = "\x1b[34m"   // line numbers, the gutter and the location
	styleOther = "\x1b[36m"   // the marks of related places
	styleAdded = "\x1b[32m"   // the marks under what a fix adds
	styleGone  = "\x1b[31m"   // the marks under what a fix removes
	styleReset = "\x1b[0m"
)

func paint(color bool, style string, text string) string {
	if !color || text == "" {
		return text
	}
	return style + text + styleReset
}

func render(file source.File, d Diagnostic, color bool) string {
	var b strings.Builder
	b.WriteString(paint(color, styleError, "error["+d.Code+"]") + paint(color, styleBold, ": "+d.Message) + "\n")

	// One gutter width for the whole diagnostic: the widest line number it shows.
	marks := []mark{}
	edits := [][]mark{}
	last := 0
	if !d.Unlocated {
		marks = append(marks, makeMark(file, d.Primary, true))
		for _, label := range d.Related {
			marks = append(marks, makeMark(file, label, false))
		}
		for _, m := range marks {
			last = max(last, m.line)
		}
		for _, fix := range d.Fixes {
			edit := fixMarks(file, fix)
			for _, m := range edit {
				last = max(last, m.line)
			}
			edits = append(edits, edit)
		}
	}
	gutter := len(strconv.Itoa(last))
	blank := paint(color, styleFrame, strings.Repeat(" ", gutter)+" |")

	if !d.Unlocated {
		renderSource(&b, file, d, marks, gutter, color)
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
			if !m.primary {
				symbol, style = "-", styleGone
			}
			b.WriteString(strings.Repeat(" ", max(m.column-column, 0)) + paint(color, style, strings.Repeat(symbol, m.width)))
			column = m.column + m.width
		}
		b.WriteString("\n")
	}
	return b.String()
}

// fixMarks works out how to show a fix. Unless the fix wraps the old text, it first drops what the old and the new text
// have in common at both ends, so that the marks sit under what really changes. If text
// is added, the result is the lines of the fixed source that hold it, each with the
// stretch to mark with `+` (primary set). If text is only removed, the result is the
// lines of the source as it is, each with the stretch to mark with `-`. In the marks it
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
	removed := len(old) - prefix - suffix
	added := len(replacement) - prefix - suffix
	if removed == 0 && added == 0 {
		return []mark{}
	}
	if added == 0 {
		return spanMarks(file, start+prefix, start+prefix+removed, false)
	}
	fixed := source.New(file.Path, file.Text[:start]+replacement+file.Text[end:])
	return spanMarks(fixed, start+prefix, start+prefix+added, true)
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

func renderSource(b *strings.Builder, file source.File, d Diagnostic, marks []mark, gutter int, color bool) {
	line, column := file.Position(d.Primary.Span.Start)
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
			symbol, style = "^", styleError
		}
		text := strings.Repeat(symbol, m.width)
		if m.text != "" {
			text += " " + m.text
		}
		b.WriteString(blank + " " + strings.Repeat(" ", m.column) + paint(color, style, text) + "\n")
	}
	if len(d.Notes)+len(d.Help)+len(d.Fixes) > 0 {
		b.WriteString(blank + "\n")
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
// source lines are shown with tabs replaced by that many spaces.
func runeWidth(r rune) int {
	switch {
	case r == '\t':
		return tabWidth
	case r < 0x300:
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
// Lines and columns are 1 based and columns count characters; offsets count bytes.
func JSON(file source.File, d Diagnostic) string {
	var b strings.Builder
	b.WriteString(`{"severity":"error","code":` + quote(d.Code) + `,"message":` + quote(d.Message))
	if !d.Unlocated {
		b.WriteString(`,"file":` + quote(file.Path))
		b.WriteString(`,"primary":` + labelJSON(file, d.Primary.Span, d.Primary.Text))
	}
	b.WriteString(`,"related":[`)
	for i, label := range d.Related {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(labelJSON(file, label.Span, label.Text))
	}
	b.WriteString(`],"notes":` + stringsJSON(d.Notes) + `,"help":` + stringsJSON(d.Help) + `,"fixes":[`)
	for i, fix := range d.Fixes {
		if i > 0 {
			b.WriteString(",")
		}
		body := labelJSON(file, fix.Span, fix.Text)
		b.WriteString(body[:len(body)-1] + `,"replacement":` + quote(fix.Replacement) + "}")
	}
	b.WriteString("]}")
	return b.String()
}

func labelJSON(file source.File, span source.Span, text string) string {
	return `{"start":` + positionJSON(file, span.Start) + `,"end":` + positionJSON(file, span.End) +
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
	for i := 0; i < len(s); i++ {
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
