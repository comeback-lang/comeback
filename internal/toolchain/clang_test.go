package toolchain

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		output string
		major  int
		apple  bool
		ok     bool
	}{
		{"clang version 23.1.5\nTarget: x86_64-pc-linux-gnu\nThread model: posix\n", 23, false, true},
		{"Ubuntu clang version 22.1.0 (++20260301083122+abcdef-1~exp1~20260301)\nTarget: aarch64-unknown-linux-gnu\n", 22, false, true},
		{"Homebrew clang version 22.1.2\nTarget: arm64-apple-darwin24.6.0\n", 22, false, true},
		{"Apple clang version 17.0.0 (clang-1700.0.13.3)\nTarget: arm64-apple-darwin24.5.0\n", 17, true, true},
		{"clang version 9.0.1 \n", 9, false, true},
		{"clang version 23.1.5", 23, false, true},
		{"gcc (GCC) 15.2.1 20260103\n", 0, false, false},
		{"clang version unknown\n", 0, false, false},
		{"", 0, false, false},
	}
	for _, c := range cases {
		v, ok := ParseVersion(c.output)
		if ok != c.ok || v.Major != c.major || v.Apple != c.apple {
			t.Errorf("ParseVersion(%q) = %+v, %v", c.output, v, ok)
		}
	}
}

func TestSupportedText(t *testing.T) {
	if got := SupportedText(); got != "LLVM 22 and 23" {
		t.Errorf("SupportedText() = %q; update this test together with the supported range", got)
	}
	if got := AnySupportedText(); got != "LLVM 22 or 23" {
		t.Errorf("AnySupportedText() = %q; update this test together with the supported range", got)
	}
}

// TestLibraryFolders checks, with the clang of this machine, that the folders of the system in which
// the linker looks for libraries are told, and that one of them holds the library of C itself.
func TestLibraryFolders(t *testing.T) {
	clang, diags := FindClang()
	if len(diags) > 0 {
		t.Skip("no clang that cb supports")
	}
	folders := clang.LibraryFolders([]string{})
	if runtime.GOOS == "linux" {
		found := false
		for _, folder := range folders {
			if _, err := os.Stat(filepath.Join(folder, "libc.so")); err == nil {
				found = true
			}
		}
		if !found {
			t.Errorf("none of %q holds libc.so", folders)
		}
	}
	if got := clang.LibraryFolders([]string{"--no-such-flag"}); len(got) > 0 {
		t.Errorf("a clang that refuses its arguments told %q", got)
	}
	none := Clang{Path: filepath.Join(t.TempDir(), "clang")}
	if got := none.LibraryFolders([]string{}); len(got) > 0 {
		t.Errorf("a clang that is not there told %q", got)
	}
}

// TestIdentity checks, with the clang of this machine, that what it makes its objects by
// is in its identity, wherever clang has it from, and that nothing else is.
func TestIdentity(t *testing.T) {
	clang, diags := FindClang()
	if len(diags) > 0 {
		t.Skip("no clang that cb supports")
	}
	t.Setenv("CCC_OVERRIDE_OPTIONS", "")
	args := []string{"-Wno-override-module", "-c"}
	seen := map[string]string{}
	add := func(what string, clang Clang, args []string) string {
		t.Helper()
		text, known := clang.Identity(args, "ir")
		if !known {
			t.Errorf("%s: no identity", what)
		}
		if other, taken := seen[text]; taken {
			t.Errorf("%s has the identity of %s", what, other)
		}
		seen[text] = what
		return text
	}
	first := add("the clang of this machine", clang, args)
	add("-O2", clang, []string{"-Wno-override-module", "-O2", "-c"})
	add("another target", clang, []string{"-Wno-override-module", "--target=wasm32-wasip1", "-c"})
	t.Setenv("CCC_OVERRIDE_OPTIONS", "+-O3")
	add("options from the environment", clang, args)
	t.Setenv("CCC_OVERRIDE_OPTIONS", "")
	t.Chdir(t.TempDir())
	if again, _ := clang.Identity(args, "ir"); again != first {
		t.Errorf("in another directory the identity is\n%s\nand was\n%s", again, first)
	}

	if runtime.GOOS == "windows" {
		return
	}
	// A script that stands before clang, with options of its own and some from outside.
	wrapper := clang
	wrapper.Path = filepath.Join(t.TempDir(), "clang")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(wrapper.Path, []byte("#!/bin/sh\n"+text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("exec '" + clang.Path + "' $CB_TEST_OPTIONS \"$@\"\n")
	t.Setenv("CB_TEST_OPTIONS", "")
	add("a script", wrapper, args)
	t.Setenv("CB_TEST_OPTIONS", "-O1")
	add("a script told more", wrapper, args)
	write("exec '" + clang.Path + "' $CB_TEST_OPTIONS \"$@\" # changed\n")
	add("another script under the same path", wrapper, args)

	for _, text := range []string{"exit 1\n", "echo 'something else' >&2\n"} {
		write(text)
		if _, known := wrapper.Identity(args, "ir"); known {
			t.Errorf("a clang that does not say what it would run has an identity: %q", text)
		}
	}
	wrapper.Path = filepath.Join(t.TempDir(), "clang")
	if _, known := wrapper.Identity(args, "ir"); known {
		t.Errorf("a clang that is not there has an identity")
	}
}
