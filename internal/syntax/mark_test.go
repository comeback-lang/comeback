package syntax

import "testing"

// TestMarkOf takes the word before `func` off the text of a function type, with the blanks and
// comments that stand behind it.
func TestMarkOf(t *testing.T) {
	for _, c := range []struct{ text, word, plain string }{
		{"once func() int", "once", "func() int"},
		{"mutating\tfunc(n int)", "mutating", "func(n int)"},
		{"once /* func */ func()", "once", "func()"},
		{"once/* a *//* b */func()", "once", "func()"},
		{"once // func\n\tfunc()", "once", "func()"},
		{"func() int", "func()", "int"},
		{"Callback", "Callback", ""},
	} {
		if word, plain := MarkOf(c.text); word != c.word || plain != c.plain {
			t.Errorf("MarkOf(%q) is %q and %q, want %q and %q", c.text, word, plain, c.word, c.plain)
		}
	}
}
