package toolchain

import (
	"path/filepath"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
)

// LLDBVariable is the environment variable that names the lldb to use.
const LLDBVariable = "CB_LLDB"

// The names of the debugger, and of the program of it that an editor speaks with.
const (
	debugger = "lldb"
	adapter  = "lldb-dap"
)

// FindLLDB locates the debugger LLDB, or, for an editor, the program beside it that speaks the Debug Adapter Protocol.
// The one beside clang comes first: it is as new as cb wants clang to be, where that of the system may be much older. On
// macOS the one of Apple comes first, which the system lets look into other programs. When there is none, it returns the
// diagnostic that says what is missing.
func FindLLDB(forEditor bool) (string, []diag.Diagnostic) {
	named, set := host.Getenv(LLDBVariable)
	set = set && named != ""
	path, found := "", false
	if set {
		path, found = host.LookPath(named)
	} else {
		if host.OS() == "darwin" {
			path, found = host.LookPath(debugger)
		}
		if clang, _ := ClangName(); !found {
			path, found = host.LookPath(clang)
			if found {
				path, found = beside(path, "clang", debugger)
			}
		}
		if !found {
			path, found = host.LookPath(debugger)
		}
	}
	where := "no program named `" + debugger + "` lies beside clang or is on the path"
	if set {
		where = LLDBVariable + " is set to `" + named + "`, and there is no such program"
	}
	if !found {
		return "", noDebugger(debugger, where)
	}
	if !forEditor {
		return path, []diag.Diagnostic{}
	}
	if other, found := beside(path, debugger, adapter); found {
		return other, []diag.Diagnostic{}
	}
	if other, found := host.LookPath(adapter); found {
		return other, []diag.Diagnostic{}
	}
	if finder, found := host.LookPath("xcrun"); found && host.OS() == "darwin" {
		if out, err := host.Run(finder, []string{"-f", adapter}); err == nil && out.Code == 0 {
			return strings.TrimSpace(out.Stdout), []diag.Diagnostic{}
		}
	}
	return "", noDebugger(adapter, "no program named `"+adapter+"` lies beside `"+path+"` or is on the path; LLDB has it since version 18, and an editor speaks with it")
}

// beside returns the path of a tool that was installed together with another one: a program in the same folder with the
// same mark of a version, as `lldb-22` beside `clang-22`, or one in the folder that the other really lies in.
func beside(path string, name string, other string) (string, bool) {
	folder, file := filepath.Split(path)
	if strings.Contains(file, name) {
		if found, is := host.LookPath(filepath.Join(folder, strings.Replace(file, name, other, 1))); is {
			return found, true
		}
	}
	real, err := host.RealPath(path)
	if err != nil {
		return "", false
	}
	return host.LookPath(filepath.Join(filepath.Dir(real), other))
}

func noDebugger(program string, where string) []diag.Diagnostic {
	install := "install the package of LLDB, which is usually named lldb, or set the environment variable " + LLDBVariable + " to the lldb to use"
	if host.OS() == "darwin" {
		install = "install the command line tools of Xcode with `xcode-select --install`, or set the environment variable " + LLDBVariable + " to the lldb to use"
	}
	return []diag.Diagnostic{{
		Code:      diag.DebuggerNotFound,
		Message:   "`" + program + "` was not found",
		Unlocated: true,
		Notes:     []string{where, "cb builds the program, and the debugger LLDB runs it and shows its variables"},
		Help:      []string{install},
	}}
}
