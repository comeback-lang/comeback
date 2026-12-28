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
		if header == known.header || strings.HasSuffix(known.header, "/") && strings.HasPrefix(header, known.header) {
			return []string{known.installed()}
		}
	}
	return []string{}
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
