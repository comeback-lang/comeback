package syntax

import (
	"go/build/constraint"
	"math/rand"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

// TestBuildLinesReadAsInGo writes lines of random pieces, and holds cb to what the
// package go/build/constraint makes of them: the same lines can be read, and those that
// can hold on the same targets.
func TestBuildLinesReadAsInGo(t *testing.T) {
	pieces := []string{"linux", "darwin", "wasip1", "amd64", "arm64", "wasm", "unix", "windows", "js", "&&", "||", "!", "(", ")", "&&", "||", "!", "(", ")", "&", ","}
	random := rand.New(rand.NewSource(1))
	systems := [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}, {"wasip1", "wasm"}}
	readable := 0
	for i := 0; i < 60000; i++ {
		parts := []string{}
		for n := 1 + random.Intn(8); n > 0; n-- {
			parts = append(parts, pieces[random.Intn(len(pieces))])
		}
		text := strings.Join(parts, " ")
		line := "//cb:build " + text
		want, err := constraint.Parse("//go:build " + text)
		have, diags := ParseBuildLine(line, source.Span{Start: 0, End: len(line)})
		if (err == nil) != (len(diags) == 0) {
			t.Fatalf("%q: Go says %v, cb says %v", text, err, diags)
		}
		for _, d := range diags {
			if d.Primary.Span.Start < 0 || d.Primary.Span.End > len(line) || d.Primary.Span.Start >= d.Primary.Span.End {
				t.Fatalf("%q: the message %q points at %v", text, d.Message, d.Primary.Span)
			}
		}
		if err != nil {
			continue
		}
		readable++
		for _, on := range systems {
			holds := want.Eval(func(tag string) bool {
				return tag == on[0] || tag == on[1] || tag == "unix" && on[0] != "wasip1"
			})
			if have.Holds(on[0], on[1]) != holds {
				t.Fatalf("%q on %v: cb says %v", text, on, !holds)
			}
		}
	}
	if readable < 1000 {
		t.Errorf("only %d lines can be read", readable)
	}
}

// TestBuildNamesNear checks the name that is offered for one that is not known.
func TestBuildNamesNear(t *testing.T) {
	for name, want := range map[string]string{
		"linx": "linux", "Linux": "linux", "darwn": "darwin", "wasip": "wasip1", "amd46": "amd64", "unx": "unix",
		"macos": "darwin", "aarch64": "arm64", "wasi": "wasip1", "wasm32": "wasm", "windws": "windows",
		"debug": "", "ignore": "", "cgo": "", "go1.21": "", "x": "", "ab": "",
	} {
		d := unknownBuildName(name, source.Span{Start: 0, End: len(name)})
		have := ""
		if len(d.Fixes) > 0 {
			have = d.Fixes[0].Replacement
		}
		if have != want {
			t.Errorf("%s: %q is offered, want %q", name, have, want)
		}
	}
}
