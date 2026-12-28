package toolchain

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
)

// ClangVariable is the environment variable that names the clang to use.
const ClangVariable = "CB_CLANG"

// Clang is a clang that cb can drive.
type Clang struct {
	Path   string
	Major  int
	Report string // all that `clang --version` says
}

// SupportedText returns the supported LLVM versions in words, as "LLVM 22 and 23".
func SupportedText() string {
	switch MaxLLVM - MinLLVM {
	case 0:
		return "LLVM " + strconv.Itoa(MinLLVM)
	case 1:
		return "LLVM " + strconv.Itoa(MinLLVM) + " and " + strconv.Itoa(MaxLLVM)
	}
	return "LLVM " + strconv.Itoa(MinLLVM) + " to " + strconv.Itoa(MaxLLVM)
}

// AnySupportedText names the supported LLVM versions as a choice, as "LLVM 22 or 23".
func AnySupportedText() string {
	if MaxLLVM == MinLLVM+1 {
		return "LLVM " + strconv.Itoa(MinLLVM) + " or " + strconv.Itoa(MaxLLVM)
	}
	return SupportedText()
}

// ClangName returns the program cb will look for: the value of CB_CLANG if it is set,
// and otherwise clang. The second result says whether the name came from CB_CLANG.
func ClangName() (string, bool) {
	if name, set := host.Getenv(ClangVariable); set && name != "" {
		return name, true
	}
	return "clang", false
}

// Version is what the first line of `clang --version` says.
type Version struct {
	Line  string // the line itself, as clang printed it
	Major int
	Apple bool // Apple's clang, whose version numbers are not LLVM's
}

// ParseVersion reads the output of `clang --version`. It returns false when the output
// does not come from a clang.
func ParseVersion(output string) (Version, bool) {
	line := output
	if end := strings.IndexByte(line, '\n'); end >= 0 {
		line = line[:end]
	}
	line = strings.TrimSpace(line)
	const marker = "clang version "
	at := strings.Index(line, marker)
	if at < 0 {
		return Version{}, false
	}
	rest := line[at+len(marker):]
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	major, err := strconv.Atoi(rest[:digits])
	if err != nil {
		return Version{}, false
	}
	return Version{Line: line, Major: major, Apple: strings.Contains(line, "Apple")}, true
}

// FindClang locates clang and checks that cb supports it. When it cannot, it returns
// the diagnostic that says why and what to do.
func FindClang() (Clang, []diag.Diagnostic) {
	name, fromVariable := ClangName()
	purpose := "cb turns a program into LLVM IR and needs clang to make the executable from it"
	install := "install clang from " + AnySupportedText() + ", or set the environment variable " + ClangVariable + " to the clang to use"

	path, found := host.LookPath(name)
	if !found {
		where := "no program named `clang` is on the path"
		if fromVariable {
			where = ClangVariable + " is set to `" + name + "`, and there is no such program"
		}
		return Clang{}, []diag.Diagnostic{{
			Code:      diag.ClangNotFound,
			Message:   "clang was not found",
			Unlocated: true,
			Notes:     []string{where, purpose},
			Help:      []string{install},
		}}
	}

	out, err := host.Run(path, []string{"--version"})
	if err != nil {
		return Clang{}, []diag.Diagnostic{{
			Code:      diag.ClangNotFound,
			Message:   "clang could not be started",
			Unlocated: true,
			Notes:     []string{"running `" + path + " --version` failed: " + err.Error(), purpose},
			Help:      []string{install},
		}}
	}
	version, ok := ParseVersion(out.Stdout)
	if !ok || out.Code != 0 {
		return Clang{}, []diag.Diagnostic{{
			Code:      diag.ClangUnsupported,
			Message:   "`" + path + "` is not a clang that cb can use",
			Unlocated: true,
			Notes:     []string{"`" + path + " --version` did not answer the way clang does", "this version of cb works with " + SupportedText()},
			Help:      []string{install},
		}}
	}
	report := "found `" + path + "`, which reports: " + version.Line
	if version.Apple {
		return Clang{}, []diag.Diagnostic{{
			Code:      diag.ClangUnsupported,
			Message:   "Apple's clang is not supported",
			Unlocated: true,
			Notes: []string{
				report,
				"Apple numbers its clang differently from LLVM, so cb cannot tell which LLVM it has",
				"this version of cb works with " + SupportedText(),
			},
			Help: []string{"install LLVM with a package manager, and set the environment variable " + ClangVariable + " to its clang"},
		}}
	}
	if !Supported(version.Major) {
		return Clang{}, []diag.Diagnostic{{
			Code:      diag.ClangUnsupported,
			Message:   "clang " + strconv.Itoa(version.Major) + " is not supported",
			Unlocated: true,
			Notes: []string{
				report,
				"this version of cb works with " + SupportedText() + "; the text form of LLVM IR changes between releases, so cb is tested against a fixed range",
			},
			Help: []string{install},
		}}
	}
	return Clang{Path: path, Major: version.Major, Report: out.Stdout}, []diag.Diagnostic{}
}

// LibraryFolders returns the folders of the system in which clang has the linker look for libraries,
// for the target that the arguments name. It returns none when clang does not say.
func (c Clang) LibraryFolders(args []string) []string {
	asked := []string{}
	asked = append(asked, args...)
	asked = append(asked, "-print-search-dirs")
	out, err := host.Run(c.Path, asked)
	if err != nil || out.Code != 0 {
		return []string{}
	}
	folders := []string{}
	for _, line := range strings.Split(out.Stdout, "\n") {
		if list, found := strings.CutPrefix(line, "libraries: ="); found {
			folders = append(folders, strings.Split(strings.TrimSpace(list), ":")...)
		}
	}
	return folders
}

// FileOf returns the path of a file that clang would link into a program, as `libgcc.a`, and "" when it
// finds none of that name.
func (c Clang) FileOf(name string) string {
	out, err := host.Run(c.Path, []string{"-print-file-name=" + name})
	path := strings.TrimSpace(out.Stdout)
	if err != nil || out.Code != 0 || path == name || !host.Exists(path) {
		return ""
	}
	return path
}

// Identity returns a text that is the same for two runs only when clang makes the same
// object file of the same text with the given arguments in both: which file clang is,
// and the command that it says it would run, which it is asked for and does not run. The
// command names the version, the processor and the system the object is for, and every
// option, also one that comes from a configuration file, from the environment or from a
// script that stands before clang. The second result is false when clang does not say.
//
// language is that of the text, in the words of clang: "ir" for LLVM IR, "cpp-output" for C whose
// macros are expanded.
//
// What no command shows is not in it: a clang whose libraries alone were built again
// under the same version, and the contents of a file that an option names.
func (c Clang) Identity(args []string, language string) (string, bool) {
	program, err := host.FileAt(c.Path)
	if err != nil {
		return "", false
	}
	// The command holds the current directory unless it is given another, and no object has
	// a use for it.
	asked := []string{"-###"}
	asked = append(asked, args...)
	asked = append(asked, "-ffile-compilation-dir=.", "-x", language, "-", "-o", "-")
	out, err := host.Run(c.Path, asked)
	if err != nil || out.Code != 0 || !strings.Contains(out.Stderr, "\"-cc1\"") {
		return "", false
	}
	return strconv.Quote(c.Path) + " " + strconv.FormatInt(program.Size, 10) + " " + strconv.FormatInt(program.Changed, 10) + "\n" +
		strconv.Quote(c.Report) + "\n" + strconv.Quote(out.Stderr) + "\n", true
}
