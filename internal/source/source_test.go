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

func TestEmptyFile(t *testing.T) {
	f := New("e.cb", "")
	line, col := f.Position(0)
	if f.LineCount() != 1 || line != 1 || col != 1 || f.Line(1) != "" {
		t.Errorf("empty file: lines %d, position %d:%d", f.LineCount(), line, col)
	}
}
