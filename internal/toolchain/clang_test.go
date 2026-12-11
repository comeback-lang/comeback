package toolchain

import "testing"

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
