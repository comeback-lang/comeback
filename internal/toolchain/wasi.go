package toolchain

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
)

// WASISysrootVariable is the environment variable that names the WASI sysroot to use.
const WASISysrootVariable = "CB_WASI_SYSROOT"

// wasiSysroots are the places where packages install the WASI sysroot: Arch Linux,
// wasi-sdk, Homebrew on Apple silicon and on Intel, and last Debian and Ubuntu, whose
// wasi-libc keeps its libraries in /usr/lib/wasm32-wasi and its headers in
// /usr/include/wasm32-wasi, which makes /usr itself the sysroot.
var wasiSysroots = []string{"/usr/share/wasi-sysroot", "/opt/wasi-sdk/share/wasi-sysroot", "/opt/homebrew/share/wasi-sysroot", "/usr/local/share/wasi-sysroot", "/usr"}

// Sysroot is a WASI sysroot: the directory of wasi-libc, and the name its libraries are
// kept under, which is also the target clang is given.
type Sysroot struct {
	Path   string
	Triple string
}

// wasiTriples are the names a sysroot keeps its libraries under: the name of WASI
// preview 1 now, and the one older sysroots use for the same thing.
var wasiTriples = []string{"wasm32-wasip1", "wasm32-wasi"}

// holds returns the triple whose C library a directory holds, or "".
func holds(dir string) string {
	for _, triple := range wasiTriples {
		if host.Exists(dir + "/lib/" + triple + "/libc.a") {
			return triple
		}
	}
	return ""
}

// FindWASISysroot locates the WASI sysroot, from CB_WASI_SYSROOT or the places where
// packages install it. When it cannot, it returns the diagnostic that says how to
// install one.
func FindWASISysroot() (Sysroot, []diag.Diagnostic) {
	dir, _ := host.Getenv(WASISysrootVariable)
	found, diags := findSysroot(dir, wasiSysroots)
	// clang reads C files without a folder from which a path could lead on.
	if full, err := host.FullPath(found.Path); err == nil && found.Path != "" {
		found.Path = full
	}
	return found, diags
}

// findSysroot locates the WASI sysroot: the directory named, when one is, and otherwise
// the first of places that holds one.
func findSysroot(dir string, places []string) (Sysroot, []diag.Diagnostic) {
	purpose := "a module for wasm32-wasip1 is linked with wasi-libc, the C library of WASI, which lives in a directory of its own, the sysroot"
	if dir != "" {
		if triple := holds(dir); triple != "" {
			return Sysroot{Path: dir, Triple: triple}, []diag.Diagnostic{}
		}
		return Sysroot{}, []diag.Diagnostic{{
			Code:      diag.WASISysrootNotFound,
			Message:   "`" + dir + "` is not a WASI sysroot",
			Unlocated: true,
			Notes:     []string{WASISysrootVariable + " is set to `" + dir + "`, which holds no `lib/wasm32-wasip1/libc.a`", purpose},
			Help:      []string{"set " + WASISysrootVariable + " to the directory that holds `lib` and `include` of wasi-libc, as `/usr/share/wasi-sysroot`"},
		}}
	}
	for _, place := range places {
		if triple := holds(place); triple != "" {
			return Sysroot{Path: place, Triple: triple}, []diag.Diagnostic{}
		}
	}
	return Sysroot{}, []diag.Diagnostic{{
		Code:      diag.WASISysrootNotFound,
		Message:   "the WASI sysroot was not found",
		Unlocated: true,
		Notes: []string{
			WASISysrootVariable + " is not set, and none of " + strings.Join(places, ", ") + " holds wasi-libc",
			purpose,
		},
		Help: []string{
			"install wasi-libc: `pacman -S wasi-libc` on Arch Linux, `apt install wasi-libc` on Debian and Ubuntu, `brew install wasi-libc` on macOS",
			"or unpack the sysroot of a release of wasi-sdk, and set " + WASISysrootVariable + " to it",
		},
	}}
}

// WASIProblem looks, after clang could not link a module, for the parts of a toolchain
// for WebAssembly that clang needs besides the sysroot: the linker wasm-ld and the
// compiler runtime for wasm32. It returns the diagnostic of the first part that is
// missing, and nothing when both are there.
func WASIProblem(clang Clang, triple string) []diag.Diagnostic {
	major := strconv.Itoa(clang.Major)
	if out, err := host.Run(clang.Path, []string{"--target=" + triple, "-print-prog-name=wasm-ld"}); err == nil && out.Code == 0 {
		linker := strings.TrimSpace(out.Stdout)
		found := host.Exists(linker)
		if !found {
			_, found = host.LookPath(linker)
		}
		if !found {
			return []diag.Diagnostic{{
				Code:      diag.WASIToolMissing,
				Message:   "clang has no linker for WebAssembly",
				Unlocated: true,
				Notes:     []string{"clang links a WebAssembly module with wasm-ld, of LLVM's lld, and there is no wasm-ld beside `" + clang.Path + "` or on the path"},
				Help:      []string{"install lld of LLVM " + major + ", as clang is: `pacman -S lld` on Arch Linux, `apt install lld-" + major + "` on Debian and Ubuntu, `brew install lld` on macOS"},
			}}
		}
	}
	if out, err := host.Run(clang.Path, []string{"--target=" + triple, "-print-libgcc-file-name"}); err == nil && out.Code == 0 {
		runtime := strings.TrimSpace(out.Stdout)
		if runtime != "" && !host.Exists(runtime) {
			return []diag.Diagnostic{{
				Code:      diag.WASIToolMissing,
				Message:   "clang has no compiler runtime for wasm32",
				Unlocated: true,
				Notes:     []string{"clang links every module with its compiler runtime for the target, and `" + runtime + "` is not there"},
				Help:      []string{"install the compiler runtime for wasm32 of LLVM " + major + ", as clang is: `pacman -S wasi-compiler-rt` on Arch Linux, `apt install libclang-rt-" + major + "-dev-wasm32` on Debian and Ubuntu, the formula `wasi-runtimes` on macOS"},
			}}
		}
	}
	return []diag.Diagnostic{}
}
