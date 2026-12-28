package load

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
)

// CExtension is the extension of a file of C that is compiled with its package.
const CExtension = ".c"

// otherLanguages has the extensions of files that a C compiler takes as well and that are not C.
var otherLanguages = []string{".cc", ".cpp", ".cxx", ".C", ".m", ".mm", ".s", ".S", ".asm"}

// addC finds the C files in the directory of a package. Their names say for which system and which
// processor they are, as those of its other files do. A package that is made of the files that the
// command line names has none.
func (l *loader) addC(p int, directory bool) {
	entries, err := host.ListDir(l.pkgs[p].dir)
	if err != nil {
		// Whoever lists the files of the package reports it.
		return
	}
	for _, e := range entries {
		if e.Dir {
			continue
		}
		why := ""
		switch {
		case strings.HasSuffix(e.Name, CExtension):
			switch {
			case strings.HasPrefix(e.Name, "_") || strings.HasPrefix(e.Name, "."):
				why = "its name starts with `" + e.Name[:1] + "`"
			case strings.HasSuffix(e.Name, "_test"+CExtension):
				why = "its name ends in `_test`"
			case !directory:
				why = "the command line names files, and not the directory of the package"
			default:
				why = nameLeavesOut(e.Name, l.on)
			}
		case isOfOtherLanguage(e.Name):
			why = "cb compiles C with a package, and no other language"
		default:
			continue
		}
		if why != "" {
			l.pkgs[p].cLeft = append(l.pkgs[p].cLeft, LeftOut{Name: e.Name, Why: why})
			continue
		}
		shown := filepath.Join(l.pkgs[p].shown, e.Name)
		if other, plain := plainName(e.Name); !plain {
			l.diags = append(l.diags, diag.Diagnostic{
				Code:      diag.CFileNotTaken,
				Message:   "the name of the C file `" + shown + "` holds " + other,
				Unlocated: true,
				Notes:     []string{"a C file is compiled with the package in whose directory it lies, and its name is made of the letters A to Z, digits, `_`, `+`, `-` and `.`, so that it means the same to every C compiler and on every disk"},
				Help:      []string{"rename the file; or, where it is no part of the package, put it into another directory"},
			})
			continue
		}
		path := filepath.Join(l.pkgs[p].dir, e.Name)
		if err := host.CanRead(path); err != nil {
			l.diags = append(l.diags, fileError("cannot read the C file `"+shown+"`", err)...)
			continue
		}
		l.pkgs[p].c = append(l.pkgs[p].c, CFile{Name: e.Name, Shown: shown, Path: path})
	}
}

func isOfOtherLanguage(name string) bool {
	for _, extension := range otherLanguages {
		if strings.HasSuffix(name, extension) {
			return true
		}
	}
	return false
}

// plainName reports whether the name of a file is one that cb hands to a C compiler, and else says
// what in it is not.
func plainName(name string) (string, bool) {
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_+-.", r) {
			continue
		}
		switch {
		case r == ' ':
			return "a space", false
		case r < ' ' || r == 0x7f:
			return "a control character", false
		}
		return "`" + string(r) + "`", false
	}
	return "", true
}
