package load

import (
	"path/filepath"
	"sort"

	"github.com/comeback-lang/comeback/internal/host"
)

// Texts has the texts of source files as they are in memory, where they differ from what the
// disk has: those that `cb fix` has changed and not written yet. Each file is named by its path
// from the root of the file system, with every link on the way followed: a file that has two
// names has one text. The zero value has none.
type Texts struct {
	paths []string
	texts []string
}

// Held returns the text that a file has in memory, and whether it has one.
func (t Texts) Held(path string) (string, bool) {
	if len(t.paths) == 0 {
		return "", false
	}
	full := fileOf(path)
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
	if text, held := t.Held(path); held {
		return text, nil
	}
	return host.ReadSource(path)
}

// With returns the texts with that of one file put in the place of the one it had. The texts it
// is called on stay as they are.
func (t Texts) With(path string, text string) Texts {
	full, out := fileOf(path), Texts{paths: []string{}, texts: []string{}}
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

// List returns the entries of a directory in the order of their names, those files among them that are in memory and
// not on the disk yet, as a new file that is open in an editor.
func (t Texts) List(dir string) ([]host.Entry, error) {
	entries, err := host.ListDir(dir)
	at, known, added := fileOf(dir), map[string]bool{}, false
	for _, e := range entries {
		known[e.Name] = true
	}
	for _, p := range t.paths {
		if name := filepath.Base(p); filepath.Dir(p) == at && !known[name] {
			entries = append(entries, host.Entry{Name: name})
			added = true
		}
	}
	if err != nil && !added {
		return []host.Entry{}, err
	}
	if added {
		sort.SliceStable(entries, func(i int, j int) bool { return entries[i].Name < entries[j].Name })
	}
	return entries, nil
}

// fileOf returns the path of the file that a path leads to. Where there is no such file, that is so of its directory,
// and where there is none either, it is the path itself.
func fileOf(path string) string {
	full := absolute(path)
	if real, err := host.RealPath(full); err == nil {
		return absolute(real)
	}
	if real, err := host.RealPath(filepath.Dir(full)); err == nil {
		return filepath.Join(absolute(real), filepath.Base(full))
	}
	return full
}

// Paths returns the files that have a text in memory, in the order in which they were given one.
func (t Texts) Paths() []string {
	return t.paths
}
