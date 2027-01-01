package load

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/target"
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

// Together returns what cb is given to check or to run the program that a file belongs to: the folder of its package, or
// the file alone where the files of the folder are programs of their own. With a file of tests it is every file of the
// package and that one.
func Together(texts Texts, path string, on target.Target) []string {
	dir, name := filepath.Dir(path), filepath.Base(path)
	entries, err := texts.List(dir)
	if err != nil || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
		return []string{path}
	}
	files, programs := []string{}, 0
	for _, e := range entries {
		if e.Dir || !strings.HasSuffix(e.Name, Extension) || strings.HasPrefix(e.Name, "_") || strings.HasPrefix(e.Name, ".") || strings.HasSuffix(e.Name, "_test"+Extension) {
			continue
		}
		text, err := texts.Read(filepath.Join(dir, e.Name))
		if err != nil || WhyLeftOut(e.Name, text, on) != "" {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name))
		if strings.HasPrefix(text, "func main(") || strings.Contains(text, "\nfunc main(") {
			programs++
		}
		if programs > 1 {
			return []string{path}
		}
	}
	if strings.HasSuffix(name, "_test"+Extension) {
		files = append(files, path)
		return files
	}
	return []string{dir}
}

// Paths returns the files that have a text in memory, in the order in which they were given one.
func (t Texts) Paths() []string {
	return t.paths
}
