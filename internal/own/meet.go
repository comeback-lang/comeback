package own

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file says why two parts of one slice or array are not known to share nothing (cuts.go
// decides it), for the messages about places that overlap.

// partsRule is what the brackets have to show.
const partsRule = "two parts are known to share nothing where one ends at the number or the variable at which the other begins, as `xs[:i]` and `xs[i:]` do"

// bracketed is a part of a slice or an array as the program writes it.
type bracketed struct {
	text string // all of it
	of   string // what stands before the brackets
	low  string // the index of an element, or the bound where a window begins
	high string // the bound where a window ends
	wide bool   // it is a window
}

// placeText returns the text of the place that stands at a span: alone, as what a statement gives a
// value to, or as what `copy` and `clear` write. It returns nothing where something else stands
// there, as the call of a function or two places.
func (c *checker) placeText(span source.Span) string {
	if span.End <= span.Start {
		return ""
	}
	text := c.p.File.Slice(span)
	for _, builtin := range []string{"copy(", "clear("} {
		if strings.HasPrefix(text, builtin) {
			text = text[len(builtin):]
		}
	}
	text = strings.TrimPrefix(text, "&")
	depth, end := 0, len(text)
	for i := 0; i < end; i++ {
		switch x := text[i]; {
		case x == '[':
			depth++
		case x == ']':
			depth--
		case x == '\n':
			return ""
		case depth == 0 && !strings.ContainsRune("*._", rune(x)) && x < 128 && !unicode.IsLetter(rune(x)) && !unicode.IsDigit(rune(x)):
			end = i // what comes behind the place
		}
	}
	behind := strings.TrimLeft(text[end:], " ")
	if end == 0 || end > 60 || strings.HasPrefix(behind, "(") || strings.HasPrefix(behind, "{") || strings.HasPrefix(behind, "or ") || strings.HasPrefix(behind, ", ") && !strings.HasPrefix(c.p.File.Slice(span), "copy(") {
		return ""
	}
	return text[:end]
}

// brackets reads what the program wrote at a span, where that ends with an index or with the bounds
// of a window.
func (c *checker) brackets(span source.Span) (bracketed, bool) {
	text := c.placeText(span)
	if !strings.HasSuffix(text, "]") {
		return bracketed{}, false
	}
	depth, open := 0, -1
	for i := len(text) - 1; i >= 0 && open < 0; i-- {
		switch text[i] {
		case ']', ')', '}':
			depth++
		case '[', '(', '{':
			depth--
			if depth == 0 {
				open = i
			}
		}
	}
	if open <= 0 {
		return bracketed{}, false
	}
	out := bracketed{text: text, of: text[:open]}
	inner := text[open+1 : len(text)-1]
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case ']', ')', '}':
			depth--
		case '[', '(', '{':
			depth++
		case ':':
			if depth == 0 {
				out.wide = true
				out.low, out.high = strings.TrimSpace(inner[:i]), strings.TrimSpace(inner[i+1:])
				return out, true
			}
		}
	}
	out.low = strings.TrimSpace(inner)
	out.high = out.low
	return out, true
}

// isName reports whether a text is a name and nothing else.
func isName(text string) bool {
	for i, r := range text {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return text != ""
}

// varied returns a bound with the variable that it was read from, whether or not the variable
// changed since. Nothing is known of a bound that the program computes.
func (ls *loans) varied(e end) end {
	if e.kind != endVar {
		return e
	}
	if of := ls.bounds.copies[e.local].of; of >= 0 {
		return end{kind: endVar, local: of, past: e.past}
	}
	return end{}
}

// meetingAt returns the two parts that two places go through at the last step to an element that
// they have in common, and whether everything before that step is one place for certain.
func (ls *loans) meetingAt(p mir.Place, ofP cut, q mir.Place, ofQ cut) (cut, cut, bool) {
	a, b, one, found := cut{}, cut{}, true, false
	for i := 0; i < len(p.Proj) && i < len(q.Proj); i++ {
		x, y := p.Proj[i], q.Proj[i]
		if x.Kind != y.Kind || x.Kind != mir.ProjIndex && (x.Field != y.Field || x.Type != y.Type) {
			break
		}
		if x.Kind != mir.ProjIndex {
			continue
		}
		one = one && (!found || a == b && a.from.kind != endAny)
		a, b, found = elementCut(x), elementCut(y), true
		if x.Local == anyElement {
			a = ofP
		}
		if y.Local == anyElement {
			b = ofQ
		}
		a = cut{from: ls.varied(a.from), to: ls.varied(a.to)}
		b = cut{from: ls.varied(b.from), to: ls.varied(b.to)}
	}
	return a, b, found && one
}

// changeOf returns where the function changes a variable: the first time behind a place in the
// text, or the first time of all.
func (ls *loans) changeOf(v int32, behind source.Span) (source.Span, bool) {
	at, found := source.Span{}, false
	for b := range ls.f.Blocks {
		if !ls.reached[b] {
			continue
		}
		for j, changes := range ls.bounds.changes[b] {
			for _, changed := range changes {
				if changed != v {
					continue
				}
				span := ls.f.Blocks[b].Term.Span
				if s, ok := ls.stmtAt(b, j); ok {
					span = s.Span
				}
				if span.End <= span.Start {
					continue
				}
				late, have := span.Start >= behind.Start, found && at.Start >= behind.Start
				if !found || late && !have || late == have && span.Start < at.Start {
					at, found = span, true
				}
			}
		}
	}
	return at, found
}

// inMap reports whether a place goes through an entry of a map, whose key says nothing of a part.
func (c *checker) inMap(p mir.Place) bool {
	of := mir.Place{Global: p.Global, Root: p.Root, Proj: []mir.Proj{}}
	for _, step := range p.Proj {
		if step.Kind == mir.ProjIndex && c.p.Types.Under(mir.PlaceType(c.p, c.f, of)) == types.KindMap {
			return true
		}
		of.Proj = append(of.Proj, step)
	}
	return false
}

// newName returns a name for a variable that a message offers to declare: one that no variable of the function
// has, and that no message offered for this function yet.
func (c *checker) newName() string {
	for _, name := range []string{"at", "here", "cut", "bound", "middle"} {
		taken := c.said["name "+name]
		for _, l := range c.f.Locals {
			taken = taken || l.Name == name
		}
		if !taken {
			c.said["name "+name] = true
			return name
		}
	}
	return "at"
}

// meets adds to a message why two parts of one slice or array, that an access and a borrow made
// before it go through, are not known to share nothing. It adds nothing where the program did not
// write the two as parts.
func (c *checker) meets(d *diag.Diagnostic, ls loans, p mir.Place, ofP cut, atP source.Span, q mir.Place, ofQ cut, atQ source.Span) {
	if !ls.bounds.known || !indexed(p) || !indexed(q) || c.inMap(p) {
		return
	}
	b, a, one := ls.meetingAt(p, ofP, q, ofQ)
	late, lateOk := c.brackets(atP)
	first, firstOk := c.brackets(atQ)
	if !lateOk || !firstOk {
		// Parts of elements, as `xs[i].name` and `xs[j].name`, are told of as they stand.
		one, other := one && a == b && a.from.kind != endAny, c.placeText(atP)
		if text := c.placeText(atQ); !one && strings.Contains(text, "[") && strings.Contains(other, "[") && text != other {
			d.Notes = append(d.Notes, "the brackets do not show that `"+text+"` and `"+other+"` share nothing: "+partsRule)
		}
		return
	}
	both := "`" + first.text + "` and `" + late.text + "`"
	open := func(x cut, t bracketed) bool { return x.to.kind == endAt || t.wide && t.high == "" }
	at := func(e end) string { return "`" + c.f.Locals[e.local].Name + "`" }
	switch {
	case !one:
		if first.text == late.text {
			return
		}
	case a.from.kind == endAt && b.from.kind == endAt && open(a, first) && open(b, late):
		if first.text != late.text {
			d.Notes = append(d.Notes, both+" both have the element "+strconv.FormatInt(max(a.from.num, b.from.num), 10))
		}
		return
	case a.from.kind == endVar && b.from.kind == endVar && a.from.local == b.from.local:
		if first.text != late.text {
			d.Notes = append(d.Notes, both+" both begin at "+at(a.from))
		}
		return
	case a.to.kind == endVar && !a.to.past && b.from.kind == endVar && a.to.local == b.from.local, b.to.kind == endVar && !b.to.past && a.from.kind == endVar && b.to.local == a.from.local:
		v := a.to
		if v.kind != endVar || v.past || b.from.kind != endVar || v.local != b.from.local {
			v = a.from
		}
		changed, found := ls.changeOf(v.local, atQ)
		if !found {
			break
		}
		d.Related = append(d.Related, diag.Label{Span: changed, Text: at(v) + " is changed here"})
		d.Notes = append(d.Notes, both+" are known to share nothing for as long as "+at(v)+" keeps its value, from where the first of them is made to where the two are last used")
		name := c.newName()
		help := []string{"cut both at a variable that is not changed meanwhile: `" + name + " := " + c.f.Locals[v.local].Name + "` before the first, and `" + name + "` in the brackets of both"}
		help = append(help, d.Help...)
		d.Help = help
		return
	}
	if first.text == late.text {
		if strings.Contains(first.of, "[") {
			d.Notes = append(d.Notes, "the two are written alike, `"+first.text+"`, and count as one part, also where a variable in the brackets has another value by then")
		}
		return
	}
	told := "the brackets do not show that " + both + " share nothing: " + partsRule
	for _, bound := range []struct {
		have end
		text string
	}{{b.from, late.low}, {a.to, first.high}, {a.from, first.low}, {b.to, late.high}} {
		if one && bound.have.kind == endAny && bound.text != "" {
			loose := "more than the statements of this function may change it"
			switch {
			case !isName(bound.text):
				told += "; nothing is computed for that"
			case late.low == first.high || late.high == first.low:
				told = both + " would share nothing if `" + bound.text + "` kept its value, but " + loose
			default:
				told += "; `" + bound.text + "` does not count, since " + loose
			}
			d.Notes = append(d.Notes, told)
			name := c.newName()
			help := []string{"give the bound a name before the first of the two, `" + name + " := " + bound.text + "`, and cut both there: `" + first.of + "[:" + name + "]` and `" + first.of + "[" + name + ":]`"}
			help = append(help, d.Help...)
			d.Help = help
			return
		}
	}
	d.Notes = append(d.Notes, told)
}
