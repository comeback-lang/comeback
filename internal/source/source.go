// Package source holds the text of a source file and turns byte offsets into the line and
// column a programmer sees.
package source

import (
	"sort"
	"unicode/utf8"
)

// Span is a range of bytes in a file: Start is the first byte and End is one past the last.
// A span with Start equal to End marks a point between two bytes.
type Span struct {
	Start int
	End   int
}

// File is one source file.
type File struct {
	Path  string
	Text  string
	lines []int // the offset at which each line starts
}

// New prepares a file for position lookups.
func New(path string, text string) File {
	lines := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, i+1)
		}
	}
	return File{Path: path, Text: text, lines: lines}
}

// LineCount returns the number of lines in the file. A file always has at least one.
func (f File) LineCount() int {
	return len(f.lines)
}

// LineOf returns the 1 based number of the line that holds the given offset.
func (f File) LineOf(offset int) int {
	n := sort.Search(len(f.lines), func(i int) bool { return f.lines[i] > offset })
	if n == 0 {
		return 1
	}
	return n
}

// LineStart returns the offset at which a 1 based line starts.
func (f File) LineStart(line int) int {
	if line < 1 {
		return 0
	}
	if line > len(f.lines) {
		return len(f.Text)
	}
	return f.lines[line-1]
}

// Line returns the text of a 1 based line, without its line ending.
func (f File) Line(line int) string {
	if line < 1 || line > len(f.lines) {
		return ""
	}
	start := f.lines[line-1]
	end := len(f.Text)
	if line < len(f.lines) {
		end = f.lines[line] - 1
	}
	if end > start && f.Text[end-1] == '\r' {
		end--
	}
	return f.Text[start:end]
}

// Position returns the 1 based line and column of an offset. Columns count characters, not
// bytes, so that a column matches what an editor shows.
func (f File) Position(offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(f.Text) {
		offset = len(f.Text)
	}
	line := f.LineOf(offset)
	start := f.LineStart(line)
	return line, utf8.RuneCountInString(f.Text[start:offset]) + 1
}

// Slice returns the text a span covers.
func (f File) Slice(span Span) string {
	if span.Start < 0 || span.End > len(f.Text) || span.Start > span.End {
		return ""
	}
	return f.Text[span.Start:span.End]
}
