package build

import (
	"slices"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// TestAsks reads the words of each linker about a name that a library asks for.
func TestAsks(t *testing.T) {
	gnu := "/usr/bin/ld: /p/libone.a(one.o): in function `f':\none.c:(.text+0x5): undefined reference to `absent'\n/usr/bin/ld: one.c:(.text+0x9): undefined reference to `gone'\n/usr/bin/ld: /tmp/x.o: in function `main':\nx.c:(.text+0x5): undefined reference to `other'\n"
	lld := "ld.lld: error: undefined symbol: absent\n>>> referenced by one.c\n>>>               one.o:(f) in archive /p/libone.a\n\nld.lld: error: undefined symbol: other\n>>> referenced by x.c\n>>>               /tmp/x.o:(main)\n"
	apple := "Undefined symbols for architecture arm64:\n  \"_absent\", referenced from:\n      _f in libone.a[2](one.o)\n  \"_other\", referenced from:\n      _main in x.o\nld: symbol(s) not found for architecture arm64\n"
	shared := "/usr/bin/ld: /p/libone.so: undefined reference to `absent'\n"
	for _, c := range []struct {
		linker, said, name string
		want               bool
	}{
		{"GNU ld", gnu, "absent", true}, {"GNU ld", gnu, "gone", true}, {"GNU ld", gnu, "other", false},
		{"lld", lld, "absent", true}, {"lld", lld, "other", false},
		{"the linker of macOS", apple, "absent", true}, {"the linker of macOS", apple, "other", false},
		{"GNU ld of a shared library", shared, "absent", true},
	} {
		if got := asks(c.said, "one", c.name); got != c.want {
			t.Errorf("%s: that the library asks for %s is %v, want %v", c.linker, c.name, got, c.want)
		}
		if asks(c.said, "on", c.name) {
			t.Errorf("%s: a library with a shorter name asks for %s", c.linker, c.name)
		}
	}
}

// TestIncludedOf finds the libraries whose headers a C file includes.
func TestIncludedOf(t *testing.T) {
	for _, c := range []struct {
		text   string
		named  []mir.Library
		want   []string
		header string
	}{
		{"#include <stdio.h>\n", nil, nil, ""},
		{"#include <stdio.h>\n # include  <zlib.h> // for crc32\n", nil, []string{"z"}, "zlib.h"},
		{"#include <zlib.h>\n", []mir.Library{{Name: "z"}}, nil, ""},
		{"#include <openssl/evp.h>\n#include <zlib.h>\n", nil, []string{"ssl", "crypto"}, "openssl/evp.h"},
		{"#include <openssl/evp.h>\n", []mir.Library{{Name: "ssl"}}, []string{"crypto"}, "openssl/evp.h"},
		{"#include \"zlib.h\"\n#define A <zlib.h>\n", nil, nil, ""},
	} {
		got, header := includedOf(c.text, c.named)
		if !slices.Equal(got, c.want) || header != c.header {
			t.Errorf("%q: got %q of %q, want %q of %q", c.text, got, header, c.want, c.header)
		}
	}
}

// TestCalls finds the first place in a C file that calls a function.
func TestCalls(t *testing.T) {
	const text = "// f(1)\nint f(int);\n#define G f(2)\nint g(void) {\n\tputs(\"f(3)\"); /* f(4) */\n\treturn of(5) + f (6);\n}\n"
	at, found := calls(text, "f")
	if want := len(text) - len("f (6);\n}\n"); !found || at != want {
		t.Errorf("found is %v, at %d, want %d", found, at, want)
	}
	if _, found := calls(text, "g"); found {
		t.Error("a definition passes for a call")
	}
}
