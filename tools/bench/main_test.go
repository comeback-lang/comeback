package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCompareJudgesByMargin(t *testing.T) {
	before := map[string]result{
		"same":     {Instructions: 1e9, Cycles: 1e9, Peak: 10000, Size: 100000},
		"slower":   {Instructions: 1e9, Cycles: 1e9, Peak: 10000, Size: 100000},
		"noisy":    {Instructions: 1e9, Cycles: 1e9, Peak: 10000, Size: 100000},
		"leaner":   {Instructions: 1e9, Cycles: 1e9, Peak: 10000, Size: 100000},
		"uncount":  {Instructions: -1, Cycles: 1e9, Peak: 10000, Size: 100000},
		"tiny":     {Instructions: 1e5, Cycles: 1e5, Peak: 2000, Size: 17000},
		"unlisted": {Instructions: 1, Cycles: 1, Peak: 1, Size: 1},
	}
	now := map[string]result{
		"same":    before["same"],
		"slower":  {Instructions: 1.02e9, Cycles: 1.2e9, Peak: 10000, Size: 102000},
		"noisy":   {Instructions: 1.009e9, Cycles: 1.1e9, Peak: 10250, Size: 100900},
		"leaner":  {Instructions: 0.9e9, Cycles: 1e9, Peak: 5000, Size: 100000},
		"uncount": {Instructions: 5e9, Cycles: -1, Peak: 10000, Size: 100000},
		"tiny":    {Instructions: 9e5, Cycles: 9e5, Peak: 2150, Size: 17400},
		"new":     {Instructions: 1e9, Cycles: 1e9, Peak: 10000, Size: 100000},
	}
	names := []string{"same", "slower", "noisy", "leaner", "uncount", "tiny", "new"}
	var table strings.Builder
	worse, better := compare(&table, names, before, now, true)
	if got := strings.Join(worse, "; "); got != "slower (instructions, cycles, size)" {
		t.Errorf("worse: %s", got)
	}
	if got := strings.Join(better, "; "); got != "leaner (instructions, peak memory)" {
		t.Errorf("better: %s", got)
	}
	for _, line := range []string{"+2.0%", "+20.0%", "-50.0%", " - "} {
		if !strings.Contains(table.String(), line) {
			t.Errorf("the table does not show %q:\n%s", line, table.String())
		}
	}
	if strings.Contains(table.String(), "unlisted") {
		t.Errorf("the table shows a program that was not run:\n%s", table.String())
	}
	if worse, better := compare(&table, names, before, now, false); len(worse)+len(better) > 0 {
		t.Errorf("numbers of another clang are judged: %v, %v", worse, better)
	}
}

func TestWrittenIsReadBack(t *testing.T) {
	all := map[string]kept{
		"linux/amd64": {Clang: "23", Programs: map[string]result{"b": {Instructions: 1, Cycles: 2, Peak: 3, Size: 4}, "a": {Instructions: -1, Cycles: -1, Peak: 5, Size: 6}}},
		"linux/arm64": {Clang: "22", Programs: map[string]result{"a": {Instructions: 7, Cycles: 8, Peak: 9, Size: 10}}},
	}
	got := map[string]kept{}
	if err := json.Unmarshal([]byte(written(all)), &got); err != nil {
		t.Fatalf("%v in\n%s", err, written(all))
	}
	if !reflect.DeepEqual(got, all) {
		t.Errorf("got %v, and %v was written", got, all)
	}
}

func TestMiddle(t *testing.T) {
	r := middle([]result{{Instructions: 3, Peak: 9, wall: 3}, {Instructions: 1, Peak: 7, wall: 1}, {Instructions: 2, Peak: 8, wall: 2}})
	if r.Instructions != 2 || r.Peak != 8 || r.wall != 2 {
		t.Errorf("got %+v", r)
	}
}
