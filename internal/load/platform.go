package load

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// LeftOut is a file of a package's directory that is no part of the package on the
// target of the build.
type LeftOut struct {
	Name string // its name in the directory of the package
	Why  string // what in the file says so: "its name ends in `_linux`"
}

// suffixOf returns the system and the processor that the name of a file ends in, each
// empty when it names none. The rule is Go's: the last words of the name, after an
// underscore, where a `_test` at the end does not count. A file that is called
// `linux.cb` has no word before its name and is built for every target.
func suffixOf(name string) (string, string) {
	name, _, _ = strings.Cut(name, ".")
	first := strings.Index(name, "_")
	if first < 0 {
		return "", ""
	}
	words := strings.Split(strings.TrimSuffix(name, "_test")[first:], "_")
	n := len(words)
	if system, _ := syntax.BuildSystem(words[n-1]); system {
		return words[n-1], ""
	}
	if processor, _ := syntax.BuildProcessor(words[n-1]); !processor {
		return "", ""
	}
	if n >= 2 {
		if system, _ := syntax.BuildSystem(words[n-2]); system {
			return words[n-2], words[n-1]
		}
	}
	return "", words[n-1]
}

// nameLeavesOut says why the name of a file takes it out of its package on a target,
// and returns nothing for a file that the name leaves in.
func nameLeavesOut(name string, on target.Target) string {
	system, processor := on.BuildNames()
	wantSystem, wantProcessor := suffixOf(name)
	if (wantSystem == "" || wantSystem == system) && (wantProcessor == "" || wantProcessor == processor) {
		return ""
	}
	end := ""
	if wantSystem != "" {
		end = "_" + wantSystem
	}
	if wantProcessor != "" {
		end += "_" + wantProcessor
	}
	return "its name ends in `" + end + "`"
}

// lineLeavesOut says why the `//cb:build` line of a file takes it out of its package on
// a target, and returns nothing for a file that is left in. A line with a mistake
// leaves its file in: the parser reads the file then and reports the mistake where it
// is.
func lineLeavesOut(text string, on target.Target) string {
	lines := syntax.BuildLines(text, 0, len(text))
	if len(lines) != 1 {
		return ""
	}
	expr, diags := syntax.ParseBuildLine(text, lines[0])
	if len(diags) > 0 || expr.Holds(on.BuildNames()) {
		return ""
	}
	return "its line `" + text[lines[0].Start:lines[0].End] + "` does not hold for " + on.Shown()
}

// WhyLeftOut says why a file of a directory is no part of its package on a target, and
// returns nothing for a file that is. The name of the file is asked first.
func WhyLeftOut(name string, text string, on target.Target) string {
	if why := nameLeavesOut(name, on); why != "" {
		return why
	}
	return lineLeavesOut(text, on)
}

// noFile reports a package of which every file is left out on the target. at is the
// import that names the package, where located is set: the package that the command
// line names has no place in a file.
func noFile(message string, at source.Span, located bool, left []LeftOut, on target.Target) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.NoFileForTarget,
		Message:   message,
		Unlocated: !located,
		Help:      []string{"add a file for this target, or one for every target, with no system and no processor in its name and no `//cb:build` line"},
	}
	if located {
		d.Primary = diag.Label{Span: at, Text: "every file of this package is for another target"}
	}
	for _, f := range left {
		d.Notes = append(d.Notes, "`"+f.Name+"` is left out: "+f.Why)
	}
	system, processor := on.BuildNames()
	names := "`" + system + "` and `" + processor + "`"
	if system == "linux" || system == "darwin" {
		names = "`" + system + "`, `" + processor + "` and, in a `//cb:build` line, `unix`"
	}
	d.Notes = append(d.Notes, "the names that hold for "+on.Shown()+" are "+names)
	return d
}
