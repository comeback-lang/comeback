package tests

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestDebuggerSettings holds what the extensions offer for a session of the debugger to what doc/debugging.md explains,
// and the words for each setting in Zed to those in VS Code.
func TestDebuggerSettings(t *testing.T) {
	var code struct {
		Contributes struct {
			Debuggers []struct {
				Attributes struct {
					Launch schema `json:"launch"`
				} `json:"configurationAttributes"`
			} `json:"debuggers"`
		} `json:"contributes"`
	}
	var zed schema
	for path, into := range map[string]any{"../editors/vscode/package.json": &code, "../editors/zed/debug_adapter_schemas/comeback.json": &zed} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if len(code.Contributes.Debuggers) != 1 {
		t.Fatalf("the extension of VS Code has %d debuggers", len(code.Contributes.Debuggers))
	}
	launch := code.Contributes.Debuggers[0].Attributes.Launch

	page, err := os.ReadFile("../doc/debugging.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(page), "| Setting | |\n")
	table, _, _ = strings.Cut(table, "\n\n")
	explained := []string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `(\\w+)` \\| ").FindAllStringSubmatch(table, -1) {
		explained = append(explained, m[1])
	}
	slices.Sort(explained)
	if got := launch.names(); !slices.Equal(got, explained) {
		t.Errorf("VS Code offers\n%v\nand doc/debugging.md explains\n%v", got, explained)
	}
	if got := zed.names(); !slices.Equal(got, explained) {
		t.Errorf("Zed offers\n%v\nand doc/debugging.md explains\n%v", got, explained)
	}
	for name, setting := range launch.Properties {
		says, other := setting.Description+setting.Markdown, zed.Properties[name].Description
		if !strings.HasPrefix(other, says) {
			t.Errorf("of %s VS Code says\n\t%s\nand Zed\n\t%s", name, says, other)
		}
	}
}

type schema struct {
	Properties map[string]struct {
		Description string `json:"description"`
		Markdown    string `json:"markdownDescription"`
	} `json:"properties"`
}

// names returns the settings that a person writes: Zed lists the kind of the session among them.
func (s schema) names() []string {
	out := []string{}
	for name := range s.Properties {
		if name != "request" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
