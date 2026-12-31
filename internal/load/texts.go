package load

import (
	"github.com/comeback-lang/comeback/internal/host"
)

// Texts has the texts of source files as they are in memory, where they differ from what the
// disk has: those that `cb fix` has changed and not written yet. Each file is named by its path
// from the root of the file system. The zero value has none.
type Texts struct {
	paths []string
	texts []string
}

// Held returns the text that a file has in memory, and whether it has one.
func (t Texts) Held(path string) (string, bool) {
	full := absolute(path)
	for i, p := range t.paths {
		if p == full {
			return t.texts[i], true
		}
	}
	return "", false
}

// Read returns the text of a source file: the one in memory where there is one, and else what
// the disk has.
func (t Texts) Read(path string) (string, error) {
	if len(t.paths) > 0 {
		if text, held := t.Held(path); held {
			return text, nil
		}
	}
	return host.ReadSource(path)
}

// With returns the texts with that of one file put in the place of the one it had. The texts it
// is called on stay as they are.
func (t Texts) With(path string, text string) Texts {
	full, out := absolute(path), Texts{paths: []string{}, texts: []string{}}
	for i, p := range t.paths {
		if p != full {
			out.paths = append(out.paths, p)
			out.texts = append(out.texts, t.texts[i])
		}
	}
	out.paths = append(out.paths, full)
	out.texts = append(out.texts, text)
	return out
}

// Paths returns the files that have a text in memory, in the order in which they were given one.
func (t Texts) Paths() []string {
	return t.paths
}
