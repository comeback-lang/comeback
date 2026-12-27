package source

import "testing"

func TestPositions(t *testing.T) {
	f := New("x.cb", "ab\ncd\r\n\nhéllo")
	if f.LineCount() != 4 {
		t.Fatalf("LineCount = %d, want 4", f.LineCount())
	}
	cases := []struct{ offset, line, col int }{
		{0, 1, 1}, {1, 1, 2}, {2, 1, 3}, {3, 2, 1}, {5, 2, 3}, {7, 3, 1}, {8, 4, 1},
		{11, 4, 3}, // after the two byte é
		{len(f.Text), 4, 6},
		{999, 4, 6},
	}
	for _, c := range cases {
		line, col := f.Position(c.offset)
		if line != c.line || col != c.col {
			t.Errorf("Position(%d) = %d:%d, want %d:%d", c.offset, line, col, c.line, c.col)
		}
	}
	for line, want := range map[int]string{1: "ab", 2: "cd", 3: "", 4: "héllo", 5: "", 0: ""} {
		if got := f.Line(line); got != want {
			t.Errorf("Line(%d) = %q, want %q", line, got, want)
		}
	}
	if got := f.Slice(Span{Start: 3, End: 5}); got != "cd" {
		t.Errorf("Slice = %q, want %q", got, "cd")
	}
}

func TestTurnsText(t *testing.T) {
	turns := "\u202A\u202B\u202C\u202D\u202E\u2066\u2067\u2068\u2069"
	for _, r := range turns {
		if !TurnsText(r) {
			t.Errorf("%U controls the direction of text", r)
		}
	}
	// The marks without a stretch of their own (U+200E, U+200F, U+061C) turn nothing around.
	for _, r := range "a\u05D0\u200E\u200F\u061C\u2029\u202F\u2065\u206A" {
		if TurnsText(r) {
			t.Errorf("%U does not control the direction of a stretch of text", r)
		}
	}
}

func TestEmptyFile(t *testing.T) {
	f := New("e.cb", "")
	line, col := f.Position(0)
	if f.LineCount() != 1 || line != 1 || col != 1 || f.Line(1) != "" {
		t.Errorf("empty file: lines %d, position %d:%d", f.LineCount(), line, col)
	}
}

func TestJoin(t *testing.T) {
	a := New("a.cb", "package main\n\nfunc main() {}")
	b := New("b.cb", "package main\nvar x = 1\n")
	c := New("c.cb", "")
	all := Join([]File{a, b, c})
	if len(all.Parts()) != 3 {
		t.Fatalf("Parts = %d, want 3", len(all.Parts()))
	}
	// The end of a.cb belongs to a.cb, and the next offset to b.cb.
	end := len(a.Text)
	if path, line, column := all.Where(end); path != "a.cb" || line != 3 || column != 15 {
		t.Errorf("Where(end of a) = %s:%d:%d, want a.cb:3:15", path, line, column)
	}
	if path, line, column := all.Where(end + 1); path != "b.cb" || line != 1 || column != 1 {
		t.Errorf("Where(start of b) = %s:%d:%d, want b.cb:1:1", path, line, column)
	}
	at := all.Parts()[1].Start + len("package main\nvar ")
	if path, line, column := all.Where(at); path != "b.cb" || line != 2 || column != 5 {
		t.Errorf("Where(x) = %s:%d:%d, want b.cb:2:5", path, line, column)
	}
	if got := all.Slice(Span{Start: at, End: at + 1}); got != "x" {
		t.Errorf("Slice = %q, want %q", got, "x")
	}
	if got := all.Local(Span{Start: at, End: at + 1}); got.Start != 17 || got.End != 18 {
		t.Errorf("Local = %v, want 17 to 18", got)
	}
	last := all.Parts()[2]
	if path, line, column := all.Where(last.Start); path != "c.cb" || line != 1 || column != 1 {
		t.Errorf("Where(empty file) = %s:%d:%d, want c.cb:1:1", path, line, column)
	}
	if path, _, _ := all.Where(len(all.Text) + 50); path != "c.cb" {
		t.Errorf("an offset past the end is in %s, want c.cb", path)
	}
	// One file stays what it is.
	one := Join([]File{a})
	if len(one.Parts()) != 1 || one.Part(5).Start != 0 || one.Text != a.Text {
		t.Errorf("a build of one file is not that file")
	}
}
