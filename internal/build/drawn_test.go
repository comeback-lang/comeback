package build

import (
	"fmt"
	"maps"
	"math/rand"
	"regexp"
	"slices"
	"strings"
)

// A drawing is a random function whose loops over functions lead borrows, windows and views of the function elsewhere,
// take something out of the views behind them, put calls off and return, while what is borrowed ends early and what holds
// it is read late. What it uses of types and functions is declared in testdata/turns.txt.
type drawing struct {
	*rand.Rand
	thing  thing
	result string // what is returned, by its type, or nothing
}

// thing is a family of values that a drawing is about.
type thing struct {
	params string              // the parameters
	from   map[string]string   // the types of results, with their clauses
	values []string            // declarations of what is borrowed from, each with a use
	kept   []string            // declarations of what borrows, or of what is given to it, each with a use
	leads  []string            // give a borrow, a window or a view another place
	takes  []string            // take something out of what a borrow leads to, or change it
	ends   []string            // end or change what is borrowed
	uses   []string            // read what borrows
	backs  map[string][]string // what is returned, by the type of the result
}

// items is about borrows and windows of values that are moved.
var items = thing{
	params: "xs inout []item, ys inout []item, k int",
	from:   map[string]string{"item": "item from (xs, ys)", "[]item": "[]item from (xs, ys)"},
	values: []string{
		"us := items(); each(us)", "vs := items(); each(vs)", "one := mk(3); say(one)", "two := mk(4); say(two)",
	},
	kept: []string{
		"p := &us[0]; say(p)", "q := &one; say(q)", "w := &vs[:]; each(w)", "g := &xs[1]; say(g)", "h := &xs[:]; each(h)",
	},
	leads: []string{
		"p = &us[v%2]", "p = &us[1]", "p = &vs[v%2]", "p = &one", "p = &w[0]", "p = &q", "p = &pick(&us, &vs, v)", "p = &g",
		"q = &two", "q = &one", "q = &p", "q = &us[2]", "q = &w[v%2]", "w = &us[1:]", "w = &w[1:]", "w = &vs[:2]", "w = &w[:]",
		"g = &ys[v%2]", "g = &xs[0]", "g = &h[0]", "h = &ys[1:]", "h = &h[1:]", "h = &xs[:]", "g = &pick(&xs, &ys, k)",
	},
	takes: []string{
		"more(&p)", "p = mk(6)", "q.name = \"q\"", "more(&q)", "w[0] = mk(7)", "wipes(&w)", "more(&g)", "wipes(&h)", "swap(&p, &q)",
		"t := replace(&p, mk(8)); say(t)", "p.list = append(p.list, 9)", "r := &p.list; r[0] = 5", "z := &w[0]; more(&z)",
	},
	ends: []string{
		"us = items()", "vs = []item{mk(5), mk(6), mk(7)}", "one = mk(9)", "longer(&us)", "vs = append(vs, mk(1))", "more(&one)",
		"two = mk(2)", "us[v%2] = mk(3)", "ys[0] = mk(1)", "wipes(&xs)", "more(&us[1])", "eat(replace(&two, mk(0)))",
	},
	uses: []string{"say(p)", "say(q)", "each(w)", "say(g)", "each(h)", "say(one)", "each(us)", "each(vs)", "say(p); say(q)", "say(w[0])"},
	backs: map[string][]string{
		"":       {"return"},
		"item":   {"return g", "return h[0]", "return xs[k]", "return ys[0]", "return pick(&xs, &ys, k)"},
		"[]item": {"return h", "return h[1:]", "return ys[k:]", "return xs[:]"},
	},
}

// views is about views, and about borrows of them.
var views = thing{
	params: "b []byte, k int",
	from:   map[string]string{"Row": "Row from b", "[]byte": "[]byte from b"},
	values: []string{
		"c := bytes(1); show2(c)", "rs := []Row{row(b, 0), row(b, 1)}; showr(rs[0])", "ts := []Row{row(b, 1), row(b, 2)}; showr(ts[0])",
		"no := []Twig{}; ws := []Twig{Twig{kids: no, key: b}, Twig{kids: no, key: b}}; println(len(ws))",
	},
	kept: []string{
		"x, y := Page{rows: rs, key: b}, Page{rows: ts, key: b}; println(len(x.rows), len(y.rows)); cur := &x; println(len(cur.rows))",
		"last := row(b, 2); showr(last)", "key := b[1:]; show2(key)", "d := Duo{a: row(b, 0), b: row(b, 1)}; showr(d.a); r := &d.a; showr(r)",
		"w := &rs[:]; showr(w[0])", "tw, tx := Twig{kids: ws, key: b}, Twig{kids: no, key: b}; ct := &tw; println(len(ct.kids), len(tx.kids)); ks := no; println(len(ks))",
		"o := Own{key: b, rows: []Row{row(b, 0), row(b, 1)}}; showr(o.rows[0])",
	},
	leads: []string{
		"cur = &x", "cur = &y", "r = &d.a", "r = &d.b", "r = &rs[v%2]", "r = &w[0]", "r = &o.rows[v%2]", "r = &last", "w = &rs[1:]",
		"w = &w[1:]", "w = &o.rows[:]", "w = &ts[:]", "ct = &tw", "ct = &tx", "ct = &ws[v%2]", "tx.kids = ws; ct = &tx", "x.rows = ts; cur = &x",
	},
	takes: []string{
		"cur.key = cur.key[1:]", "cur.rows = cur.rows[1:]", "cur.rows = ts", "x.rows = rs[1:]", "y = Page{rows: rs, key: c}", "last = cur.rows[0]",
		"last = r", "last.Key = r.Key", "last = row(c, v)", "last = rs[v%2]", "key = cur.key", "key = r.Key[1:]", "key = b[v:]", "r.Key = r.Key[1:]",
		"r.Key = c", "r = row(b, v)", "w[0] = row(b, 1)", "w[0].Key = w[0].Key[1:]", "d.a = d.b", "swap(&d.a, &d.b)", "o.rows[1] = r", "z := cur; println(len(z.rows))",
		"ks = ct.kids", "u := ct.kids; println(len(u))", "ct.key = b", "ct.kids = ct.kids[1:]", "t := r; showr(t)", "last = r.Cut(1)", "key = c[:2]",
		"t := cur.key; cur.key = t",
	},
	ends: []string{
		"c = bytes(2)", "c[0] = 65", "rs = []Row{row(b, 1), row(b, 0)}", "ts = append(ts, row(b, 0))", "rs[0] = row(b, 1)", "ws = []Twig{Twig{kids: no, key: b}}",
		"ws[0].key = b[1:]", "x = Page{rows: ts, key: b}", "tw = Twig{kids: no, key: b}", "o.rows = []Row{row(b, 1), row(b, 2)}", "d = Duo{a: row(b, 1), b: row(b, 2)}",
	},
	uses: []string{
		"showr(last)", "show2(key)", "showr(r)", "println(len(cur.rows), string(cur.key))", "showr(cur.rows[0])", "showr(w[0])", "showr(d.a)",
		"println(string(ct.key), len(ct.kids))", "for i := range ks { show2(ks[i].key) }", "showr(o.rows[0])", "show2(x.key)", "showr(rs[1])",
	},
	backs: map[string][]string{
		"":       {"return"},
		"Row":    {"return last", "return r", "return cur.rows[0]", "return row(b, 1)", "return w[0]", "return d.b"},
		"[]byte": {"return key", "return r.Key", "return cur.key", "return b[1:]", "return last.Key"},
	},
}

var (
	drawnTurn  = regexp.MustCompile(`\bv\b`)
	drawnNames = regexp.MustCompile(`\b[a-z]+\b`)
	drawnDecls = regexp.MustCompile(`(?:^|; )([a-z]+(?:, [a-z]+)?) := `)
)

// drawn returns the function of a seed.
func drawn(seed int64) string {
	d := drawing{Rand: rand.New(rand.NewSource(seed)), thing: items}
	if seed%2 == 0 {
		d.thing = views
	}
	results := slices.Sorted(maps.Keys(d.thing.from))
	d.result = d.of("", "", "", results[0], results[1])
	head, declared := d.declared()
	d.thing = d.thing.with(declared)
	parts := []string{head, d.loop()}
	if d.often(60) {
		parts = append(parts, drawnTurn.ReplaceAllString(d.pick(d.thing.ends), "k"))
	}
	if d.often(25) {
		parts = append(parts, d.loop())
	}
	for range 1 + d.Intn(2) {
		parts = append(parts, strings.ReplaceAll(d.pick(d.thing.uses), "v%2", "1"))
	}
	result := ""
	if d.result != "" {
		result = " " + d.thing.from[d.result]
		parts = append(parts, d.pick(d.thing.backs[d.result]))
	}
	return "func f(" + d.thing.params + ")" + result + " { " + strings.Join(parts, "; ") + " }"
}

func (d *drawing) often(percent int) bool { return d.Intn(100) < percent }

func (d *drawing) of(list ...string) string { return d.pick(list) }

func (d *drawing) pick(list []string) string { return list[d.Intn(len(list))] }

// declared draws the declarations of a function, and returns the names that are there.
func (d *drawing) declared() (string, map[string]bool) {
	names, out := map[string]bool{"v": true, "k": true, "b": true, "xs": true, "ys": true}, []string{}
	add := func(line string) {
		here := declaredIn(line)
		for _, n := range drawnNames.FindAllString(line, -1) {
			if localOf(n, d.thing) && !names[n] && !slices.Contains(here, n) {
				return // it uses a variable that was not drawn
			}
		}
		for _, n := range here {
			names[n] = true
		}
		out = append(out, line)
	}
	for _, line := range d.thing.values {
		if d.often(85) {
			add(line)
		}
	}
	for i := range d.thing.kept {
		if i == 0 || d.often(55) {
			add(d.thing.kept[i])
		}
	}
	if len(out) == 0 {
		add(d.thing.values[0])
	}
	return strings.Join(out, "; "), names
}

// declaredIn returns the variables that a line declares.
func declaredIn(line string) []string {
	names := []string{}
	for _, m := range drawnDecls.FindAllStringSubmatch(line, -1) {
		names = append(names, strings.Split(m[1], ", ")...)
	}
	return names
}

// localOf reports whether a name is one that a declaration of the family gives.
func localOf(name string, t thing) bool {
	return slices.ContainsFunc(slices.Concat(t.values, t.kept), func(line string) bool { return slices.Contains(declaredIn(line), name) })
}

// with returns the family with the statements that name no variable that is not there.
func (t thing) with(names map[string]bool) thing {
	only := func(list []string) []string {
		out := []string{}
		for _, line := range list {
			fits := true
			for _, n := range drawnNames.FindAllString(line, -1) {
				fits = fits && (names[n] || !localOf(n, t))
			}
			if fits {
				out = append(out, line)
			}
		}
		if len(out) == 0 {
			out = append(out, "println(k)")
		}
		return out
	}
	backs := map[string][]string{}
	for k, list := range t.backs {
		backs[k] = only(list)
	}
	return thing{params: t.params, from: t.from, leads: only(t.leads), takes: only(t.takes), ends: only(t.ends), uses: only(t.uses), backs: backs}
}

// loop draws a loop over a function.
func (d *drawing) loop() string {
	body := []string{}
	for range 1 + d.Intn(3) {
		body = append(body, d.statement(0))
	}
	body = d.into(body, d.pick(d.thing.leads))
	body = d.into(body, d.pick(d.thing.takes))
	return "for v := range upTo(3) { if v > 5 { continue }; " + strings.Join(body, "; ") + " }"
}

// into puts a statement somewhere into a list.
func (d *drawing) into(list []string, s string) []string {
	at := d.Intn(len(list) + 1)
	return slices.Insert(list, at, s)
}

func (d *drawing) statement(depth int) string {
	switch n := d.Intn(100); {
	case n < 14:
		return fmt.Sprintf("if v == %s { %s; %s }", d.of("0", "1", "k"), d.simple(), d.leaves())
	case n < 24:
		return fmt.Sprintf("if v == %s { %s } else { %s }", d.of("0", "1", "k"), d.simple(), d.simple())
	case n < 34 && depth == 0:
		return fmt.Sprintf("for j := range upTo(2) { if j > 5 { continue }; %s; %s }", d.statement(1), d.simple())
	case n < 38 && depth == 0:
		return fmt.Sprintf("for j := range 2 { if j > 5 { continue }; %s }", d.statement(1))
	}
	return d.simple()
}

// leaves draws what ends a turn or the loop.
func (d *drawing) leaves() string {
	if d.result != "" && d.often(60) || d.often(20) {
		return d.pick(d.thing.backs[d.result])
	}
	return d.of("break", "continue", "panic(\"p\")")
}

func (d *drawing) simple() string {
	switch n := d.Intn(100); {
	case n < 38:
		return "{ " + d.pick(d.thing.leads) + " }"
	case n < 68:
		return "{ " + d.pick(d.thing.takes) + " }"
	case n < 80:
		return d.pick(d.thing.ends)
	case n < 90:
		return "{ " + d.pick(d.thing.uses) + " }"
	}
	use := d.pick(d.thing.uses)
	if d.often(50) || strings.ContainsAny(use, ";{") {
		return "defer func() { " + use + " }()"
	}
	return "defer " + use
}
