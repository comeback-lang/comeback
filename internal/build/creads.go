package build

import (
	"path/filepath"
	"strconv"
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
	var name strings.Builder
	for i := 0; i < len(rest); i++ {
		b := rest[i]
		next := byte(0)
		if i+1 < len(rest) {
			next = rest[i+1]
		}
		switch {
		case b == '\\' && (next == ' ' || next == '#' || next == '\\'):
			name.WriteByte(next)
			i++
		case b == '\\' && next == '\n':
		case b == '$' && next == '$':
			name.WriteByte('$')
			i++
		case b == ' ' || b == '\n':
			if name.Len() > 0 {
				files = append(files, name.String())
			}
			name.Reset()
		default:
			name.WriteByte(b)
		}
	}
	if name.Len() > 0 {
		files = append(files, name.String())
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

// ofEach reports whether the way to a file leads through a folder in which each process finds files of its
// own, such as `/proc/self/cwd`: clang may have read another file there than the one that cb finds.
func ofEach(path string) bool {
	const separator = string(filepath.Separator)
	const mostSteps = 10000 // a path has at most 4096 bytes, and links may lead to each other
	at, rest := "", path
	for steps := 0; rest != ""; steps++ {
		element, behind, _ := strings.Cut(rest, separator)
		rest = behind
		above := at[:max(strings.LastIndex(at, separator), 0)]
		switch element {
		case "", ".":
			continue
		case "..":
			at = above
			continue
		}
		above = at
		at += separator + element
		if at == "/proc" || at == "/dev/fd" || steps > mostSteps {
			return true
		}
		if to, link := host.LinkAt(at); link {
			at, rest = above, to+separator+rest
			if filepath.IsAbs(to) {
				at = ""
			}
		}
	}
	return false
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
		folders = append(folders, strings.TrimSuffix(strings.TrimSpace(line), " (framework directory)"))
	}
	return folders
}

// headerFolders returns the folders that `--c-include` names, as clang is given them. One of the program is
// written from the root of the program on, however it was named, so that a program is the same wherever its
// build is started: `__FILE__` has the path of a header. root is that of the program.
func headerFolders(opts Options, root string) []string {
	folders := []string{}
	from, err := host.RealPath(root)
	for _, folder := range opts.Includes {
		real, wrong := host.RealPath(folder)
		switch {
		case err != nil || wrong != nil:
		case real == from:
			folder = root
		case inFolder(real, from):
			folder = filepath.Join(root, strings.TrimPrefix(real, from))
		}
		if at, wrong := climbed(folder); wrong == nil {
			folder = at
		}
		folders = append(folders, folder)
	}
	return folders
}

// foldersOf returns the folders outside of the program whose files a C file may read, as climbed returns
// them. said is what clang wrote.
func foldersOf(opts Options, program mir.Program, said string) []string {
	folders := []string{}
	named := headerFolders(opts, program.Root)
	inside := map[string]bool{}
	for _, folder := range named {
		// What lies there comes with the program, and so does a link that leads out of it.
		inside[folder] = inTree(program, folder) || isRoot(program, folder)
	}
	for _, folder := range joined(systemFolders(said), named) {
		at, err := climbed(folder)
		if err != nil || inside[at] {
			continue
		}
		folders = append(folders, at)
		if own, is := strings.CutSuffix(at, "/include"); is && strings.HasSuffix(filepath.Dir(own), "/clang") {
			// The folder of clang itself, where the lists of its sanitizers lie as well.
			folders = append(folders, own)
		}
	}
	return folders
}

// misspelt returns the name of a file or a folder that clang may have read in the place of the one it
// lists. It writes a `/` for a backslash in its list, so `x\y.h` stands there as `x/y.h`, which may be
// another file. And it writes the end of a line in a name as it is, so that one name passes for two. So
// no folder of the program that is on the way to a file may hold such a name. looked has those in which
// there is none.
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
			if strings.ContainsAny(e.Name, "\\\n") {
				return e.Name, nil
			}
		}
		looked[folder] = true
	}
	return "", nil
}

// visible returns a path in which each control character is written with its number: `\x1b`. A tab is
// none that anything here stumbles over, and the end of a line is the matter of misspelt.
func visible(path string) string {
	var out strings.Builder
	for i := 0; i < len(path); i++ {
		if b := path[i]; (b < ' ' || b == 0x7f) && b != '\t' && b != '\n' {
			out.WriteString("\\x" + strconv.FormatUint(uint64(b)+0x100, 16)[1:])
			continue
		}
		out.WriteByte(path[i])
	}
	return out.String()
}

// readElsewhere reports each file that a C file reads and that belongs neither to the program nor to
// the system. A package comes from anyone, and could put any file of the machine that builds it into
// the program. said is what clang wrote, and rule the file with the list of what it read. The list may name
// headers that are not there, as they are written, when missing is set. absent has the names of those that
// clang told of, which is the first of them as a rule.
func (p *pages) readElsewhere(opts Options, program mir.Program, f mir.CFile, said string, rule string, missing bool, absent []string) []diag.Diagnostic {
	text, err := host.ReadFile(rule)
	if err != nil {
		return fileError("cannot read `"+rule+"`", err)
	}
	folders := foldersOf(opts, program, said)
	own, others := []string{}, []string{}
	diags := []diag.Diagnostic{}
	looked := map[string]bool{}
	for _, path := range filesRead(text) {
		if shown := visible(path); shown != path {
			return []diag.Diagnostic{{
				Code:      diag.CFileReads,
				Message:   "the C file `" + f.Shown + "` reads a file with a control character in its name: `" + shown + "`",
				Unlocated: true,
				Notes:     []string{"clang names the file in what it makes of the C file, and does not understand such a name when it reads that"},
				Help:      []string{"give it a name of letters, digits and signs"},
			}}
		}
		if missing && !filepath.IsAbs(path) {
			// clang finds no file by such a path (see cFlags), so it is the name of one that is not there.
			continue
		}
		if missing && !host.Exists(path) && isListed(absent, path) {
			continue
		}
		name, err := misspelt(program, path, looked)
		if err != nil {
			return fileError("cannot read a directory on the way to `"+path+"`", err)
		}
		if name != "" {
			sign, why := "a backslash", "clang writes a `/` for a backslash in the list of what it read"
			if strings.Contains(name, "\n") {
				sign, why = "the end of a line", "clang writes one name on two lines in the list of what it read"
			}
			return []diag.Diagnostic{{
				Code:      diag.CFileReads,
				Message:   "a name with " + sign + " in it stands beside what the C file `" + f.Shown + "` reads: `" + strings.ReplaceAll(name, "\n", `\n`) + "`",
				Unlocated: true,
				Notes:     []string{onlyOwn, why + ", so with such a name the list does not say which file that was"},
				Help:      []string{"give it a name without " + sign},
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
		if !filepath.IsAbs(path) || ofEach(path) {
			others = append(others, path)
			continue
		}
		if inTree(program, path) {
			own = append(own, path)
		} else {
			others = append(others, path)
		}
	}
	for _, path := range others {
		shown := path
		if !ofEach(path) {
			shown = filepath.Clean(shownBelow(f, program.Root, path))
		}
		d := diag.Diagnostic{
			Code:    diag.CFileReads,
			Message: "the C file `" + f.Shown + "` reads `" + shown + "`, which is no file of the program",
			Notes:   []string{onlyOwn},
			Help:    []string{"copy the file to the program; or, where it is a header of a library, name its folder when you build: `cb build --c-include=FOLDER`"},
		}
		switch {
		case ofEach(path):
			d.Message = "the C file `" + f.Shown + "` reads `" + shown + "` by a path that is another for each process"
			d.Notes = append(d.Notes, "the path leads through `/proc` or `/dev/fd`, where each process finds files of its own, so cb cannot say which file clang read there")
			d.Help = []string{"write the path of the file itself: for a file of the program, the one from the folder of the C file on"}
		case !host.Exists(path):
			d.Notes = append(d.Notes, "there is no file of this name now: clang writes a `/` for a backslash in the list of what it read, so the name may have one there")
		}
		span, found := p.included(f, own, path)
		d.Primary = diag.Label{Span: span, Text: "read from here"}
		d.Unlocated = !found
		diags = append(diags, d)
	}
	return diags
}

// isListed reports whether a list of what clang read names one of the files given, which are named as they
// are written in C.
func isListed(written []string, listed string) bool {
	for _, name := range written {
		if asListed(name) == asListed(listed) {
			return true
		}
	}
	return false
}

// asListed returns a name in a form in which the one that clang lists and the one in its messages are alike:
// the list has a `/` for each backslash and no `./` at the start, and a message has `<0xE9>` or `<U+200B>` for
// what it cannot show, so nothing outside of ASCII is compared.
func asListed(name string) string {
	var plain strings.Builder
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b == '<' && (strings.HasPrefix(name[i:], "<0x") || strings.HasPrefix(name[i:], "<U+")) {
			if end := strings.IndexByte(name[i:], '>'); end >= 0 {
				i += end
				continue
			}
		}
		switch {
		case b == '\\':
			plain.WriteByte('/')
		case b >= ' ' && b < 0x7f:
			plain.WriteByte(b)
		}
	}
	name = plain.String()
	for {
		rest, is := strings.CutPrefix(name, "./")
		if !is || strings.Trim(rest, "/") == "" {
			return name
		}
		name = strings.TrimLeft(rest, "/")
	}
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
		if path != expanded {
			return p.later(f, path)
		}
	}
	return []diag.Diagnostic{}
}

// later reports a file that a directive names which a macro or a pragma of a C file writes.
func (p *pages) later(f mir.CFile, path string) []diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.CFileReads,
		Message:   "the C file `" + f.Shown + "` reads `" + filepath.Clean(shownBelow(f, filepath.Dir(f.Path), path)) + "` with a directive that a macro or a pragma writes",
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

// namedLater returns the name of the first file that a directive in a text with every macro expanded has
// clang read. It is asked where clang gives no list of what it read, as for a file that is not there.
func namedLater(text string) string {
	for _, line := range strings.Split(text, "\n") {
		rest, directive := strings.CutPrefix(strings.TrimLeft(line, " \t"), "#")
		if !directive {
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		if !strings.HasPrefix(rest, "include") && !strings.HasPrefix(rest, "embed") && !strings.HasPrefix(rest, "import") {
			continue
		}
		open := strings.IndexAny(rest, "\"<")
		if open < 0 {
			continue
		}
		if length := strings.IndexAny(rest[open+1:], "\">"); length > 0 {
			return rest[open+1 : open+1+length]
		}
	}
	return ""
}

// rawNames writes the bytes outside of ASCII in the names of files as they are, in the lines of a text of
// C with its includes expanded that say where the next line comes from: `# 1 "/home/jos\303\251/a.c"`.
// clang writes them so, and refuses them when it reads the text again. from has the files that it read: no
// other line of the text is meant, such as one in a string that goes over many lines.
func rawNames(text string, from []string) string {
	wasRead := map[string]bool{}
	for _, path := range from {
		wasRead[path] = true
	}
	var out strings.Builder
	last := 0
	for at := 0; at < len(text); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text) - at
		}
		line := text[at : at+end]
		if path, is := markedFile(line); is && strings.Contains(line, "\\") && wasRead[path] {
			out.WriteString(text[last:at])
			for i := 0; i < len(line); i++ {
				if line[i] != '\\' || i+1 == len(line) {
					out.WriteString(line[i : i+1])
					continue
				}
				if b, is := octal(line[i+1:]); is && b >= 0x80 {
					out.WriteByte(b)
					i += 3
					continue
				}
				out.WriteString(line[i : i+2])
				i++
			}
			last = at + end
		}
		at += end + 1
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// octal reads the three digits with which clang writes a byte: `303`.
func octal(text string) (byte, bool) {
	if len(text) < 3 {
		return 0, false
	}
	n := 0
	for i := 0; i < 3; i++ {
		if text[i] < '0' || text[i] > '7' {
			return 0, false
		}
		n = n*8 + int(text[i]-'0')
	}
	return byte(n & 0xff), n <= 0xff
}

// markedFile returns the file that a line such as `# 12 "/usr/include/stdlib.h" 1 3 4` names, of which the
// next line is, and reports whether the line is one of these: a number, a name in quotes, and numbers.
func markedFile(line string) (string, bool) {
	rest, is := strings.CutPrefix(line, "# ")
	number, rest, quoted := strings.Cut(rest, " \"")
	if !is || !quoted || number == "" || strings.Trim(number, "0123456789") != "" {
		return "", false
	}
	end := closing(rest, '"')
	if end == len(rest) || strings.Trim(rest[end+1:], " 1234") != "" {
		return "", false
	}
	name := rest[:end]
	if !strings.Contains(name, "\\") {
		return name, true
	}
	var out strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '\\' && i+1 < len(name) {
			if b, is := octal(name[i+1:]); is {
				out.WriteByte(b)
				i += 3
				continue
			}
			i++
		}
		out.WriteString(name[i : i+1])
	}
	return out.String(), true
}
