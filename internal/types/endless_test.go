package types

import (
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

// form is a type as a declaration writes it: a type parameter by its number, or the name
// of a type with its type arguments. `*` is a pointer, and `int` stands for itself.
type form struct {
	param int // plus one
	name  string
	args  []form
}

func parameter(i int) form                { return form{param: i + 1} }
func made(name string, args ...form) form { return form{name: name, args: args} }

// declaration is a type with type parameters: a struct of pointers to what it holds, or,
// with over set, a type that is declared over the first of these.
type declaration struct {
	name  string
	count int
	holds []form
	over  bool
}

// declare puts declarations into a table in the order given.
func declare(decls []declaration, order []int) (*constraints, map[string]Type) {
	c := newConstraints()
	T := &c.T
	named, params := map[string]Type{}, map[string][]Type{}
	for _, i := range order {
		list := []Type{}
		for k := 0; k < decls[i].count; k++ {
			list = append(list, c.param(string(rune('A'+k)), T.Interface([]IMethod{}, []Type{})))
		}
		name := decls[i].name
		named[name], params[name] = T.NewNamed(name, 0), list
		T.SetTypeParams(named[name], list)
	}
	for _, i := range order {
		var build func(f form) Type
		build = func(f form) Type {
			args := []Type{}
			for _, a := range f.args {
				args = append(args, build(a))
			}
			switch {
			case f.param > 0:
				return params[decls[i].name][f.param-1]
			case f.name == "int":
				return Int
			case f.name == "*":
				return T.Pointer(args[0])
			}
			return T.Instance(named[f.name], args)
		}
		if decls[i].over {
			T.SetUnderlying(named[decls[i].name], build(decls[i].holds[0]))
			continue
		}
		fields := []Field{}
		for k, f := range decls[i].holds {
			fields = append(fields, Field{Name: string(rune('a' + k)), Type: T.Pointer(build(f))})
		}
		T.SetUnderlying(named[decls[i].name], T.Struct(fields))
	}
	return &c, named
}

// rounds returns the circles that a table refuses declarations for, each as the names on
// the way round, with `+` before one that is given something larger.
func rounds(T *Table) []string {
	list := []string{}
	for _, circle := range T.Endless() {
		way := T.Name(circle[0].In)
		for _, s := range circle {
			way += " "
			if s.Grows {
				way += "+"
			}
			way += T.Name(T.Origin(s.By))
		}
		list = append(list, way)
	}
	return list
}

func inOrders(count int, visit func(order []int)) {
	var place func(order []int)
	place = func(order []int) {
		if len(order) == count {
			visit(order)
			return
		}
		for i := 0; i < count; i++ {
			met := false
			for _, k := range order {
				met = met || k == i
			}
			if !met {
				next := append([]int{}, order...)
				place(append(next, i))
			}
		}
	}
	place([]int{})
}

// TestEndless covers which declarations are refused for instances without end, and the way
// round that is told, in every order of the declarations.
func TestEndless(t *testing.T) {
	a, b, c := parameter(0), parameter(1), parameter(2)
	pair := declaration{name: "Pair", count: 2, holds: []form{a, b}}
	for _, s := range []struct {
		name  string
		decls []declaration
		want  string
	}{
		{"itself as it is", []declaration{{name: "L", count: 1, holds: []form{made("L", a)}}}, ""},
		{"itself with more", []declaration{{name: "L", count: 1, holds: []form{made("L", made("*", a))}}}, "L +L"},
		{"itself with a constant", []declaration{{name: "L", count: 1, holds: []form{made("L", made("*", made("int")))}}}, ""},
		{"itself inside another", []declaration{{name: "L", count: 1, holds: []form{made("B", made("L", a))}}, {name: "B", count: 1, holds: []form{a}}}, ""},
		{"itself inside itself", []declaration{{name: "L", count: 1, holds: []form{made("L", made("L", a))}}}, "L +L"},
		{"places that change", []declaration{{name: "P", count: 3, holds: []form{made("P", b, c, a)}}}, ""},
		{"places that change, and one that grows", []declaration{{name: "P", count: 3, holds: []form{made("P", b, c, made("*", a))}}}, "P +P P P"},
		{"growth that is handed on and dropped", []declaration{{name: "P", count: 3, holds: []form{made("P", made("*", b), made("*", c), made("int"))}}}, ""},
		{"two that hand on what grew", []declaration{{name: "A", count: 1, holds: []form{made("B", a)}}, {name: "B", count: 1, holds: []form{made("A", made("*", a))}}}, "B +A B"},
		{"two type parameters of two types", []declaration{pair, {name: "A", count: 3, holds: []form{made("B", b, made("Pair", made("*", a), c))}}, {name: "B", count: 2, holds: []form{made("A", a, made("*", b), a)}}}, "A +B +A B A"},
		{"two circles that meet", []declaration{{name: "A", count: 1, holds: []form{made("B", made("*", a))}}, {name: "B", count: 1, holds: []form{made("A", a), made("C", a)}}, {name: "C", count: 1, holds: []form{made("B", made("*", a))}}}, "A +B A; C +B C"},
		{"a circle beside one of its own", []declaration{{name: "L", count: 2, holds: []form{made("P", b), made("L", b, made("*", a))}}, {name: "P", count: 1, holds: []form{made("L", a, made("*", a))}}}, "L +L L; P +L P"},
		{"one circle that grows twice", []declaration{{name: "A", count: 1, holds: []form{made("B", made("*", a))}}, {name: "B", count: 1, holds: []form{made("A", made("*", a))}}}, "A +B +A"},
		{"growth on the way to a circle", []declaration{{name: "A", count: 1, holds: []form{made("L", made("*", a))}}, {name: "L", count: 1, holds: []form{made("L", a)}}}, ""},
		{"a type over one that grows", []declaration{{name: "A", count: 1, holds: []form{made("B", a)}, over: true}, {name: "B", count: 1, holds: []form{made("A", made("*", a))}}}, "B +A B"},
		{"a type over one with more", []declaration{{name: "A", count: 1, holds: []form{made("B", made("*", a))}, over: true}, {name: "B", count: 1, holds: []form{made("A", a)}}}, "A +B A"},
		{"the shortest way", []declaration{{name: "A", count: 1, holds: []form{made("B", made("*", a)), made("C", made("*", a))}}, {name: "B", count: 1, holds: []form{made("C", a)}}, {name: "C", count: 1, holds: []form{made("A", a)}}}, "A +C A"},
	} {
		inOrders(len(s.decls), func(order []int) {
			c, _ := declare(s.decls, order)
			if got := strings.Join(rounds(&c.T), "; "); got != s.want {
				t.Errorf("%s, in the order %v: the circles are %q, want %q", s.name, order, got, s.want)
			}
			for i := 0; i < c.T.NumInstances(); i++ {
				if x := c.T.InstanceAt(i); !c.T.Expanded(x) {
					t.Errorf("%s: `%s` waits for ever", s.name, c.T.String(x))
				}
			}
		})
	}
}

// shapes holds types of its own, apart from the table: each is a number, found again by
// its name and the numbers of its type arguments. A type that holds another one twice, and
// that one a third twice, is as small here as any other, where its text would double at
// every step.
type shapes struct {
	found map[string]int
	deep  []int
}

func (s *shapes) shape(name string, args []int) int {
	key, deep := name, 0
	for _, a := range args {
		key += "," + strconv.Itoa(a)
		deep = max(deep, s.deep[a])
	}
	if x, met := s.found[key]; met {
		return x
	}
	s.deep = append(s.deep, deep+1)
	s.found[key] = len(s.deep) - 1
	return len(s.deep) - 1
}

// endlessDepth is how deep a type argument is that no steps lead to but those of a circle: more
// than every declaration of a program made here can add to one together.
const endlessDepth = 60

// ends makes the instances that a declaration leads to one by one, each followed to its
// end before the next, and reports whether there is an end to them; known is unset where
// there are too many to tell.
func ends(decls []declaration, start int) (end bool, known bool) {
	s := shapes{found: map[string]int{}}
	byName := map[string]int{}
	for i, d := range decls {
		byName[d.name] = i
	}
	own := []int{}
	for k := 0; k < decls[start].count; k++ {
		own = append(own, s.shape("$"+strconv.Itoa(k), []int{}))
	}
	seen := map[int]bool{}
	end, known = true, true
	var follow func(of int, given []int)
	var ask func(f form, given []int) int
	ask = func(f form, given []int) int {
		if f.param > 0 {
			return given[f.param-1]
		}
		args := []int{}
		for _, a := range f.args {
			args = append(args, ask(a, given))
		}
		x := s.shape(f.name, args)
		i, is := byName[f.name]
		if !is || seen[x] {
			return x
		}
		seen[x] = true
		switch {
		case s.deep[x] > endlessDepth:
			end = false
		case len(seen) > 2000:
			known = false
		default:
			follow(i, args)
		}
		return x
	}
	follow = func(of int, given []int) {
		for _, f := range decls[of].holds {
			if end && known {
				ask(f, given)
			}
		}
	}
	follow(start, own)
	return end, known || !end
}

// TestEndlessAgainstInstances compares the answer that the declarations give with what
// making the instances one by one does, for declarations made at random: one is refused
// exactly when the instances of some declaration have no end. The answer is the same in
// every order, and so are the instances that are left when it was given.
func TestEndlessAgainstInstances(t *testing.T) {
	r := rand.New(rand.NewSource(4242))
	refused, sound, unknown := 0, 0, 0
	for round := 0; round < 200; round++ {
		decls := []declaration{}
		count := 1 + r.Intn(3)
		for i := 0; i < count; i++ {
			decls = append(decls, declaration{name: string(rune('P' + i)), count: 1 + r.Intn(3)})
		}
		var write func(own int, depth int) form
		write = func(own int, depth int) form {
			switch n := r.Intn(12); {
			case n < 6 || depth > 1:
				return parameter(r.Intn(own))
			case n < 8:
				return made("int")
			case n < 10:
				return made("*", write(own, depth+1))
			}
			d := decls[r.Intn(count)]
			args := []form{}
			for k := 0; k < d.count; k++ {
				args = append(args, write(own, depth+1))
			}
			return made(d.name, args...)
		}
		for i := range decls {
			for n := r.Intn(3); n >= 0; n-- {
				d := decls[r.Intn(count)]
				args := []form{}
				for k := 0; k < d.count; k++ {
					args = append(args, write(decls[i].count, 0))
				}
				decls[i].holds = append(decls[i].holds, made(d.name, args...))
			}
		}
		// One declaration without an end settles the answer, whatever the others do.
		all, sure := true, true
		for i := range decls {
			end, known := ends(decls, i)
			all, sure = all && (end || !known), sure && known
		}
		if all && !sure {
			unknown++
			continue
		}
		first, instances := "", 0
		for turn := 0; turn < 4; turn++ {
			c, _ := declare(decls, r.Perm(count))
			made := c.T.NumInstances()
			got := strings.Join(rounds(&c.T), "; ")
			if turn == 0 {
				first = got
			}
			if got != first {
				t.Fatalf("%+v: the circles are %q in one order and %q in another", decls, first, got)
			}
			if (got == "") != all {
				t.Fatalf("%+v: the circles are %q, and that the instances have an end is %v", decls, got, all)
			}
			if got == "" {
				if c.T.Deep() != Invalid {
					// How many are made before a limit is met is no matter of the graph.
					continue
				}
				if instances > 0 && c.T.NumInstances() != instances {
					t.Fatalf("%+v: %d instances in one order and %d in another", decls, instances, c.T.NumInstances())
				}
				instances = c.T.NumInstances()
			}
			if made > 25000 {
				t.Fatalf("%+v: %d instances are made before the answer is known", decls, made)
			}
		}
		if first == "" {
			sound++
		} else {
			refused++
		}
	}
	if refused < 30 || sound < 30 {
		t.Errorf("%d programs were refused, %d were not and %d were not decided: too few of one kind to tell anything", refused, sound, unknown)
	}
}
