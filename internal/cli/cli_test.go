package cli

import (
	"regexp"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	res := Run([]string{"version"})
	if res.Code != ExitOK || res.Stderr != "" {
		t.Fatalf("version: code %d, stderr %q", res.Code, res.Stderr)
	}
	want := regexp.MustCompile(`^cb version \S+ [a-z0-9]+/[a-z0-9]+\n$`)
	if !want.MatchString(res.Stdout) {
		t.Errorf("version output %q does not match %s", res.Stdout, want)
	}
}

func TestVersionRejectsArguments(t *testing.T) {
	res := Run([]string{"version", "extra"})
	if res.Code != ExitUsage || res.Stdout != "" {
		t.Errorf("got code %d, stdout %q", res.Code, res.Stdout)
	}
}

func TestNoArgumentsPrintsUsageAsError(t *testing.T) {
	res := Run([]string{})
	if res.Code != ExitUsage || res.Stdout != "" || !strings.Contains(res.Stderr, "Usage:") {
		t.Errorf("got code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
}

func TestHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		res := Run([]string{arg})
		if res.Code != ExitOK || res.Stderr != "" || res.Stdout != Usage() {
			t.Errorf("%s: got code %d, stderr %q", arg, res.Code, res.Stderr)
		}
	}
}

func TestUsageListsEveryCommand(t *testing.T) {
	usage := Usage()
	for _, c := range commands {
		if !strings.Contains(usage, "    "+c.name+" ") {
			t.Errorf("usage does not list %q", c.name)
		}
	}
}

func TestStubsReportNotImplemented(t *testing.T) {
	for _, c := range commands {
		if c.name == "version" {
			continue
		}
		res := Run([]string{c.name, "anything"})
		want := "cb " + c.name + ": not implemented yet\n"
		if res.Code != ExitUsage || res.Stderr != want || res.Stdout != "" {
			t.Errorf("%s: got code %d, stderr %q", c.name, res.Code, res.Stderr)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	res := Run([]string{"frobnicate"})
	if res.Code != ExitUsage || !strings.HasPrefix(res.Stderr, `cb: unknown command "frobnicate"`) {
		t.Errorf("got code %d, stderr %q", res.Code, res.Stderr)
	}
}
