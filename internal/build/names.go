package build

import (
	"strconv"
	"strings"
)

// This file reads which names an object file has for the linker, and which it asks of others. clang calls
// functions that its IR does not name: `puts` for a `printf`, `wcslen` for a loop, `rint` where the
// processor has no instruction for it. Only the finished object says all of them. The three formats of
// the systems that comeback has are read as far as the names go: ELF, Mach-O and WebAssembly.

// names is what an object file defines and what it asks for. A text that is no object has none.
type names struct {
	defines []defined
	asks    []string
	may     []string // what it asks for if it is there: no linker looks into an archive for one of these
}

// defined is a name that an object file defines, and weak says that another definition goes before it.
type defined struct {
	name string
	weak bool
}

// namesOf reads an object file.
func namesOf(object string) names {
	b := bin{text: object}
	switch {
	case strings.HasPrefix(object, "\x7fELF\x02\x01"):
		return b.elf()
	case strings.HasPrefix(object, "\xcf\xfa\xed\xfe"):
		return b.machO()
	case strings.HasPrefix(object, "\x00asm"):
		return b.module()
	}
	return names{defines: []defined{}, asks: []string{}, may: []string{}}
}

// bin reads numbers and names out of a file. What lies behind the end of the file reads as zero.
type bin struct {
	text string
	at   int // where the next number of a WebAssembly module starts
}

// number returns the number that lies at a place, its lowest byte first.
func (b bin) number(at int, bytes int) int {
	n := 0
	for i := bytes - 1; i >= 0; i-- {
		if at < 0 || at+i >= len(b.text) {
			return 0
		}
		n = n<<8 | int(b.text[at+i])
	}
	return bounded(n)
}

// bounded keeps a number of a file so small that two of them can be added.
func bounded(n int) int {
	const most = 1 << 40
	if n < 0 || n > most {
		return most
	}
	return n
}

// name returns the text at a place, up to the zero that ends it.
func (b bin) name(at int) string {
	if at < 0 || at >= len(b.text) {
		return ""
	}
	end := strings.IndexByte(b.text[at:], 0)
	if end < 0 {
		return ""
	}
	return b.text[at : at+end]
}

// elf reads the table of names of an object file for Linux.
func (b bin) elf() names {
	const section, symbol, isTable = 64, 24, 2
	out := names{defines: []defined{}, asks: []string{}, may: []string{}}
	sections := b.number(0x28, 8)
	count := b.number(0x3c, 2)
	if count == 0 {
		// There are too many for the two bytes, and the first section says how many.
		count = b.number(sections+0x20, 8)
	}
	for i := 0; i < count && sections+(i+1)*section <= len(b.text); i++ {
		head := sections + i*section
		if b.number(head+4, 4) != isTable {
			continue
		}
		start, size := b.number(head+0x18, 8), b.number(head+0x20, 8)
		texts := b.number(sections+b.number(head+0x28, 4)*section+0x18, 8)
		for at := start; at+symbol <= start+size && at+symbol <= len(b.text); at += symbol {
			// Behind an `@` stands the version of a name, `write@@V2`, and it is a `write` for whoever asks for
			// that.
			name, _, _ := strings.Cut(b.name(texts+b.number(at, 4)), "@")
			binding := b.number(at+4, 1) >> 4 // 0 for a name of the file alone, 2 for a weak one
			switch {
			case binding == 0 || name == "":
			case b.number(at+6, 2) == 0 && binding == 2:
				out.may = append(out.may, name)
			case b.number(at+6, 2) == 0:
				out.asks = append(out.asks, name)
			default:
				out.defines = append(out.defines, defined{name: name, weak: binding == 2})
			}
		}
	}
	return out
}

// machO reads the table of names of an object file for macOS, where a `_` stands before every name of C.
func (b bin) machO() names {
	const symbol, isTable = 16, 2
	out := names{defines: []defined{}, asks: []string{}, may: []string{}}
	at := 32
	for left := b.number(16, 4); left > 0 && at < len(b.text); left-- {
		if b.number(at, 4) == isTable {
			start, count, texts := b.number(at+8, 4), b.number(at+12, 4), b.number(at+16, 4)
			for i := 0; i < count && start+(i+1)*symbol <= len(b.text); i++ {
				entry := start + i*symbol
				name := strings.TrimPrefix(b.name(texts+b.number(entry, 4)), "_")
				kind := b.number(entry+4, 1)
				outside, section := kind&1 != 0 && kind&0xe0 == 0, kind&0x0e
				switch {
				case !outside || name == "":
				case section == 0 && b.number(entry+8, 8) == 0 && b.number(entry+6, 2)&0x40 != 0:
					out.may = append(out.may, name)
				case section == 0 && b.number(entry+8, 8) == 0:
					out.asks = append(out.asks, name)
				default:
					out.defines = append(out.defines, defined{name: name, weak: b.number(entry+6, 2)&0x80 != 0})
				}
			}
		}
		at += max(b.number(at+4, 4), 8)
	}
	return out
}

// leb reads the next number of a module, which has seven bits in each byte, the lowest first.
func (b *bin) leb() int {
	n := 0
	for shift := 0; b.at < len(b.text) && shift < 63; shift += 7 {
		part := b.text[b.at]
		b.at++
		n |= int(part&0x7f) << shift
		if part < 0x80 {
			break
		}
	}
	return bounded(n)
}

// word reads the next name of a module, which stands behind its length.
func (b *bin) word() string {
	length := b.leb()
	start := b.at
	b.at += min(length, len(b.text)-b.at)
	return b.text[start:b.at]
}

// module reads the names of an object file for WebAssembly. A list of its own, in the part that is called
// `linking`, has them all, and one that is only asked for may be named by its import alone.
func (b bin) module() names {
	const isOwn, isImport, isList = 0, 2, 8
	out := names{defines: []defined{}, asks: []string{}, may: []string{}}
	functions, globals, tables, tags := []string{}, []string{}, []string{}, []string{}
	b.at = 8
	for b.at < len(b.text) {
		kind := b.leb()
		end := b.leb()
		end += b.at
		if end > len(b.text) {
			break
		}
		if kind == isImport {
			for count := b.leb(); count > 0 && b.at < end; count-- {
				b.word()
				name := b.word()
				switch what := b.leb(); what {
				case 0:
					b.leb()
					functions = append(functions, name)
				case 1, 2:
					if what == 1 {
						b.leb()
						tables = append(tables, name)
					}
					limits := b.leb()
					b.leb()
					if limits&1 != 0 {
						b.leb()
					}
				case 3:
					b.leb()
					b.leb()
					globals = append(globals, name)
				default:
					b.leb()
					b.leb()
					tags = append(tags, name)
				}
			}
		}
		if kind == isOwn && b.word() == "linking" {
			b.leb()
			for b.at < end {
				part := b.leb()
				size := b.leb()
				size += b.at
				if part == isList {
					for count := b.leb(); count > 0 && b.at < size; count-- {
						b.symbol(&out, functions, globals, tables, tags)
					}
				}
				b.at = min(size, end)
			}
		}
		b.at = end
	}
	return out
}

// symbol reads one name of the list of a module, with the names of what the module imports.
func (b *bin) symbol(out *names, functions []string, globals []string, tables []string, tags []string) {
	const isWeak, isLocal, isAsked, isNamed = 1, 2, 0x10, 0x40
	kind := b.leb()
	flags := b.leb()
	name := ""
	switch kind {
	case 1:
		// Data, which no import names.
		name = b.word()
		if flags&isAsked == 0 {
			b.leb()
			b.leb()
			b.leb()
		}
	case 3:
		b.leb()
		return
	default:
		index := b.leb()
		imports := functions
		switch kind {
		case 2:
			imports = globals
		case 4:
			imports = tags
		case 5:
			imports = tables
		}
		if flags&isAsked == 0 || flags&isNamed != 0 {
			name = b.word()
		} else if index < len(imports) {
			name = imports[index]
		}
	}
	switch {
	case flags&isLocal != 0 || name == "":
	case flags&isAsked != 0 && flags&isWeak != 0:
		out.may = append(out.may, name)
	case flags&isAsked != 0:
		out.asks = append(out.asks, name)
	default:
		out.defines = append(out.defines, defined{name: name, weak: flags&isWeak != 0})
	}
}

// membersOf returns the object files in an archive, as `ar` writes it: each behind a head of 60 bytes that
// says how long it is. The list of names at the start and that of long file names are no objects.
func membersOf(archive string) []string {
	const start, head = "!<arch>\n", 60
	members := []string{}
	if !strings.HasPrefix(archive, start) {
		return members
	}
	for at := len(start); at+head <= len(archive); {
		size, err := strconv.Atoi(strings.TrimSpace(archive[at+48 : at+58]))
		if err != nil || size < 0 || size > len(archive)-at-head {
			break
		}
		if archive[at] != '/' || archive[at+1] >= '0' && archive[at+1] <= '9' {
			members = append(members, archive[at+head:at+head+size])
		}
		at += head + size + size%2
	}
	return members
}

// reached is a name that a part of the C library has or asks for, where a program takes that part.
type reached struct {
	by   string // the name for which the program takes the part, or nothing where it may take none
	asks bool   // the part asks for it, and does not only have it
}

// reachedFrom returns the names that the parts of an archive define or ask for, where they come into a
// program that asks for the names given: the linker takes the part that defines a name, and then the parts
// that define what that one asks for. own has the names that the program defines itself, for which no part
// is taken.
func reachedFrom(archive string, asked []string, own map[string]bool) map[string]reached {
	parts := []names{}
	holds := map[string]int{}
	for i, member := range membersOf(archive) {
		n := namesOf(member)
		parts = append(parts, n)
		for _, d := range n.defines {
			if _, known := holds[d.name]; !known {
				holds[d.name] = i
			}
		}
	}
	found := map[string]reached{}
	taken := make([]bool, len(parts))
	next := []string{}
	next = append(next, asked...)
	for i := 0; i < len(next); i++ {
		part, known := holds[next[i]]
		if !known || taken[part] || own[next[i]] {
			continue
		}
		taken[part] = true
		for _, name := range parts[part].asks {
			if !found[name].asks {
				found[name] = reached{by: next[i], asks: true}
			}
			next = append(next, name)
		}
		for _, name := range parts[part].may {
			// It takes this one where the program has it.
			if !found[name].asks {
				found[name] = reached{by: next[i], asks: true}
			}
		}
		for _, d := range parts[part].defines {
			if _, known := found[d.name]; known || d.weak && !strings.HasPrefix(d.name, "_") {
				// The C library has such a second name for the program alone, and calls the first.
				continue
			}
			found[d.name] = reached{by: next[i]}
		}
	}
	return found
}
