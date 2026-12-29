package rtir

import (
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// OfSystem says why a program may not define a name that every program has from its system, neither in a C file nor
// for a function that C calls, or returns nothing for another name. The linker takes that definition for all of
// them, and says a word about it only where the other stands in an object file.
func OfSystem(name string) string {
	switch name {
	case "malloc", "calloc", "realloc", "free", "cfree", "aligned_alloc", "posix_memalign", "memalign", "valloc", "pvalloc", "reallocarray", "malloc_usable_size", "free_sized", "free_aligned_sized":
		return "the memory of the whole program comes and goes through the functions around `malloc`: that of its comeback code, of the C library and of every other library, and the linker would give them all this one without a word"
	case "_start", "__start", "_init", "_fini", "_edata", "_end", "__bss_start", "__data_start", "data_start", "_IO_stdin_used", "__dso_handle", "__TMC_END__", "_DYNAMIC", "_GLOBAL_OFFSET_TABLE_", "__gmon_start__", "__ehdr_start", "__executable_start":
		return "the C library and the linker bring `" + name + "` with them: a program is started, ended and laid out with it"
	}
	for _, start := range []string{"__libc_", "__init_array_", "__fini_array_", "__preinit_array_", "__cxa_", "__stack_chk_", "__tls_", "__pthread_", "__wasm_", "__wasilibc_"} {
		if strings.HasPrefix(name, start) {
			return "the C library brings `" + name + "` with it, and runs every program with its own"
		}
	}
	if OfCompiler(name) {
		return "the compiler calls `" + name + "` where the processor has no instruction for something, in the comeback code of the program as well, and the linker would give it this one without a word"
	}
	for _, start := range []string{"_Unwind_", "_dl_", "dl_iterate_phdr", "__register_frame", "__deregister_frame", "__gcc_personality_", "__gxx_personality_"} {
		if strings.HasPrefix(name, start) {
			return "the system finds its way through the stack with `" + name + "`, and every panic of the program goes that way"
		}
	}
	return ""
}

// InPlaceOf returns the functions of the C library in the place of which clang may call the one with a name when it
// optimizes. They stand in no IR that cb reads, which clang has not optimized yet.
func InPlaceOf(name string) []string {
	for _, w := range insteadOf {
		if w.name == name {
			return w.from
		}
	}
	return []string{}
}

// written is a function of the C library that clang writes a call of where a program calls another one.
type written struct {
	name string
	from []string
}

var insteadOf = []written{
	{"puts", []string{"printf", "vprintf"}},
	{"putchar", []string{"printf", "vprintf"}},
	{"fwrite", []string{"fprintf", "vfprintf", "fputs"}},
	{"fputs", []string{"fprintf", "vfprintf"}},
	{"fputc", []string{"fprintf", "vfprintf", "fputs", "fwrite"}},
	{"strcpy", []string{"sprintf", "snprintf", "vsprintf", "vsnprintf"}},
	{"stpcpy", []string{"strcpy", "strcat", "sprintf", "snprintf"}},
	{"strdup", []string{"strndup"}},
	{"strchr", []string{"strstr", "strrchr", "strpbrk", "strcspn"}},
	{"strncmp", []string{"strstr"}},
	{"memchr", []string{"strchr", "strstr", "strpbrk"}},
	{"memrchr", []string{"strrchr"}},
	{"copysign", []string{"pow", "fabs"}},
	{"exp2", []string{"pow"}},
	{"exp2f", []string{"powf"}},
	{"exp10", []string{"pow"}},
	{"exp10f", []string{"powf"}},
	{"ldexp", []string{"pow", "exp2"}},
	{"ldexpf", []string{"powf", "exp2f"}},
	{"sincos", []string{"sin", "cos"}},
	{"sincosf", []string{"sinf", "cosf"}},
}

// OfCompiler reports whether a name is that of a function in the library that comes with a compiler: for
// atomics (`__aarch64_ldadd8_relax`), for the features of the processor, for the checks of a sanitizer, and
// for numbers. Those of the last say on which types they work: `__udivti3` divides numbers of 128 bits.
func OfCompiler(name string) bool {
	rest, is := strings.CutPrefix(name, "__")
	if !is {
		return false
	}
	for _, start := range []string{"aarch64_", "atomic_", "sync_", "cpu_", "init_cpu_", "emutls_", "asan_", "tsan_", "ubsan_", "sanitizer_", "chkstk", "morestack", "probestack", "clear_cache"} {
		if strings.HasPrefix(rest, start) {
			return true
		}
	}
	bare := strings.TrimRight(rest, "234")
	kind, to := onType(bare)
	if to == "" {
		return false
	}
	// `__floatuntidf` and `__extendhfsf2` make a number of another type.
	if stem, from := onType(kind); from != "" {
		switch stem {
		case "fix", "fixuns", "float", "floatun", "floatuns", "extend", "trunc":
			return true
		}
	}
	if bare == rest {
		return false
	}
	// The others say how many numbers they have to do with: `__addsf3`, `__popcountdi2`.
	switch kind {
	case "abs", "absv", "add", "addv", "sub", "subv", "mul", "mulo", "mulv", "neg", "negv", "div", "udiv", "mod", "umod", "divmod", "udivmod", "powi",
		"ashl", "ashr", "lshr", "bswap", "clrsb", "clz", "ctz", "ffs", "parity", "popcount",
		"cmp", "ucmp", "eq", "ne", "lt", "le", "gt", "ge", "unord":
		return true
	}
	return false
}

// onType takes the type off the end of the name of a function for numbers, as `ti` off `udivti`.
func onType(name string) (string, string) {
	for _, number := range []string{"hi", "si", "di", "ti", "hf", "bf", "sf", "df", "xf", "tf", "hc", "sc", "dc", "xc", "tc"} {
		if kind, is := strings.CutSuffix(name, number); is {
			return kind, number
		}
	}
	return name, ""
}

// unasked has the functions of the C library that the machine code of a program calls where nothing in
// its IR names them.
var unasked = []string{"memcpy", "memmove", "memset", "memcmp", "bcmp", "bzero", "strlen", "fmod", "fmodf", "pow", "powf", "sqrt", "sqrtf", "floor", "ceil", "trunc", "round", "exp", "log", "sin", "cos", "abort", "memset_pattern16"}

// scheduled has what the scheduler of goroutines uses, on the systems where there are threads.
var scheduled = []string{"usleep", "sched_yield", "sched_getaffinity", "sched_setaffinity", "sysconf", "clock_gettime", "open", "read", "close", "munmap",
	"madvise", "pthread_mutex_init", "pthread_cond_init", "pthread_cond_wait", "pthread_cond_signal", "pthread_sigmask",
	"pthread_cond_timedwait_relative_np", "stdout", "__stdoutp"}

// InAnyProgram returns the names of the C library that some program uses without a word of it in its
// source. No C file defines one, also where its own program does not come to such a call: a package that
// was right does not become wrong with the first `go` statement of a program that imports it.
func InAnyProgram(on target.Target) []string {
	names := []string{}
	for name := range CFunctions(on) {
		names = append(names, name)
	}
	sort.Strings(names)
	all := []string{}
	all = append(all, unasked...)
	if !target.Or(on).WASI {
		all = append(all, scheduled...)
	}
	all = append(all, names...)
	return all
}
