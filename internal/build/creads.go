package build

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// This file holds the rule about the files that a C file reads: those of its program and the headers of
// the system. clang lists what it read, and cb looks at the list before anything is made of the file.
//
// A package comes from anyone, so nothing in the list is taken for granted that a C file could have
// arranged: neither what clang writes while it reads the file, nor how a path is spelled.

// inTree reports whether a path leads to a file of the tree of the program, every link followed.
func inTree(program mir.Program, path string) bool {
	root, err := host.RealPath(program.Root)
	if err != nil {
		return false
	}
	real, err := host.RealPath(path)
	return err == nil && inFolder(real, root)
}

// isRoot reports whether a path leads to the folder of the program itself.
func isRoot(program mir.Program, path string) bool {
	root, err := host.RealPath(program.Root)
	if err != nil {
		return false
	}
	real, err := host.RealPath(path)
	return err == nil && real == root
}

// filesRead returns the files that a rule for make names behind its colon, as clang writes it: a space
// in a name stands behind a backslash, and a dollar sign is doubled. Only a space and the end of a line
// part two names. A tab belongs to the name it stands in, since clang writes none of its own: a link
// called `x`, a tab, `y.h` would pass for the files `x` and `y.h` otherwise.
func filesRead(rule string) []string {
	_, rest, _ := strings.Cut(rule, ":")
	files := []string{}
	name := ""
	for i := 0; i < len(rest); i++ {
		b := rest[i]
		next := byte(0)
		if i+1 < len(rest) {
			next = rest[i+1]
		}
		switch {
		case b == '\\' && (next == ' ' || next == '#' || next == '\\'):
			name += string(rune(next))
			i++
		case b == '\\' && next == '\n':
		case b == '$' && next == '$':
			name += "$"
			i++
		case b == ' ' || b == '\n':
			if name != "" {
				files = append(files, name)
			}
			name = ""
		default:
			name += rest[i : i+1]
		}
	}
	if name != "" {
		files = append(files, name)
	}
	return files
}

// onlyOwn says which files a C file may read: those below the folder of `cb.mod`, or that of the package
// for a program without one.
const onlyOwn = "a C file reads the files of its program and the headers of the system, and no others: a package may come from anyone, and could put any file of the machine that builds it into the program"

// included finds the line of a file of the program that has another file read.
func (p *pages) included(f mir.CFile, own []string, path string) (source.Span, bool) {
	for _, from := range own {
		text, err := host.ReadSource(from)
		if err != nil {
			continue
		}
		at := 0
		for _, line := range strings.Split(text, "\n") {
			start := at
			at += len(line) + 1
			word := strings.TrimLeft(line, " \t")
			rest, directive := strings.CutPrefix(word, "#")
			if !directive {
				continue
			}
			rest = strings.TrimLeft(rest, " \t")
			if !strings.HasPrefix(rest, "include") && !strings.HasPrefix(rest, "embed") && !strings.HasPrefix(rest, "import") {
				continue
			}
			open := strings.IndexAny(line, "\"<")
			if open < 0 {
				continue
			}
			length := strings.IndexAny(line[open+1:], "\">")
			if length < 0 {
				continue
			}
			written := line[open+1 : open+1+length]
			if written != path && filepath.Join(filepath.Dir(from), written) != filepath.Clean(path) && !strings.HasSuffix(path, "/"+written) {
				continue
			}
			if part, read := p.page(from, shownAs(f, from)); read {
				return source.Span{Start: part.Start + start + open, End: part.Start + start + open + length + 2}, true
			}
		}
	}
	return source.Span{}, false
}

// climbed returns a path without its `..` elements. Each leads to the folder above the one that really
// lies there, which is another than the one before it in the path where that is a link.
func climbed(path string) (string, error) {
	const separator = string(filepath.Separator)
	out := filepath.VolumeName(path)
	for _, element := range strings.Split(strings.TrimPrefix(path, out), separator) {
		switch element {
		case "", ".":
		case "..":
			real, err := host.RealPath(out + separator)
			if err != nil {
				return "", err
			}
			out = strings.TrimSuffix(filepath.Dir(real), separator)
		default:
			out += separator + element
		}
	}
	return out, nil
}

// inFolder reports whether a path names a file below a folder of the system, both as climbed returns
// them. A file that is reached through such a folder is the system's, also where a link leads out of it.
func inFolder(path string, folder string) bool {
	return strings.HasPrefix(path, strings.TrimSuffix(folder, string(filepath.Separator))+string(filepath.Separator))
}

// systemFolders returns the folders in which clang says that it looks for headers. It says so before it
// opens the C file, so the first list is the one to read: a pragma in the file can have clang write
// whatever it likes behind that.
func systemFolders(said string) []string {
	folders := []string{}
	inList := false
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "End of search list") {
			break
		}
		if strings.HasPrefix(line, "#include ") {
			inList = true
			continue
		}
		if !inList || !strings.HasPrefix(line, " ") {
			continue
		}
		folder := strings.TrimSuffix(strings.TrimSpace(line), " (framework directory)")
		folders = append(folders, folder)
		if own, is := strings.CutSuffix(folder, "/include"); is && strings.HasSuffix(filepath.Dir(own), "/clang") {
			// The folder of clang itself, where the lists of its sanitizers lie as well.
			folders = append(folders, own)
		}
	}
	return folders
}

// misspelt returns the name of a file or a folder that clang may have read in the place of the one it
// lists. It writes a `/` for a backslash in its list, so `x\y.h` stands there as `x/y.h`, which may be
// another file. So no folder of the program that is on the way to a file may hold such a name. looked has
// those in which there is none.
func misspelt(program mir.Program, path string, looked map[string]bool) (string, error) {
	if filepath.Separator != '/' {
		return "", nil
	}
	if strings.Contains(path, `\`) {
		return path, nil
	}
	for at := 0; at < len(path); at++ {
		if path[at] != '/' {
			continue
		}
		folder := path[:at+1]
		if looked[folder] || !inTree(program, folder) && !isRoot(program, folder) {
			continue
		}
		entries, err := host.ListDir(folder)
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			if strings.Contains(e.Name, `\`) {
				return e.Name, nil
			}
		}
		looked[folder] = true
	}
	return "", nil
}

// readElsewhere reports each file that a C file reads and that belongs neither to the program nor to
// the system. A package comes from anyone, and could put any file of the machine that builds it into
// the program. said is what clang wrote, and rule the file with the list of what it read.
func (p *pages) readElsewhere(opts Options, program mir.Program, f mir.CFile, said string, rule string) []diag.Diagnostic {
	text, err := host.ReadFile(rule)
	if err != nil {
		return fileError("cannot read `"+rule+"`", err)
	}
	folders := []string{}
	for _, folder := range joined(systemFolders(said), opts.Includes) {
		if at, err := climbed(folder); err == nil {
			folders = append(folders, at)
		}
	}
	own, others := []string{}, []string{}
	diags := []diag.Diagnostic{}
	looked := map[string]bool{}
	for _, path := range filesRead(text) {
		name, err := misspelt(program, path, looked)
		if err != nil {
			return fileError("cannot read a directory on the way to `"+path+"`", err)
		}
		if name != "" {
			return []diag.Diagnostic{{
				Code:      diag.CFileReads,
				Message:   "a name with a backslash stands beside what the C file `" + f.Shown + "` reads: `" + name + "`",
				Unlocated: true,
				Notes:     []string{onlyOwn, "clang writes a `/` for a backslash in the list of what it read, so with such a name the list does not say which file that was"},
				Help:      []string{"give it a name without a backslash"},
			}}
		}
		at, err := climbed(path)
		system := false
		for _, folder := range folders {
			system = system || err == nil && inFolder(at, folder)
		}
		if system {
			continue
		}
		if inTree(program, path) {
			own = append(own, path)
		} else {
			others = append(others, path)
		}
	}
	for _, path := range others {
		d := diag.Diagnostic{
			Code:    diag.CFileReads,
			Message: "the C file `" + f.Shown + "` reads `" + filepath.Clean(shownBelow(f, path)) + "`, which is no file of the program",
			Notes:   []string{onlyOwn},
			Help:    []string{"copy the file to the program; or, where it is a header of a library, name its folder when you build: `cb build --c-include=FOLDER`"},
		}
		span, found := p.included(f, own, path)
		d.Primary = diag.Label{Span: span, Text: "read from here"}
		d.Unlocated = !found
		diags = append(diags, d)
	}
	return diags
}

// readLater reports the files that clang read for the text with every macro of a C file expanded. There
// are none, as a rule: each directive was carried out before. But a macro can write one, and a pragma
// too, on a line of the text that clang then reads. expanded is the file with the text, and rule the
// file with the list of what was read for it.
func (p *pages) readLater(f mir.CFile, expanded string, rule string) []diag.Diagnostic {
	text, err := host.ReadFile(rule)
	if err != nil {
		return fileError("cannot read `"+rule+"`", err)
	}
	for _, path := range filesRead(text) {
		if path == expanded {
			continue
		}
		d := diag.Diagnostic{
			Code:      diag.CFileReads,
			Message:   "the C file `" + f.Shown + "` reads `" + filepath.Clean(shownBelow(f, path)) + "` with a directive that a macro or a pragma writes",
			Unlocated: true,
			Notes:     []string{onlyOwn, "a directive of the preprocessor stands in the C file itself: one that comes out of a macro is no directive in C, and cb would not know that the program depends on the file"},
			Help:      []string{"write the directive itself, as `#include \"x.h\"`"},
		}
		if part, read := p.page(f.Path, f.Shown); read {
			if start, name := strings.Index(part.Text, path), len(path); start >= 0 {
				d.Unlocated = false
				d.Primary = diag.Label{Span: source.Span{Start: part.Start + start, End: part.Start + start + name}, Text: "the file is named here, and the line is no directive in C"}
			}
		}
		return []diag.Diagnostic{d}
	}
	return []diag.Diagnostic{}
}
