package build

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// Opened is a package as an editor asks about it: what cb check says of it, with what the passes learned
// on the way.
type Opened struct {
	// File is what the places of the diagnostics lie in.
	File  source.File
	Diags []diag.Diagnostic
	// Tree and Info say what the program means as far as the checker understood it, also beside its
	// mistakes. A program that could not be read has neither, and Read is not set.
	Tree syntax.Tree
	Info check.Info
	Read bool
	// Lowered is the program with its frees written into it, where nothing is wrong with it.
	Lowered mir.Program
}

// Open checks a package as Check does, and hands on what the passes learned of it.
func Open(opts Options) Opened {
	targets := []string{opts.Source}
	targets = append(targets, opts.More...)
	prog, found := load.LoadFrom(opts.Texts, targets, opts.Target, headerReader{opts: opts})
	named, file, diags := upToTypes(prog, found, opts.Target, false, false)
	open := Opened{File: file, Diags: diags, Tree: named.tree, Info: named.info, Read: len(named.tree.Nodes) > 0}
	if !named.right {
		return open
	}
	named, lowered, warnings := belowTypes(prog, found, named, opts.Target, false, asked{hints: opts.Hints}, false)
	open.Diags, open.Tree, open.Info = warnings, named.tree, named.info
	if diag.Failed(warnings) {
		return open
	}
	open.Info.Types = lowered.Types // lowering goes on with the table of the checker
	program, wrong := checked(lowered)
	open.Lowered = program
	if len(wrong) > 0 {
		open.Diags = wrong
	} else if opts.Hints != NoHints {
		open.Diags = tried(opts, program, file, warnings)
	}
	return open
}
