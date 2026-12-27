// Package source holds the text of source files and turns byte offsets into the line and
// column a programmer sees.
//
// A build of several files has one space of offsets: Join puts the files one after the
// other, and a Span is a range in that space. So a position stays one number wherever
// the compiler carries one, and only what shows a position to the programmer asks
// which file it lies in.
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

// File is one source file, or the files of a build put one after the other.
type File struct {
	Path  string
	Text  string
	lines []int // the offset at which each line starts
	// Start is where the file begins in the build it is part of.
	Start int
	// Held is set for a file that cb holds itself: a file of the package `runtime`,
	// which is compiled with every program and is no file of the program. What only such
	// a file may write is asked of this mark, and never of a name that a program could
	// write too.
	Held bool
	// parts has the files of a build, in the order of their text. A file that is one
	// file has none.
	parts []File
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

// NewHeld prepares a file that cb holds itself, as New prepares a file of a program.
func NewHeld(path string, text string) File {
	f := New(path, text)
	f.Held = true
	return f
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

// Join returns the files of a build as one file: the texts follow each other, each
// ended by a line break of its own, so that the end of one file is never the start of
// the next. An offset in the result is in exactly one of the files, which Part
// returns. The path of the result is the path of the first file.
func Join(files []File) File {
	if len(files) == 1 && len(files[0].parts) == 0 {
		return files[0]
	}
	text := ""
	parts := []File{}
	for _, f := range files {
		part := New(f.Path, f.Text)
		part.Start = len(text)
		part.Held = f.Held
		parts = append(parts, part)
		text += f.Text + "\n"
	}
	path := ""
	if len(files) > 0 {
		path = files[0].Path
	}
	joined := New(path, text)
	joined.parts = parts
	return joined
}

// Parts returns the files a build is made of: the file itself when it is one file.
func (f File) Parts() []File {
	if len(f.parts) == 0 {
		return []File{f}
	}
	return f.parts
}

// Part returns the file of the build that holds an offset. Its Start says where it
// begins: an offset of the build, less Start, is an offset in the part. An offset
// past the end is in the last file.
func (f File) Part(offset int) File {
	if len(f.parts) == 0 {
		return f
	}
	n := sort.Search(len(f.parts), func(i int) bool { return f.parts[i].Start > offset })
	if n == 0 {
		return f.parts[0]
	}
	return f.parts[n-1]
}

// Index returns which file of the build holds an offset: its position among the parts,
// and 0 for a build of one file.
func (f File) Index(offset int) int {
	n := sort.Search(len(f.parts), func(i int) bool { return f.parts[i].Start > offset })
	if n == 0 {
		return 0
	}
	return n - 1
}

// Local returns a span of the build as a span of the part that holds its start.
func (f File) Local(span Span) Span {
	start := f.Part(span.Start).Start
	return Span{Start: span.Start - start, End: span.End - start}
}

// Where returns the path, the 1 based line and the column of an offset, in the file
// of the build that holds it: what a message shows a programmer.
func (f File) Where(offset int) (string, int, int) {
	part := f.Part(offset)
	line, column := part.Position(offset - part.Start)
	return part.Path, line, column
}

// TurnsText reports a character that controls the direction in which text is shown: the
// embeddings, the overrides and the isolates of Unicode, and what ends them. An editor or
// a terminal shows nothing of it, and may show the text beside it in another order.
func TurnsText(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}
