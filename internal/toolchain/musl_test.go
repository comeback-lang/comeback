package toolchain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// muslIn makes the folders of musl below a folder, without the files that are named.
func muslIn(t *testing.T, without ...string) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{"include/stdio.h", "include/bits/alltypes.h"}
	for _, name := range muslParts {
		files = append(files, "lib/"+name)
	}
	for _, name := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		left := false
		for _, out := range without {
			left = left || out == name
		}
		if left {
			continue
		}
		// The head of an object file for x86_64.
		if err := os.WriteFile(path, append([]byte("\x7fELF"), 2, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 62, 0), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func placeIn(dir string) muslFolders {
	return muslFolders{filepath.Join(dir, "lib"), filepath.Join(dir, "include")}
}

func TestFindMusl(t *testing.T) {
	whole, empty := muslIn(t), t.TempDir()
	noLibrary, noHeaders := muslIn(t, "lib/libc.a"), muslIn(t, "include/stdio.h")
	// What glibc installs has the names of musl's files, but for one.
	glibc := muslIn(t, "include/bits/alltypes.h")

	// The places are tried in order, and one that lacks a part is passed over.
	if got, diags := findMusl("", "x86_64", []muslFolders{placeIn(empty), placeIn(noLibrary), placeIn(noHeaders), placeIn(glibc), placeIn(whole)}); len(diags) != 0 || got != placeIn(whole) {
		t.Errorf("found %+v, %v", got, diags)
	}
	// A folder that is named is the only one tried.
	if got, diags := findMusl(whole, "x86_64", []muslFolders{placeIn(empty)}); len(diags) != 0 || got != placeIn(whole) {
		t.Errorf("found %+v, %v", got, diags)
	}
	for _, c := range []struct {
		name   string
		named  string
		places []muslFolders
		parts  []string
	}{
		{"a folder without musl", empty, []muslFolders{placeIn(whole)}, []string{"`" + empty + "` is no folder that musl is installed in", "holds no `lib/libc.a`", "as `/usr/local/musl`"}},
		{"a folder without the headers", noHeaders, []muslFolders{}, []string{"holds no `include/stdio.h`"}},
		{"a folder of glibc", glibc, []muslFolders{}, []string{"holds no `include/bits/alltypes.h`, which every musl has: the files there belong to another C library"}},
		{"another processor", whole, []muslFolders{}, []string{"holds a musl for another processor: `lib/crti.o` is not for aarch64"}},
		{"nowhere", "", []muslFolders{placeIn(empty)}, []string{"musl was not found, which a static program is linked with", "none of " + filepath.Join(empty, "lib") + " holds it", "apt install musl-dev", "musl-libc-static", "pacman -S musl"}},
		{"a part of it", "", []muslFolders{placeIn(empty), placeIn(noLibrary)}, []string{"`" + filepath.Join(noLibrary, "lib") + "` holds a part of musl, and no `libc.a`"}},
	} {
		processor := "x86_64"
		if c.name == "another processor" {
			processor = "aarch64"
		}
		_, diags := findMusl(c.named, processor, c.places)
		if len(diags) != 1 || diags[0].Code != "E0311" {
			t.Errorf("%s: got %+v", c.name, diags)
			continue
		}
		all := diags[0].Message + "\n" + strings.Join(diags[0].Notes, "\n") + "\n" + strings.Join(diags[0].Help, "\n")
		for _, part := range c.parts {
			if !strings.Contains(all, part) {
				t.Errorf("%s: %q is not in\n%s", c.name, part, all)
			}
		}
	}
}

// TestOwnMusl: on a machine whose C library is musl, clang is left to find everything.
func TestOwnMusl(t *testing.T) {
	t.Setenv(MuslVariable, "")
	alpine := Clang{Path: "none", Report: "Alpine clang version 22.1.8\nTarget: x86_64-alpine-linux-musl\nThread model: posix\n"}
	if got, diags := FindMusl(alpine, "amd64"); len(diags) != 0 || !got.Own || got.Libraries != "" {
		t.Errorf("found %+v, %v", got, diags)
	}
	// A folder that the user names is taken there as well.
	t.Setenv(MuslVariable, t.TempDir())
	if got, diags := FindMusl(alpine, "amd64"); len(diags) != 1 || got.Own {
		t.Errorf("with %s: found %+v, %v", MuslVariable, got, diags)
	}
	if onMusl(Clang{Report: "clang version 22.1.8\nTarget: x86_64-pc-linux-gnu\n"}) {
		t.Error("a machine with glibc passes for one with musl")
	}
}

func TestWithoutUnwinder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range unwinderParts {
		if diags := withoutUnwinder(Clang{Path: "/usr/bin/clang"}, dir); len(diags) != 1 || diags[0].Code != "E0311" || !strings.Contains(diags[0].Message, "`"+name+"`") {
			t.Errorf("without %s: %+v", name, diags)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if diags := withoutUnwinder(Clang{}, dir); len(diags) != 0 {
		t.Errorf("with every part: %+v", diags)
	}
	if diags := withoutUnwinder(Clang{}, ""); len(diags) != 1 {
		t.Errorf("without a folder: %+v", diags)
	}
}
