package toolchain

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
)

// MuslVariable is the environment variable that names the folder in which musl is installed.
const MuslVariable = "CB_MUSL_SYSROOT"

// Musl is where the C library of a static program on Linux lies.
//
// Every file is named by cb. clang takes the target `x86_64-linux-musl` where no musl is installed, and
// links glibc without a word.
type Musl struct {
	Libraries string // the folder of libc.a and of the files with which a program starts
	Headers   string
	Triple    string // the target that clang is given
	Unwinder  string // the folder of gcc's unwinder and of the files that go with it
	// Own is set where musl is the C library of this machine. clang links with it then unasked, and
	// nothing else is set.
	Own bool
}

// muslFolders is a pair of folders in which musl is installed.
type muslFolders struct {
	libraries string
	headers   string
}

// muslPlaces returns the places in which packages install musl, for a processor in the words of clang:
// Debian and Ubuntu, Arch Linux, Fedora, and musl's own way of installing itself.
func muslPlaces(processor string) []muslFolders {
	name := processor + "-linux-musl"
	return []muslFolders{
		{"/usr/lib/" + name, "/usr/include/" + name},
		{"/usr/lib/musl/lib", "/usr/lib/musl/include"},
		{"/usr/" + name + "/lib64", "/usr/" + name + "/include"},
		{"/usr/" + name + "/lib", "/usr/" + name + "/include"},
		{"/usr/local/musl/lib", "/usr/local/musl/include"},
	}
}

// muslParts are the files of musl that a static program is made with: the C library, and what stands
// before and behind the code of the program.
var muslParts = []string{"libc.a", "rcrt1.o", "crti.o", "crtn.o"}

// unwinderParts are the files of gcc that a static program is made with: what brings a panic out of a
// function, the functions for what the processor cannot do by itself, and what stands around the code.
var unwinderParts = []string{"libgcc_eh.a", "libgcc.a", "crtbeginS.o", "crtendS.o"}

// lacks returns the first of some files that a folder does not hold, or "".
func lacks(folder string, files []string) string {
	for _, name := range files {
		if !host.Exists(filepath.Join(folder, name)) {
			return name
		}
	}
	return ""
}

// onMusl reports whether clang makes programs with musl unless it is told otherwise, as on Alpine Linux.
func onMusl(clang Clang) bool {
	for _, line := range strings.Split(clang.Report, "\n") {
		if name, found := strings.CutPrefix(line, "Target: "); found {
			return strings.HasSuffix(strings.TrimSpace(name), "-musl")
		}
	}
	return false
}

// FindMusl finds what a static program is linked with on Linux, for a processor in Go's words. When it
// cannot, it returns the diagnostic that says what is missing and how it is installed.
func FindMusl(clang Clang, processor string) (Musl, []diag.Diagnostic) {
	if onMusl(clang) {
		return Musl{Own: true}, []diag.Diagnostic{}
	}
	name := "x86_64"
	if processor == "arm64" {
		name = "aarch64"
	}
	named, _ := host.Getenv(MuslVariable)
	folders, diags := findMusl(named, muslPlaces(name))
	if len(diags) > 0 {
		return Musl{}, diags
	}
	unwinder := ""
	if at := clang.FileOf(unwinderParts[0]); at != "" {
		unwinder = filepath.Dir(at)
	}
	if diags := withoutUnwinder(clang, unwinder); len(diags) > 0 {
		return Musl{}, diags
	}
	return Musl{Libraries: folders.libraries, Headers: folders.headers, Triple: name + "-linux-musl", Unwinder: unwinder}, []diag.Diagnostic{}
}

// purposeOfMusl says what musl is for, in a note.
const purposeOfMusl = "a static program on Linux is linked with musl, a C library made for that: glibc still loads files of the machine when a program that it is linked into runs"

// findMusl finds the folders of musl: those of the folder that is named, when one is, and otherwise the
// first of places that hold it.
func findMusl(named string, places []muslFolders) (muslFolders, []diag.Diagnostic) {
	if named != "" {
		at := muslFolders{filepath.Join(named, "lib"), filepath.Join(named, "include")}
		file := lacks(at.libraries, muslParts)
		if file != "" {
			file = "lib/" + file
		} else if lacks(at.headers, []string{"stdio.h"}) != "" {
			file = "include/stdio.h"
		}
		if file == "" {
			return at, []diag.Diagnostic{}
		}
		return muslFolders{}, []diag.Diagnostic{{
			Code:      diag.StaticPartMissing,
			Message:   "`" + named + "` is no folder that musl is installed in",
			Unlocated: true,
			Notes:     []string{MuslVariable + " is set to `" + named + "`, which holds no `" + file + "`", purposeOfMusl},
			Help:      []string{"set " + MuslVariable + " to the folder that holds `lib` and `include` of musl, as `/usr/local/musl`"},
		}}
	}
	tried, part := []string{}, ""
	for _, at := range places {
		file := lacks(at.libraries, muslParts)
		if file == "" && lacks(at.headers, []string{"stdio.h"}) == "" {
			return at, []diag.Diagnostic{}
		}
		if part == "" && file != "" && len(muslParts) > 0 && host.Exists(filepath.Join(at.libraries, "crti.o")) {
			part = "`" + at.libraries + "` holds a part of musl, and no `" + file + "`: systems may pack that apart"
		}
		tried = append(tried, at.libraries)
	}
	notes := []string{MuslVariable + " is not set, and none of " + strings.Join(tried, ", ") + " holds it", purposeOfMusl}
	if part != "" {
		notes[0] = part
	}
	return muslFolders{}, []diag.Diagnostic{{
		Code:      diag.StaticPartMissing,
		Message:   "musl was not found, which a static program is linked with",
		Unlocated: true,
		Notes:     notes,
		Help: []string{
			"install musl: `apt install musl-dev` on Debian and Ubuntu, `dnf install musl-devel musl-libc-static` on Fedora, `pacman -S musl` on Arch Linux",
			"or set " + MuslVariable + " to the folder in which musl was installed from its source",
		},
	}}
}

// withoutUnwinder returns the diagnostic about a clang that finds no unwinder of gcc in the folder, and
// nothing when all is there.
func withoutUnwinder(clang Clang, folder string) []diag.Diagnostic {
	file := unwinderParts[0]
	if folder != "" {
		file = lacks(folder, unwinderParts)
	}
	if file == "" {
		return []diag.Diagnostic{}
	}
	return []diag.Diagnostic{{
		Code:      diag.StaticPartMissing,
		Message:   "clang does not find `" + file + "`, which a static program is linked with",
		Unlocated: true,
		Notes: []string{
			"it belongs to gcc, whose unwinder brings a panic out of a function, and `" + clang.Path + "` was asked for it",
		},
		Help: []string{"install gcc: `apt install gcc` on Debian and Ubuntu, `dnf install gcc` on Fedora, `pacman -S gcc` on Arch Linux"},
	}}
}
