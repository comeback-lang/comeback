package load

import (
	"os"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestSpell tells how two names that are alike differ: by case, by the Unicode form of
// a letter, or by both, and which letters are in another form.
func TestSpell(t *testing.T) {
	cases := []struct {
		name, other string
		cased       bool
		formed      bool
		differ      string
	}{
		{"Shapes", "shapes", true, false, "by upper and lower case"},
		{"\u00DCber", "U\u0308ber", false, true, "in the Unicode form of `\u00DC`"},
		{"u\u0308ber", "\u00DCber", true, true, "by upper and lower case and in the Unicode form of `\u00FC`"},
		{"U\u0308ber", "u\u0308ber", true, false, "by upper and lower case"},
		{"\u212Ait", "kit", true, true, "by upper and lower case and in the Unicode form of `K`"},
		{"\u00DCn\u00EB", "U\u0308ne\u0308", false, true, "in the Unicode form of `\u00DC` and `\u00EB`"},
		{"\u00DCn\u00EBs\u00FC", "U\u0308ne\u0308su\u0308", false, true, "in the Unicode form of `\u00DC`, `\u00EB` and `\u00FC`"},
		{"\u1100\u1161\u11A8", "\uAC01", false, true, "in the Unicode form of `\uAC01`"},
	}
	for _, c := range cases {
		if !alike(c.name, c.other) {
			t.Errorf("%+q and %+q are not alike", c.name, c.other)
			continue
		}
		s := spell(c.name, c.other)
		if s.cased != c.cased || s.formed != c.formed || s.differ() != c.differ {
			t.Errorf("spell(%+q, %+q): cased %v, formed %v, %q; want %v, %v, %q", c.name, c.other, s.cased, s.formed, s.differ(), c.cased, c.formed, c.differ)
		}
	}
	s := spell("\u00DCber", "U\u0308ber")
	if got, want := s.points("in the path", "in the name of the directory"), "`\u00DC` is U+00DC in the path and U+0055 U+0308 in the name of the directory"; got != want {
		t.Errorf("points: %q, want %q", got, want)
	}
	s = spell("u\u0308ber", "\u00DCber")
	if got, want := s.points("in this path", "in the other"), "`\u00FC` is U+0075 U+0308 in this path and `\u00DC` is U+00DC in the other"; got != want {
		t.Errorf("points: %q, want %q", got, want)
	}
	if alike("\u00DCber", "Uber") || alike("shapes", "shape") {
		t.Errorf("names that differ by more are alike")
	}
}

// TestImportPathInFormOfDirectory finds the directory a path names in another Unicode
// form, and offers the path as the directory is named; the message names the letter
// and its code points. A disk that cannot hold the two forms apart, as those of macOS,
// still holds the one directory, so the test runs everywhere.
func TestImportPathInFormOfDirectory(t *testing.T) {
	for _, c := range []struct {
		dir      string
		imported string
		want     string
		note     string
	}{
		{"U\u0308ber", "example.com/app/\u00DCber", "\"example.com/app/U\u0308ber\"", "`\u00DC` is U+00DC in the path and U+0055 U+0308 in the name of the directory"},
		{"\u00DCber", "example.com/app/U\u0308ber", "\"example.com/app/\u00DCber\"", "`\u00DC` is U+0055 U+0308 in the path and U+00DC in the name of the directory"},
		{"u\u0308ber", "example.com/app/\u00DCber", "\"example.com/app/u\u0308ber\"", "`\u00DC` is U+00DC in the path and `\u00FC` is U+0075 U+0308 in the name of the directory"},
	} {
		dir := module(t, map[string]string{
			"cb.mod":                mod,
			"main.cb":               "package main\n\nimport \"" + c.imported + "\"\n\nfunc main() {}\n",
			c.dir + "/\u00FCber.cb": "package \u00FCber\n",
		})
		_, diags := Load([]string{dir}, target.Native)
		if len(diags) != 1 || len(diags[0].Fixes) != 1 || diags[0].Fixes[0].Replacement != c.want {
			t.Errorf("%+q: got %+v, want one message whose fix is %+q", c.imported, diags, c.want)
			continue
		}
		found := false
		for _, note := range diags[0].Notes {
			found = found || strings.HasPrefix(note, c.note)
		}
		if !found {
			t.Errorf("%+q: no note starts with %q: %q", c.imported, c.note, diags[0].Notes)
		}
	}
}

// TestImportPathAmongDirectoriesInTwoForms refuses a path when two directories are named
// as it is but for the form of a letter: neither is the one it names. A disk that takes
// the two forms for one cannot hold both directories, and the test then has nothing to
// check.
func TestImportPathAmongDirectoriesInTwoForms(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":          mod,
		"main.cb":         "package main\n\nimport \"example.com/app/\u00FCber\"\n\nfunc main() {}\n",
		"u\u0308ber/a.cb": "package \u00FCber\n",
		"\u00DCber/a.cb":  "package \u00FCber\n",
		"U\u0308ber/a.cb": "package \u00FCber\n",
	})
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Skip("the disk takes two forms of a letter for one")
	}
	_, diags := Load([]string{dir}, target.Native)
	if len(diags) != 1 || len(diags[0].Fixes) != 0 || len(diags[0].Help) != 1 {
		t.Fatalf("got %+v, want one message with help and no fix", diags)
	}
	want := "the directories there differ from it by case and the Unicode form of `\u00FC` alone: "
	if text := diags[0].Primary.Text; !strings.Contains(text, want) {
		t.Errorf("the label is %q, want it to hold %q", text, want)
	}
}

// TestImportPathsInTwoForms refuses two imports of one package whose paths differ in the
// form of a letter, and names the letter as each writes it.
func TestImportPathsInTwoForms(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":         mod,
		"main.cb":        "package main\n\nimport (\n\t\"example.com/app/\u00FCber\"\n\t\"example.com/app/sketch\"\n)\n\nfunc main() {}\n",
		"\u00FCber/a.cb": "package \u00FCber\n",
		"sketch/s.cb":    "package sketch\n\nimport \"example.com/app/u\u0308ber\"\n",
	})
	_, diags := Load([]string{dir}, target.Native)
	if len(diags) != 1 || len(diags[0].Fixes) != 1 || diags[0].Fixes[0].Replacement != "\"example.com/app/\u00FCber\"" {
		t.Fatalf("got %+v, want one message whose fix is the path in form C", diags)
	}
	d := diags[0]
	if want := "differ only in the Unicode form of `\u00FC`"; !strings.Contains(d.Message, want) {
		t.Errorf("the message is %q, want it to hold %q", d.Message, want)
	}
	if want := "this path writes `\u00FC` as U+0075 U+0308"; d.Primary.Text != want {
		t.Errorf("the label is %q, want %q", d.Primary.Text, want)
	}
	if len(d.Related) != 1 || d.Related[0].Text != "the same path writes `\u00FC` as U+00FC here" {
		t.Errorf("the other label is %+v", d.Related)
	}
}
