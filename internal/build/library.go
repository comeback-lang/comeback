package build

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// packing says how systems name the package that holds the files for building with a library. Debian
// and Ubuntu pack them apart from the library itself, and so does Fedora.
type packing struct {
	library string
	header  string // its header, or the folder of its headers
	debian  string
	fedora  string
	arch    string
	brew    string
}

// knownLibraries has the libraries that programs ask for most.
var knownLibraries = []packing{
	{"sqlite3", "sqlite3.h", "libsqlite3-dev", "sqlite-devel", "sqlite", "sqlite"},
	{"z", "zlib.h", "zlib1g-dev", "zlib-devel", "zlib", "zlib"},
	{"zstd", "zstd.h", "libzstd-dev", "libzstd-devel", "zstd", "zstd"},
	{"bz2", "bzlib.h", "libbz2-dev", "bzip2-devel", "bzip2", "bzip2"},
	{"lzma", "lzma.h", "liblzma-dev", "xz-devel", "xz", "xz"},
	{"ssl", "openssl/", "libssl-dev", "openssl-devel", "openssl", "openssl"},
	{"crypto", "openssl/", "libssl-dev", "openssl-devel", "openssl", "openssl"},
	{"curl", "curl/", "libcurl4-openssl-dev", "libcurl-devel", "curl", "curl"},
	{"png", "png.h", "libpng-dev", "libpng-devel", "libpng", "libpng"},
	{"xml2", "libxml/", "libxml2-dev", "libxml2-devel", "libxml2", "libxml2"},
	{"pq", "libpq-fe.h", "libpq-dev", "libpq-devel", "postgresql-libs", "libpq"},
}

// librariesFor returns the arguments for the linker that name the libraries of C, with those of a static
// program found by cb: the linker would take a shared library where it sees no other, or one that the
// system has for glibc.
func librariesFor(opts Options, musl toolchain.Musl, libraries []mir.Library) ([]string, []diag.Diagnostic) {
	apple := opts.Target.System == "darwin"
	if !opts.Target.Static || musl.Libraries == "" && !apple {
		return libraryFlags(opts, libraries), []diag.Diagnostic{}
	}
	folders := []string{}
	folders = append(folders, opts.Folders...)
	if musl.Libraries != "" {
		folders = append(folders, musl.Libraries)
	}
	args, diags := []string{}, []diag.Diagnostic{}
	for _, l := range libraries {
		archive, shared := "", ""
		for _, folder := range folders {
			start := filepath.Join(folder, "lib"+l.Name)
			if archive == "" && host.Exists(start+".a") {
				archive = start + ".a"
			}
			for _, ending := range []string{".so", ".dylib", ".tbd"} {
				if shared == "" && host.Exists(start+ending) {
					shared = start + ending
				}
			}
		}
		switch {
		case archive != "":
			if !filepath.IsAbs(archive) {
				// clang takes what starts with a `-` or a `@` for something else than a file.
				archive = "." + string(filepath.Separator) + archive
			}
			args = append(args, archive)
		case apple && shared == "":
			// One of the system, which stays apart from every program there.
			args = append(args, "-l"+l.Name)
		default:
			diags = append(diags, noArchive(l, shared, apple))
		}
	}
	if apple {
		args = append(args, "-lm")
	}
	return args, diags
}

// noArchive reports a library of which there is no file that can be put into a static program. shared is
// the file of a shared library that was found in its place, or "".
func noArchive(l mir.Library, shared string, apple bool) diag.Diagnostic {
	file := "`lib" + l.Name + ".a`"
	d := diag.Diagnostic{
		Code:    diag.LibraryNotFound,
		Message: "the library `" + l.Name + "` was not found for a static program",
		Primary: diag.Label{Span: l.Span, Text: "no folder has a " + file + ", which a static program holds as a part of itself"},
		Related: []diag.Label{},
	}
	if shared != "" {
		d.Notes = append(d.Notes, "`"+shared+"` is a shared library: it stays a file of its own, which the program would look for when it runs")
	}
	if !apple {
		d.Notes = append(d.Notes, "a static program is linked with musl, and the libraries that a system installs were built for glibc, so cb passes them over")
		d.Help = append(d.Help, "put the source of the library into the folder of a package: cb compiles its `.c` files for musl, as the rest of the program")
		d.Help = append(d.Help, "where you have a "+file+" that was built for musl, name its folder: `cb build --link=static --c-lib=FOLDER`")
		return d
	}
	d.Help = append(d.Help, "name the folder of a "+file+": `cb build --link=static --c-lib=FOLDER`", "or build without `--link=static`")
	return d
}

// absent returns the libraries that a linker says it did not find, each with the line that says so.
// The linkers cb meets say it in four ways:
//
//	cannot find -lname: No such file or directory    GNU ld
//	unable to find library -lname                    lld, and wasm-ld
//	library 'name' not found                         the linker of macOS
//	library not found for -lname                     the linker of macOS before Xcode 15
func absent(stderr string) (names []string, lines []string) {
	names, lines = []string{}, []string{}
	for _, line := range strings.Split(stderr, "\n") {
		name := ""
		for _, before := range []string{"cannot find -l", "unable to find library -l", "library not found for -l"} {
			if _, rest, found := strings.Cut(line, before); found {
				name = rest
				if end := strings.IndexAny(name, ": \t\r"); end >= 0 {
					name = name[:end]
				}
			}
		}
		if _, rest, found := strings.Cut(line, "library '"); found && strings.Contains(rest, "' not found") {
			name, _, _ = strings.Cut(rest, "'")
		}
		known := false
		for _, have := range names {
			known = known || have == name
		}
		if name != "" && !known {
			names = append(names, name)
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return names, lines
}

// noLibrary reports each library that the program names and the linker did not find, where the
// program names it. both has the arguments that clang is given whatever it makes. It returns nothing
// when the linker failed for another reason.
func noLibrary(opts Options, clang toolchain.Clang, both []string, program mir.Program, stderr string) []diag.Diagnostic {
	names, lines := absent(stderr)
	diags := []diag.Diagnostic{}
	for i, name := range names {
		for _, l := range program.Libraries {
			if l.Name != name {
				continue
			}
			d := diag.Diagnostic{
				Code:    diag.LibraryNotFound,
				Message: "the library `" + name + "` was not found",
				Primary: diag.Label{Span: l.Span, Text: "the linker finds no library of this name"},
				Related: []diag.Label{},
				Notes:   []string{"the linker said: " + lines[i]},
			}
			if there := toRun(opts, clang, both, name); there != "" {
				d.Primary.Text = "the library is there for running programs, and not for building them"
				d.Notes = append(d.Notes, "a program that is built needs `lib"+name+".so`, and this machine has only `"+there+"`, which programs load when they run: systems pack the files for building apart")
			}
			if opts.Target.WASI {
				d.Notes = append(d.Notes, "a library for "+target.Or(opts.Target).Name+" is built for it, as the program is: one of this machine cannot be linked")
			} else {
				d.Help = append(d.Help, installs(name))
			}
			d.Help = append(d.Help, "where the library lies in a folder of its own, name the folder: `cb build --c-lib=FOLDER`")
			diags = append(diags, d)
		}
	}
	return diags
}

// installs says how the files for building with a library are installed.
func installs(name string) string {
	for _, known := range knownLibraries {
		if known.library == name {
			return known.installed()
		}
	}
	return "install the files for building with it: Debian and Ubuntu usually pack them as `lib" + name + "-dev`, and Fedora as `" + name + "-devel`"
}

// installed says how the package is installed.
func (p packing) installed() string {
	return "install the files for building with it: `apt install " + p.debian + "` on Debian and Ubuntu, `dnf install " + p.fedora + "` on Fedora, `pacman -S " + p.arch + "` on Arch Linux, `brew install " + p.brew + "` on macOS"
}

// installsHeader says how the library is installed that a header belongs to, where cb knows it.
func installsHeader(header string) []string {
	for _, known := range knownLibraries {
		if known.brings(header) {
			return []string{known.installed()}
		}
	}
	return []string{}
}

// brings reports whether a header belongs to the library.
func (p packing) brings(header string) bool {
	return header == p.header || strings.HasSuffix(p.header, "/") && strings.HasPrefix(header, p.header)
}

// includedOf returns the libraries that a C file includes a header of, as far as cb knows them, with one
// such header. A library that the program names already is left out.
func includedOf(text string, named []mir.Library) (libraries []string, header string) {
	for _, line := range strings.Split(text, "\n") {
		rest, is := strings.CutPrefix(strings.TrimSpace(line), "#")
		if !is {
			continue
		}
		rest, is = strings.CutPrefix(strings.TrimSpace(rest), "include")
		if !is {
			continue
		}
		name, _, closed := strings.Cut(strings.TrimPrefix(strings.TrimSpace(rest), "<"), ">")
		if !closed {
			continue
		}
		for _, known := range knownLibraries {
			have := !known.brings(name) || header != "" && header != name
			for _, l := range named {
				have = have || l.Name == known.library
			}
			if !have {
				libraries, header = append(libraries, known.library), name
			}
		}
	}
	return libraries, header
}

// toRun returns the file of a library that programs load when they run, where the machine has that
// one and not the one for building: `libsqlite3.so.0` without `libsqlite3.so`. It is empty otherwise.
func toRun(opts Options, clang toolchain.Clang, both []string, name string) string {
	folders := []string{}
	folders = append(folders, opts.Folders...)
	folders = append(folders, clang.LibraryFolders(both)...)
	for _, folder := range folders {
		files, err := host.ListFiles(folder)
		if err != nil {
			continue
		}
		for _, f := range files {
			if strings.HasPrefix(f.Name, "lib"+name+".so.") {
				return filepath.Join(folder, f.Name)
			}
		}
	}
	return ""
}
