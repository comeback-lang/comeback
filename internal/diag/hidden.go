package diag

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/source"
)

// Hidden is a predeclared function that a declaration of the program hides: a help that
// names the function would call the wrong one there.
type Hidden struct {
	Name string
	By   string      // what the declaration declares, as "function" or "variable"
	In   source.Span // where the name means that declaration
}

// SeeHidden sees to the helps of a diagnostic that propose a call of a predeclared
// function which the program hides where the diagnostic is: a line says so, and a change
// that would call the wrong function is not offered as one to apply, but written out.
func (d *Diagnostic) SeeHidden(file source.File, hides []Hidden) {
	if len(hides) == 0 || len(d.Help) == 0 && len(d.Fixes) == 0 {
		return
	}
	written := d.pointsAt(file)
	hidden, by := []string{}, []string{}
	for _, h := range hides {
		used := false
		for _, help := range d.Help {
			used = used || proposesCall(help, h.Name, written)
		}
		fixes := []Fix{}
		for _, fix := range d.Fixes {
			if !proposesCall(fix.Replacement, h.Name, written) {
				fixes = append(fixes, fix)
				continue
			}
			used = true
			d.Help = append(d.Help, fix.Text+": `"+fix.Replacement+"`")
		}
		if !used {
			continue
		}
		d.Fixes = fixes
		hidden, by = append(hidden, "`"+h.Name+"`"), append(by, h.By+" `"+h.Name+"`")
	}
	switch {
	case len(hidden) == 1:
		d.Help = append(d.Help, "the "+hidden[0]+" that is meant is the predeclared one, which "+by[0]+" of this program hides here: give that another name first")
	case len(hidden) > 1:
		d.Help = append(d.Help, "the "+both(hidden)+" that are meant are the predeclared ones, which "+both(by)+" of this program hide here: give those other names first")
	}
}

// both joins two or more texts as a sentence does: "a, b and c".
func both(texts []string) string {
	last := len(texts) - 1
	return strings.Join(texts[:last], ", ") + " and " + texts[last]
}

// pointsAt returns the parts of the program that a diagnostic points at: what its help
// says of them may quote a call that the program itself makes.
func (d *Diagnostic) pointsAt(file source.File) string {
	labels := []Label{d.Primary}
	labels = append(labels, d.Related...)
	out := []string{}
	for _, label := range labels {
		if start, end := label.Span.Start, label.Span.End; start >= 0 && end <= len(file.Text) && start < end {
			out = append(out, file.Text[start:end])
		}
	}
	return strings.Join(out, "\n")
}

// proposesCall reports whether a text proposes a call of a function by its name alone. A
// call that stands in written, what the text speaks of, is one that the program makes,
// and proposes nothing.
func proposesCall(text string, name string, written string) bool {
	for at := 0; at < len(text); {
		i := strings.Index(text[at:], name+"(")
		if i < 0 {
			return false
		}
		if i += at; (i == 0 || !joinsName(text[i-1])) && !strings.Contains(written, callAt(text[i:])) {
			return true
		}
		at = i + 1
	}
	return false
}

// callAt returns the call that a text begins with, up to the parenthesis that closes it,
// or up to the dots where a message leaves the rest of it out.
func callAt(text string) string {
	depth := 0
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '(':
			depth++
		case text[i] == ')':
			if depth--; depth == 0 {
				return text[:i+1]
			}
		case strings.HasPrefix(text[i:], "..."):
			return strings.TrimRight(text[:i], " ")
		}
	}
	return text
}

// joinsName reports whether a byte before a name makes it part of a longer one, or a
// member of something.
func joinsName(b byte) bool {
	return b == '_' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}
