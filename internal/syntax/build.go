package syntax

import (
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// A file is built for some targets only when its name ends in the name of a system or
// of a processor, or when a `//cb:build` line above its `package` clause says so. The
// names are Go's, so that a file of Go keeps its meaning when it is converted.

// buildSystems and buildProcessors name what cb builds for. A name of them is true on
// the targets it describes.
var buildSystems = []string{"linux", "darwin", "wasip1"}
var buildProcessors = []string{"amd64", "arm64", "wasm"}

// otherSystems and otherProcessors are the rest of the systems and processors that Go
// names. cb builds for none of them: each is a name that is known, and false on every
// target.
var otherSystems = []string{
	"aix", "android", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "nacl",
	"netbsd", "openbsd", "plan9", "solaris", "windows", "zos",
}
var otherProcessors = []string{
	"386", "amd64p32", "arm", "armbe", "arm64be", "loong64", "mips", "mipsle", "mips64",
	"mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv",
	"riscv64", "s390", "s390x", "sparc", "sparc64",
}

// buildUnix is true on Linux and on macOS. It is a name of a `//cb:build` line only:
// the name of a file does not end in it.
const buildUnix = "unix"

// buildAliases has what a system or a processor is called elsewhere, with the name it
// has here.
var buildAliases = [][2]string{
	{"macos", "darwin"}, {"osx", "darwin"}, {"mac", "darwin"},
	{"x86_64", "amd64"}, {"x64", "amd64"}, {"x86-64", "amd64"},
	{"aarch64", "arm64"},
	{"wasi", "wasip1"}, {"wasm32", "wasm"},
}

func oneOf(name string, names []string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// BuildSystem reports whether a name is a system: known says that Go names it, and
// built that cb builds for it.
func BuildSystem(name string) (known bool, built bool) {
	built = oneOf(name, buildSystems)
	return built || oneOf(name, otherSystems), built
}

// BuildProcessor reports whether a name is a processor: known says that Go names it,
// and built that cb builds for it.
func BuildProcessor(name string) (known bool, built bool) {
	built = oneOf(name, buildProcessors)
	return built || oneOf(name, otherProcessors), built
}

const (
	buildName uint8 = iota
	buildNot
	buildAnd
	buildOr
)

type buildNode struct {
	kind uint8
	name string
	span source.Span
	a    int32
	b    int32
}

// BuildExpr is the expression of a `//cb:build` line.
type BuildExpr struct {
	nodes []buildNode
	root  int32
}

// Holds reports whether the expression is true on a target, given the names of its
// system and of its processor.
func (e BuildExpr) Holds(system string, processor string) bool {
	return e.holds(e.root, system, processor)
}

func (e BuildExpr) holds(at int32, system string, processor string) bool {
	if at < 0 || int(at) >= len(e.nodes) {
		return false
	}
	n := e.nodes[at]
	switch n.kind {
	case buildNot:
		return !e.holds(n.a, system, processor)
	case buildAnd:
		return e.holds(n.a, system, processor) && e.holds(n.b, system, processor)
	case buildOr:
		return e.holds(n.a, system, processor) || e.holds(n.b, system, processor)
	}
	if n.name == buildUnix {
		return system == "linux" || system == "darwin"
	}
	return n.name == system || n.name == processor
}

const (
	buildPrefix = "//cb:build"
	// goBuildPrefix begins the same line in Go. In comeback it would be a comment, and the file built
	// where its writer said that it must not be.
	goBuildPrefix = "//go:build"
)

// atHead returns where the first thing in a text from an offset on starts that is no
// blank and no line comment, or end when there is none before it: what stands above a
// `//cb:build` line at end is what stands there.
func atHead(text string, from int, end int) int {
	i := from
	for i < end {
		switch {
		case hasPrefix(text[i:], "//"):
			for i < end && text[i] != '\n' {
				i++
			}
		case text[i] == ' ' || text[i] == '\t' || text[i] == '\r' || text[i] == '\n':
			i++
		default:
			return i
		}
	}
	return end
}

// BuildLines returns the `//cb:build` lines at the head of a file, whose text is
// text[from:to]: the ones that only blank lines and line comments stand above. The
// first is the line of the file, and a second one is a mistake. A line of this name
// further down in the file is not returned: it is in the wrong place.
func BuildLines(text string, from int, to int) []source.Span {
	return headLines(text, from, to, buildPrefix, false)
}

// headLines returns the lines at the head of a file that begin with a directive. blocks says
// that block comments may stand above them as well, as they may in Go.
func headLines(text string, from int, to int, directive string, blocks bool) []source.Span {
	lines := []source.Span{}
	i := from
	for i < to {
		j := i
		for j < to && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r') {
			j++
		}
		if j >= to {
			break
		}
		if text[j] == '\n' {
			i = j + 1
			continue
		}
		if blocks && hasPrefix(text[j:to], "/*") {
			// A line that begins behind the comment, on the one where that ends, is no
			// directive.
			for i = j + 2; i < to && !hasPrefix(text[i:to], "*/"); {
				i++
			}
			i += 2
			for i < to && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			for i < to && hasPrefix(text[i:to], "//") {
				for i < to && text[i] != '\n' {
					i++
				}
			}
			continue
		}
		if !hasPrefix(text[j:to], "//") {
			break
		}
		end := j
		for end < to && text[end] != '\n' {
			end++
		}
		stop := end
		for stop > j && (text[stop-1] == ' ' || text[stop-1] == '\t' || text[stop-1] == '\r') {
			stop--
		}
		line := text[j:stop]
		if hasPrefix(line, directive) && (len(line) == len(directive) || line[len(directive)] == ' ' || line[len(directive)] == '\t') {
			lines = append(lines, source.Span{Start: j, End: stop})
		}
		i = end
	}
	return lines
}

// ParseBuildLine reads the expression of a `//cb:build` line, which is text[line.Start:
// line.End]. The second result is empty when the expression can be read and every name
// of it is known.
func ParseBuildLine(text string, line source.Span) (BuildExpr, []diag.Diagnostic) {
	p := buildParser{text: text, line: line, pos: line.Start + len(buildPrefix), end: line.End, nodes: []buildNode{}, diags: []diag.Diagnostic{}}
	p.last = source.Span{Start: line.Start, End: p.pos}
	root := int32(-1)
	if p.peek() == buildEnd {
		p.fail(diag.Diagnostic{
			Code:    diag.BuildLineUnreadable,
			Message: "`//cb:build` does not say what the file is built for",
			Primary: diag.Label{Span: line, Text: "a condition is expected after `//cb:build`"},
			Notes:   []string{buildGrammar},
			Help:    []string{"name the systems and processors the file is for, as in `//cb:build linux && amd64`; without the line, the file is built for every target"},
		})
	} else {
		root = p.or()
	}
	if !p.failed && p.peek() != buildEnd {
		p.trailing()
	}
	expr := BuildExpr{nodes: p.nodes, root: root}
	if p.failed {
		return BuildExpr{nodes: []buildNode{}, root: -1}, p.diags
	}
	for _, n := range p.nodes {
		if n.kind != buildName {
			continue
		}
		system, _ := BuildSystem(n.name)
		processor, _ := BuildProcessor(n.name)
		if system || processor || n.name == buildUnix {
			continue
		}
		p.diags = append(p.diags, unknownBuildName(n.name, n.span))
	}
	return expr, p.diags
}

const buildGrammar = "a `//cb:build` line has the names of systems and processors, with `!` for not, `&&` for and, `||` for or, and parentheses"

const (
	buildEnd uint8 = iota
	buildWord
	buildBang
	buildBoth
	buildEither
	buildOpen
	buildClose
	buildOther
)

type buildParser struct {
	text   string
	line   source.Span
	pos    int
	end    int
	last   source.Span // the token read last, or the directive itself
	nodes  []buildNode
	diags  []diag.Diagnostic
	failed bool
}

func (p *buildParser) fail(d diag.Diagnostic) {
	if !p.failed {
		p.diags = append(p.diags, d)
	}
	p.failed = true
}

func buildLetter(c byte) bool {
	return c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// peek returns the kind of the next token, after the blanks before it.
func (p *buildParser) peek() uint8 {
	kind, _ := p.token()
	return kind
}

// token returns the kind and the span of the next token and leaves it unread.
func (p *buildParser) token() (uint8, source.Span) {
	for p.pos < p.end && (p.text[p.pos] == ' ' || p.text[p.pos] == '\t') {
		p.pos++
	}
	if p.pos >= p.end {
		return buildEnd, source.Span{Start: p.end, End: p.end}
	}
	c := p.text[p.pos]
	two := p.pos+1 < p.end && p.text[p.pos+1] == c
	switch {
	case buildLetter(c):
		stop := p.pos
		for stop < p.end && buildLetter(p.text[stop]) {
			stop++
		}
		return buildWord, source.Span{Start: p.pos, End: stop}
	case c == '!':
		return buildBang, source.Span{Start: p.pos, End: p.pos + 1}
	case c == '&' && two:
		return buildBoth, source.Span{Start: p.pos, End: p.pos + 2}
	case c == '|' && two:
		return buildEither, source.Span{Start: p.pos, End: p.pos + 2}
	case c == '(':
		return buildOpen, source.Span{Start: p.pos, End: p.pos + 1}
	case c == ')':
		return buildClose, source.Span{Start: p.pos, End: p.pos + 1}
	}
	_, size := utf8.DecodeRuneInString(p.text[p.pos:p.end])
	return buildOther, source.Span{Start: p.pos, End: p.pos + size}
}

func (p *buildParser) take() source.Span {
	_, span := p.token()
	p.pos = span.End
	p.last = span
	return span
}

func (p *buildParser) add(n buildNode) int32 {
	p.nodes = append(p.nodes, n)
	return int32(len(p.nodes) - 1)
}

func (p *buildParser) or() int32 {
	left := p.and()
	for !p.failed && p.peek() == buildEither {
		p.take()
		right := p.and()
		left = p.add(buildNode{kind: buildOr, a: left, b: right})
	}
	return left
}

func (p *buildParser) and() int32 {
	left := p.not()
	for !p.failed && p.peek() == buildBoth {
		p.take()
		right := p.not()
		left = p.add(buildNode{kind: buildAnd, a: left, b: right})
	}
	return left
}

func (p *buildParser) not() int32 {
	if p.peek() == buildBang {
		first := p.take()
		if p.peek() == buildBang {
			second := p.take()
			p.fail(diag.Diagnostic{
				Code:    diag.BuildLineUnreadable,
				Message: "`!` is written twice in a `//cb:build` line",
				Primary: diag.Label{Span: source.Span{Start: first.Start, End: second.End}, Text: "the second one undoes the first"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: first.Start, End: second.End}, Replacement: "", Text: "remove both"}},
			})
			return -1
		}
		return p.add(buildNode{kind: buildNot, a: p.not()})
	}
	return p.atom()
}

func (p *buildParser) atom() int32 {
	kind, span := p.token()
	switch kind {
	case buildWord:
		p.take()
		return p.add(buildNode{kind: buildName, name: p.text[span.Start:span.End], span: span})
	case buildOpen:
		p.take()
		inner := p.or()
		if p.failed {
			return -1
		}
		if p.peek() != buildClose {
			if p.peek() != buildEnd {
				p.trailing()
				return -1
			}
			p.fail(diag.Diagnostic{
				Code:    diag.BuildLineUnreadable,
				Message: "a `(` in a `//cb:build` line is never closed",
				Primary: diag.Label{Span: span, Text: "this `(` has no `)`"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: p.end, End: p.end}, Replacement: ")", Text: "close it at the end of the line"}},
			})
			return -1
		}
		p.take()
		return inner
	}
	// No condition stands where one is expected.
	before := "`" + p.text[p.last.Start:p.last.End] + "`"
	d := diag.Diagnostic{
		Code:  diag.BuildLineUnreadable,
		Notes: []string{buildGrammar},
	}
	switch kind {
	case buildEnd:
		d.Message = "a `//cb:build` line ends where a condition is expected"
		d.Primary = diag.Label{Span: p.last, Text: "a name, `!` or `(` is expected after this " + before}
	case buildClose:
		d.Message = "a `)` in a `//cb:build` line stands where a condition is expected"
		d.Primary = diag.Label{Span: span, Text: "a name, `!` or `(` is expected before this"}
	case buildBoth, buildEither:
		d.Message = "`" + p.text[span.Start:span.End] + "` in a `//cb:build` line has no condition on its left"
		d.Primary = diag.Label{Span: span, Text: "a name, `!` or `(` is expected before this"}
	default:
		d = p.unexpected(span, "a name, `!` or `(` is expected here")
	}
	p.fail(d)
	return -1
}

// trailing reports what follows a condition and is no operator.
func (p *buildParser) trailing() {
	kind, span := p.token()
	switch kind {
	case buildClose:
		p.fail(diag.Diagnostic{
			Code:    diag.BuildLineUnreadable,
			Message: "a `)` in a `//cb:build` line closes nothing",
			Primary: diag.Label{Span: span, Text: "no `(` is open here"},
			Fixes:   []diag.Fix{{Span: span, Replacement: "", Text: "remove it"}},
		})
	case buildWord, buildBang, buildOpen:
		p.fail(diag.Diagnostic{
			Code:    diag.BuildLineUnreadable,
			Message: "two conditions of a `//cb:build` line have nothing between them",
			Primary: diag.Label{Span: span, Text: "`&&` or `||` is expected before this"},
			Related: []diag.Label{{Span: p.last, Text: "the condition before it ends here"}},
			Notes:   []string{"a space joins nothing in a `//cb:build` line; in the `// +build` lines of older Go it stood for or"},
			Help:    []string{"write `&&` where both must hold, and `||` where one is enough"},
		})
	default:
		p.fail(p.unexpected(span, "`&&` or `||` is expected here"))
	}
}

// unexpected reports a character that no `//cb:build` line has.
func (p *buildParser) unexpected(span source.Span, expected string) diag.Diagnostic {
	what := p.text[span.Start:span.End]
	d := diag.Diagnostic{
		Code:    diag.BuildLineUnreadable,
		Message: "unexpected `" + what + "` in a `//cb:build` line",
		Primary: diag.Label{Span: span, Text: expected},
		Notes:   []string{buildGrammar},
	}
	switch what {
	case "&", "|":
		d.Primary.Text = "a single `" + what + "` joins nothing in a `//cb:build` line"
		d.Notes = []string{}
		d.Fixes = []diag.Fix{{Span: span, Replacement: what + what, Text: "write `" + what + what + "`"}}
	case ",":
		// The comma of a `// +build` line of older Go, which stood for and.
		wide := span
		for wide.End < p.end && (p.text[wide.End] == ' ' || p.text[wide.End] == '\t') {
			wide.End++
		}
		for wide.Start > p.line.Start && (p.text[wide.Start-1] == ' ' || p.text[wide.Start-1] == '\t') {
			wide.Start--
		}
		d.Primary.Text = "a comma joins nothing in a `//cb:build` line"
		d.Notes = []string{"in the `// +build` lines of older Go a comma stood for and"}
		d.Fixes = []diag.Fix{{Span: wide, Replacement: " && ", Text: "write `&&`"}}
	case "/":
		d.Notes = []string{"a `//cb:build` line holds its conditions and nothing else: a comment about it goes on a line of its own"}
	}
	return d
}

// unknownBuildName reports a name that is no system, no processor and not `unix`.
func unknownBuildName(name string, span source.Span) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.BuildLineName,
		Message: "`" + name + "` in a `//cb:build` line names no system and no processor",
		Primary: diag.Label{Span: span, Text: "not a name that a `//cb:build` line knows"},
		Notes: []string{
			"the names are Go's: the systems `linux`, `darwin` and `wasip1`, the processors `amd64`, `arm64` and `wasm`, and `unix` for Linux and macOS; the other systems and processors that Go names are known too, and false on every target cb builds for",
			"tags of a user's own are not part of this version of comeback: a line can only ask about the target",
		},
	}
	for _, alias := range buildAliases {
		if alias[0] == name {
			d.Primary.Text = "this is called `" + alias[1] + "` in a `//cb:build` line"
			d.Notes = []string{"the names in a `//cb:build` line are those of Go"}
			d.Fixes = []diag.Fix{{Span: span, Replacement: alias[1], Text: "write `" + alias[1] + "`"}}
			return d
		}
	}
	if name == "ignore" {
		d.Help = []string{"to keep a file out of every build, start its name with `_`"}
		return d
	}
	if near, found := nearBuildName(name); found {
		d.Fixes = []diag.Fix{{Span: span, Replacement: near, Text: "write `" + near + "`"}}
	}
	return d
}

// nearBuildName returns the name a misspelt one most likely stands for, when one is at
// most two letters away. A name that cb builds for is preferred to one that is only
// known.
func nearBuildName(name string) (string, bool) {
	best := ""
	least := 3
	lists := [][]string{buildSystems, buildProcessors, {buildUnix}, otherSystems, otherProcessors}
	for _, list := range lists {
		for _, k := range list {
			if d := editDistance(name, k); d < least {
				best, least = k, d
			}
		}
	}
	// A short name is two letters away from too much to be a guess.
	if len(name) < 4 && least > 1 {
		return "", false
	}
	return best, best != ""
}
