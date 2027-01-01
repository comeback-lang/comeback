package types

import (
	"strconv"
	"strings"
)

// This file has what a function type says of results that borrow: the `from` clause of the
// function, which is a part of the type.

// A Clause says what the results of a function borrow from, and how each does.
type Clause struct {
	// Sources are the parameters that are named: every result that borrows may borrow from
	// each of them, but where Source.Only says less. They are in the order of the parameters.
	Sources []Source
	// Lends has, for each result that the function is declared with, how it borrows. The
	// error of a function that can fail is none of them.
	Lends []Lending
}

// A Source is what a `from` clause names: a parameter, or a part of one.
type Source struct {
	// At is the place of the parameter among those of the type, or -1 for the receiver.
	At int
	// Self is set for a clause that names the variable which holds a view, `from &p`: a
	// result may refer to what the view itself holds, and not only to what the view borrows.
	Self bool
	// Path has the fields that lead to the part, as `from p.buf` names them, each by its place
	// in the struct before it. It is empty for the whole parameter.
	Path []int32
	// Only has the results that borrow from it, by their places among those that the function is
	// declared with, for a function whose results have clauses of their own:
	// `([]byte from a, []byte from b)`. It is empty where a clause is about every result.
	Only []int32
}

// About reports whether result i of the function borrows from the source, if it borrows.
func (s Source) About(i int) bool {
	for _, r := range s.Only {
		if int(r) == i {
			return true
		}
	}
	return len(s.Only) == 0
}

// SourcesOf returns the sources that result i of a function borrows from, as a clause that is about
// this result alone names them.
func SourcesOf(list []Source, i int) []Source {
	out := []Source{}
	for _, s := range list {
		if s.About(i) {
			s.Only = []int32{}
			out = append(out, s)
		}
	}
	return out
}

// Lending is how one result of a function with a `from` clause borrows, for a result that
// is no function value. It is found where the function is declared, and is kept for every
// instance of it.
type Lending uint8

const (
	// LendsWhole is set for a result whose type is a type parameter: it stands for the
	// place of the caller whatever the type argument is, so that the `At` of a container
	// of slices gives a slice that can grow. A result that is written `[]T` is a window:
	// it is read, or written through, and never replaced.
	LendsWhole Lending = 1 << iota
	// LendsMaybe is set for a result that is written as an optional: it holds a borrow or
	// nothing. For a type parameter that stands for an optional, the place that holds the
	// optional is lent.
	LendsMaybe
	// LendsPlace is set for a result which is a place, where a function returns several
	// values: there a result whose type is copied, or is a view, is a value of its own. The one
	// result of a function is always a place, but for a view and a function value.
	LendsPlace
	// LendsWrites is set for a method with an `inout` receiver that lends a place of it, which
	// can be written through. Of a parameter the mode in the type says so; of a receiver the
	// type of a method says nothing else, and an interface that lists such a method is not
	// implemented by one that lends the place for reading.
	LendsWrites
)

// From returns the clause of a function whose one result borrows in the way that how says from
// one parameter, or from the receiver where at is -1.
func From(at int, how Lending) Clause {
	return Clause{Sources: []Source{{At: at}}, Lends: []Lending{how}}
}

// key writes a clause as a text that tells it from every other.
func (c Clause) key() string {
	text := "from"
	for _, s := range c.Sources {
		text += " " + strconv.Itoa(s.At)
		if s.Self {
			text += "&"
		}
		for _, field := range s.Path {
			text += "." + strconv.Itoa(int(field))
		}
		for _, r := range s.Only {
			text += "=" + strconv.Itoa(int(r))
		}
	}
	text += " as"
	for _, how := range c.Lends {
		text += " " + strconv.Itoa(int(how))
	}
	return text
}

// before reports whether a source stands before another in a clause.
func (s Source) before(o Source) bool {
	if s.At != o.At {
		return s.At < o.At
	}
	for i := 0; i < len(s.Path) && i < len(o.Path); i++ {
		if s.Path[i] != o.Path[i] {
			return s.Path[i] < o.Path[i]
		}
	}
	return len(s.Path) < len(o.Path) || len(s.Path) == len(o.Path) && !s.Self && o.Self
}

// same reports whether two sources are one part of one parameter.
func (s Source) same(o Source) bool {
	return s.Self == o.Self && !s.before(o) && !o.before(s)
}

// Borrowing returns the type of a function that is declared with `from`: the function type x
// with the clause given. Whoever calls such a function holds values that borrow from an
// argument, so the clause is part of the type: a function with it stands for no function
// without it, a method with it is none that an interface lists without it, and no constraint
// is satisfied by it.
//
// How each result borrows is part of the clause, since a type argument would hide it: see
// Lending. A clause that does not fit the type gives the type as it is.
func (t *Table) Borrowing(x Type, clause Clause) Type {
	n := t.types[x]
	if n.kind != KindFunc || n.clause != 0 || len(clause.Sources) == 0 {
		return x
	}
	// Two clauses that name the same parameters in another order say the same.
	sources := []Source{}
	for _, s := range clause.Sources {
		if s.At < -1 || s.At >= int(n.count) {
			return x
		}
		again := false
		for i, have := range sources {
			if len(s.Only) > 0 && len(have.Only) > 0 && have.same(s) {
				// The clauses of two results name it.
				sources[i].Only, again = withResults(have.Only, s.Only), true
			}
		}
		if again {
			continue
		}
		at := len(sources)
		for at > 0 && s.before(sources[at-1]) {
			at--
		}
		sources = append(sources, s)
		for i := len(sources) - 1; i > at; i-- {
			sources[i] = sources[i-1]
		}
		sources[at] = s
	}
	declared := t.resultsIn(n.results)
	kept := Clause{Sources: sources, Lends: []Lending{}}
	for i, r := range declared {
		how := Lending(0)
		if i < len(clause.Lends) {
			how = clause.Lends[i]
		}
		if len(declared) == 1 {
			how &^= LendsPlace
		}
		kept.Lends = append(kept.Lends, t.lendingAs(r, how, t.writing(x, SourcesOf(sources, i), how)))
	}
	if t.aboutAll(kept, declared) {
		for i := range kept.Sources {
			kept.Sources[i].Only = []int32{}
		}
	}
	key := kept.key() + " " + id(x)
	if known, ok := t.interned[key]; ok {
		return known
	}
	t.clauses = append(t.clauses, kept)
	n.clause, n.owning = int32(len(t.clauses)), x
	return t.add(n, key)
}

// withResults returns the results of two lists, each once and in their order.
func withResults(a []int32, b []int32) []int32 {
	out := []int32{}
	for i, k := 0, 0; i < len(a) || k < len(b); {
		switch {
		case k >= len(b) || i < len(a) && a[i] < b[k]:
			out = append(out, a[i])
			i++
		case i >= len(a) || b[k] < a[i]:
			out = append(out, b[k])
			k++
		default:
			i++
		}
	}
	return out
}

// aboutAll reports whether a clause for each result says what one behind the list does: every
// result that borrows does so from every source.
func (t Table) aboutAll(clause Clause, declared []Type) bool {
	for i, r := range declared {
		if clause.Lends[i] == 0 && !t.HoldsBorrow(r) && len(declared) > 1 {
			continue
		}
		for _, s := range clause.Sources {
			if !s.About(i) {
				return false
			}
		}
	}
	return true
}

// resultsIn returns the results that a function is declared with, for the results of its type:
// those that a result with an error holds, where the function can fail.
func (t Table) resultsIn(results Type) []Type {
	if t.Count(results) == 1 && t.Kind(t.At(results, 0)) == KindResult {
		results = t.Value(t.At(results, 0))
		if t.Kind(results) != KindTuple {
			return []Type{results}
		}
	}
	list := []Type{}
	for i := 0; i < t.Count(results); i++ {
		list = append(list, t.At(results, i))
	}
	return list
}

// DeclaredResults returns the results that the function of a type is declared with, without the error
// of one that can fail.
func (t Table) DeclaredResults(x Type) []Type {
	if x == Invalid || t.types[x].kind != KindFunc {
		return []Type{}
	}
	return t.resultsIn(t.types[x].results)
}

// LendingOf returns how a result of the type x borrows where a function is declared, and
// several says that the function returns more than this one. self is set where the clause names
// a view by the variable that holds it.
func (t Table) LendingOf(x Type, several bool, self bool) Lending {
	how, whole := Lending(0), x
	if u := t.Underlying(x); t.types[x].kind != KindParam && t.types[u].kind == KindOptional {
		how, x = LendsMaybe, t.types[u].elem
	}
	if t.types[x].kind == KindParam {
		how |= LendsWhole
	}
	if !several {
		return how
	}
	// Among several results one that is copied is a value, as is a view. A type parameter
	// stands for a place whatever its type argument is.
	switch {
	case t.HoldsBorrow(whole):
		if !self || t.Under(whole) != KindSlice {
			return 0
		}
	case how&LendsWhole == 0 && t.IsCopy(whole):
		return 0
	}
	return how | LendsPlace
}

// lendingAs returns how with nothing in it that makes no difference for a result of the type
// held. LendsWhole tells the place of a slice from a window, the place of a map from its handle, the place of an optional
// from an optional that holds a borrow, and the place of a function value from one that
// borrows. An instance whose type argument is any other type lends what a function does that
// is written with that type, and the two have one type. So it is for a map that is lent to be written
// through, which writes says: its place is lent in any case (see LendsBits).
func (t Table) lendingAs(held Type, how Lending, writes bool) Lending {
	if how&LendsWhole == 0 {
		return how
	}
	if how&LendsMaybe != 0 && t.Under(held) == KindOptional {
		held = t.Elem(t.Underlying(held))
	}
	if t.Kind(held) == KindParam {
		return how
	}
	switch t.Under(held) {
	case KindSlice, KindOptional, KindFunc:
		return how
	case KindMap:
		if !writes {
			return how
		}
	}
	return how &^ LendsWhole
}

// Clause returns what the `from` clause of a function type says, and false for a type without
// one.
func (t Table) Clause(x Type) (Clause, bool) {
	if x == Invalid || t.types[x].kind != KindFunc || t.types[x].clause == 0 {
		return Clause{Sources: []Source{}, Lends: []Lending{}}, false
	}
	return t.clauses[t.types[x].clause-1], true
}

// Borrows reports whether x is the type of a function whose results may borrow from its
// parameters.
func (t Table) Borrows(x Type) bool {
	return x != Invalid && t.types[x].kind == KindFunc && t.types[x].clause != 0
}

// OwnedForm returns the type of what a method of the signature x makes of a view, where that
// owns its data: the one result of a method that is given nothing and lends nothing.
func (t Table) OwnedForm(x Type) (Type, bool) {
	if x == Invalid || t.Count(x) != 0 || t.Borrows(x) {
		return Invalid, false
	}
	results := t.Results(x)
	if results == Invalid || t.Count(results) != 1 || t.HoldsBorrow(t.At(results, 0)) {
		return Invalid, false
	}
	return t.At(results, 0), true
}

// Sources returns what the clause of a function type names.
func (t Table) Sources(x Type) []Source {
	clause, _ := t.Clause(x)
	return clause.Sources
}

// SourcesAt returns what result i of a function type borrows from.
func (t Table) SourcesAt(x Type, i int) []Source {
	return SourcesOf(t.Sources(x), i)
}

// ClauseOf returns a function type with the clause of its result i alone, as one that speaks of
// every result, where the results have clauses of their own. Any other type is given back.
func (t *Table) ClauseOf(x Type, i int) Type {
	clause, ok := t.Clause(x)
	each := false
	for _, s := range clause.Sources {
		each = each || len(s.Only) > 0
	}
	if !ok || !each {
		return x
	}
	of := Clause{Sources: []Source{}, Lends: clause.Lends}
	for _, s := range clause.Sources {
		if s.About(i) {
			s.Only = []int32{}
			of.Sources = append(of.Sources, s)
		}
	}
	return t.Borrowing(t.types[x].owning, of)
}

// SourceAt returns what the clause of a function type names first, and false for a type without
// a clause.
func (t Table) SourceAt(x Type) (Source, bool) {
	clause, ok := t.Clause(x)
	if !ok {
		return Source{}, false
	}
	return clause.Sources[0], true
}

// OfReceiver reports whether what a method returns borrows from its receiver, and from nothing
// else.
func (t Table) OfReceiver(x Type) bool {
	list := t.Sources(x)
	return len(list) == 1 && list[0].At < 0
}

// SelfNamed reports whether the clause of a function type names a variable that holds a view,
// `from &p`.
func (t Table) SelfNamed(x Type) bool {
	for _, s := range t.Sources(x) {
		if s.Self {
			return true
		}
	}
	return false
}

// Lends returns how result i of a function type borrows (see Clause).
func (t Table) Lends(x Type, i int) Lending {
	clause, ok := t.Clause(x)
	if !ok || i < 0 || i >= len(clause.Lends) {
		return 0
	}
	return clause.Lends[i]
}

// LendsToWrite reports whether what result i of a function type lends can be written through:
// each parameter that its clause names is `inout`, and none of them is a view.
func (t Table) LendsToWrite(x Type, i int) bool {
	return t.writing(x, t.SourcesAt(x, i), t.Lends(x, i))
}

// writing reports what LendsToWrite does for a result that borrows from the sources in list, in the way that how
// says.
func (t Table) writing(x Type, list []Source, how Lending) bool {
	for _, s := range list {
		if s.At < 0 {
			// A receiver stands in no function type.
			if how&LendsWrites == 0 {
				return false
			}
			continue
		}
		if t.ParamMode(x, s.At) != ModeInout || t.HoldsBorrow(t.At(x, s.At)) {
			return false
		}
	}
	return len(list) > 0
}

// SameLending reports whether two function types say the same of what their results borrow.
func (t Table) SameLending(x Type, y Type) bool {
	a, b := t.types[x].clause, t.types[y].clause
	return a == b || a != 0 && b != 0 && t.clauses[a-1].key() == t.clauses[b-1].key()
}

// StandsUnborrowed reports whether a method that the type recv declares with the signature have
// stands for one that an interface lists with asked, where asked says that the result borrows
// from the receiver and have says nothing of it.
//
// That is so for a type that is copied, and for a function value, which is what an iterator is.
// Such a method cannot name its receiver in a clause, since the copy it is called on ends with
// the call, and what it returns refers to nothing there. Who calls through the interface keeps
// the value unchanged for longer than it has to, and frees the function value in both cases. A
// type that is moved writes the clause.
func (t Table) StandsUnborrowed(recv Type, have Type, asked Type) bool {
	if recv == Invalid || !t.IsCopy(recv) || t.Borrows(have) || !t.OfReceiver(asked) || t.SelfNamed(asked) || t.Lends(asked, 0) != 0 {
		return false
	}
	results := t.Results(asked)
	if t.Count(results) != 1 || t.Under(t.At(results, 0)) != KindFunc {
		return false
	}
	plain := t.Owning(asked)
	return have == plain || t.WidensWhole(have, plain)
}

// SameSources reports whether two function types name the same parameters in their clauses, in
// the same way.
func (t Table) SameSources(x Type, y Type) bool {
	return EqualSources(t.Sources(x), t.Sources(y))
}

// EqualSources reports whether two clauses name the same.
func EqualSources(a []Source, b []Source) bool {
	return Clause{Sources: a}.key() == Clause{Sources: b}.key()
}

// PlaceAt reports whether result i of a function type is a place of what the clause names, and
// returns the type of the place: what an optional holds that is lent as one that may be
// missing.
func (t Table) PlaceAt(x Type, i int) (Type, bool) {
	clause, ok := t.Clause(x)
	if !ok {
		return Invalid, false
	}
	declared := t.resultsIn(t.types[x].results)
	if i < 0 || i >= len(declared) || i >= len(clause.Lends) {
		return Invalid, false
	}
	whole, how, self := declared[i], clause.Lends[i], false
	for _, s := range SourcesOf(clause.Sources, i) {
		self = self || s.Self
		if s.At >= 0 && t.ParamMode(x, s.At) == ModeSink {
			return Invalid, false // what is given to the function borrows itself, or is an owner
		}
	}
	held := whole
	if how&LendsMaybe != 0 && t.Under(whole) == KindOptional {
		held = t.Elem(t.Underlying(whole))
	}
	switch {
	case len(declared) > 1 && how&LendsPlace == 0:
		return Invalid, false
	case t.HoldsBorrow(whole):
		// A view is a value, and a slice of views too, but for a window of what the
		// parameter holds.
		if !self || t.Under(held) != KindSlice {
			return Invalid, false
		}
	case how&(LendsWhole|LendsMaybe|LendsWrites) == 0 && t.Under(whole) == KindFunc:
		return Invalid, false // a function value that borrows
	}
	return held, true
}

// LentResults returns the results of a function type as the passes after the checker have
// them: where a result is a place of what the clause names, the borrow of it, alone, in the
// optional or in the result that is declared. Every other result is the one that is written.
func (t *Table) LentResults(x Type) Type {
	n := t.types[x]
	if n.kind != KindFunc || n.clause == 0 {
		return n.results
	}
	some := false
	list := []Type{}
	for i, r := range t.resultsIn(n.results) {
		held, ok := t.PlaceAt(x, i)
		if !ok {
			list = append(list, r)
			continue
		}
		some = true
		how := t.Lends(x, i)
		lent := t.Borrow(held, t.LendsToWrite(x, i), t.LendsBits(held, how, t.LendsToWrite(x, i)))
		if how&LendsMaybe != 0 && t.Under(r) == KindOptional {
			lent = t.Optional(lent)
		}
		list = append(list, lent)
	}
	if !some {
		return n.results
	}
	if whole := t.At(n.results, 0); t.Kind(whole) == KindResult {
		value := list[0]
		if t.Kind(t.Value(whole)) == KindTuple {
			value = t.Tuple(list)
		}
		return t.Tuple([]Type{t.Result(value, t.Err(whole))})
	}
	return t.Tuple(list)
}

// LendsBits reports whether a function that lends a place of the type held lends a window of
// a slice, or the handle of a map that is only read, and not the place where that is. A map that is
// written through may get another table, which its handle has to say.
func (t Table) LendsBits(held Type, how Lending, writes bool) bool {
	return how&LendsWhole == 0 && (t.Under(held) == KindSlice || t.Under(held) == KindMap && !writes)
}

// LentWhole reports whether a parameter that a `from` clause names is lent where it is,
// by its address, though a value of its type is passed on its own everywhere else: the
// result of the function may be a part of it. param is its type, self says that the clause
// names the variable, result is what the function is declared to return, without the error, and
// how what its type says of the result.
//
// A slice and a map are lent as they are everywhere else, by their bits, since the elements are where they
// are, but for a function that may return the place of the slice or the map itself. A view is copied:
// what is returned is a part of what it borrows, and only `from &p` says that it may be a part
// of the view.
func (t Table) LentWhole(param Type, self bool, result Type, how Lending) bool {
	held := result
	if how&LendsMaybe != 0 && t.Under(held) == KindOptional {
		held = t.Elem(t.Underlying(held))
	}
	viewed := t.HoldsBorrow(result)
	switch {
	case !viewed && how&^LendsPlace == 0 && t.Under(result) == KindFunc:
		// A function value that borrows: it holds the address of what it was lent, by itself
		// or in a view that it captured, or the bits of a slice, of a map or of another function
		// value. Of a view that it was given it holds a copy, but where the clause names
		// the view.
		if t.HoldsBorrow(param) {
			return self && t.Under(param) != KindSlice
		}
		return t.Under(param) != KindSlice && t.Under(param) != KindMap && t.Under(param) != KindFunc
	case t.HoldsBorrow(param) && !self:
		return false
	case t.Under(param) != KindSlice && t.Under(param) != KindMap:
		return true
	case viewed:
		return t.refersTo(result, t.Under(param), Invalid, map[Type]bool{})
	}
	same := held == param
	if t.Under(param) == KindMap {
		// A conversion leaves a map where it is: `func as[M ~map[string]int](m map[string]int) M from m`.
		same = same || t.Underlying(held) == t.Underlying(param) || t.Kind(t.Underlying(held)) == KindParam
	}
	return same && !t.LendsBits(held, how, false)
}

// ParamLentWhole reports what LentWhole does for parameter i of a function type.
func (t Table) ParamLentWhole(x Type, i int) bool {
	clause, ok := t.Clause(x)
	if !ok || i < 0 || t.ParamMode(x, i) != ModeDefault {
		return false
	}
	declared := t.resultsIn(t.types[x].results)
	for k, result := range declared {
		named, self := false, false
		for _, s := range SourcesOf(clause.Sources, k) {
			if s.At == i {
				named, self = true, self || s.Self
			}
		}
		if !named {
			continue
		}
		how := t.Lends(x, k)
		// The passes after the checker have a borrow in place of what is lent (see
		// LentResults).
		lent := false
		if t.Kind(result) == KindOptional && t.Kind(t.Elem(result)) == KindBorrow {
			result, how = t.Elem(result), how&^LendsMaybe
		}
		if t.Kind(result) == KindBorrow {
			result, lent = t.Elem(result), true
		}
		if len(declared) > 1 && !lent && how&LendsPlace == 0 && !t.HoldsBorrow(result) {
			continue // a value of its own
		}
		if t.LentWhole(t.At(x, i), self, result, how) {
			return true
		}
	}
	return false
}

// clauseText returns the `from` clause of a function type as a program writes it, or nothing
// where the type has none, or where it needs none: a result is a view, and a view can refer
// to one parameter alone. With listed set the type is that of a method which an interface
// lists: a view could refer to the value that it is called on, too.
// The value that a method is called on has the name on, and recv is the type that declares the
// method, or Invalid: the clause of a declaration may name a field of it, and that of an
// interface names the receiver whole.
func (t Table) clauseOn(x Type, listed bool, on string, recv Type) string {
	clause, ok := t.Clause(x)
	if !ok {
		return ""
	}
	n := t.types[x]
	could := 0
	for i := 0; i < int(n.count); i++ {
		p := t.elems[int(n.first)+i]
		mode := t.ParamMode(x, i)
		if t.HoldsBorrow(p) || !t.IsCopy(p) && mode != ModeSink && t.Under(p) != KindFunc {
			could++
		}
	}
	plain, views := true, false
	for _, s := range clause.Sources {
		if s.At < 0 && !listed {
			could++
		}
		plain = plain && !s.Self && len(s.Path) == 0
	}
	if listed {
		could++
	}
	for i, r := range t.resultsIn(n.results) {
		views = views || t.HoldsBorrow(r)
		if _, place := t.PlaceAt(x, i); place {
			plain = false
		}
	}
	if could == 1 && plain && views {
		return ""
	}
	return t.sourcesText(x, -1, on, recv)
}

// sourcesText writes the clause of result i of a function type, or the one of all its results
// where i is negative. It is empty for a result that borrows nothing.
func (t Table) sourcesText(x Type, i int, on string, recv Type) string {
	names := []string{}
	for k, s := range t.Sources(x) {
		if i >= 0 && !s.About(i) {
			continue
		}
		if name := t.sourceName(x, k, on, recv); len(names) == 0 || names[len(names)-1] != name {
			names = append(names, name)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return " from " + names[0]
	}
	return " from (" + strings.Join(names, ", ") + ")"
}

// ClauseEach reports whether the text of a function type has a clause for each result, since one
// behind the list would say something else: two results borrow from different parameters, or one
// is the caller's own that would be a place behind such a clause.
func (t Table) ClauseEach(x Type) bool {
	clause, _ := t.Clause(x)
	for _, s := range clause.Sources {
		if len(s.Only) > 0 {
			return true
		}
	}
	declared := t.DeclaredResults(x)
	for i, r := range declared {
		if len(declared) > 1 && len(clause.Sources) > 0 && clause.Lends[i] == 0 && !t.HoldsBorrow(r) && !t.IsCopy(r) {
			return true
		}
	}
	return false
}

// sourceName returns what the text of a function type writes for source i of its clause: `p`
// for the first parameter that is named, `q` for the next. The receiver of a method has the name
// on and the type recv, which is Invalid where a field of it is not to be named.
func (t Table) sourceName(x Type, i int, on string, recv Type) string {
	sources := t.Sources(x)
	s := sources[i]
	text, at := on, recv
	if s.At >= 0 {
		text, at = t.namedParam(x, s.At), t.At(x, s.At)
	}
	if s.Self {
		text = "&" + text
	}
	if at == Invalid {
		return text
	}
	return text + t.PathText(at, s.Path)
}

// PathText returns what follows the name of a value of the type x where a program names the
// part of it that a path of fields leads to: `.buf`, or nothing for an empty path. An embedded
// field on the way is left out where the field behind it is found without it.
func (t Table) PathText(x Type, path []int32) string {
	text := ""
	for i := 0; i < len(path); i++ {
		if x == Invalid || t.Under(x) != KindStruct || int(path[i]) >= t.NumFields(x) {
			return text + ".?"
		}
		at, end := x, i
		for t.Field(at, int(path[end])).Embedded && end+1 < len(path) {
			at = t.Field(at, int(path[end])).Type
			end++
		}
		f := t.Field(at, int(path[end]))
		if sel := t.Lookup(x, f.Name); end > i && (sel.Kind != FieldSel || len(sel.Path) != end-i+1) {
			// The name alone leads to another field, or to none.
			end = i
			f = t.Field(x, int(path[i]))
		}
		text, x, i = text+"."+f.Name, f.Type, end
	}
	return text
}

// namedParam returns the name that the text of a function type gives parameter i, which its
// clause names, or an empty text for one that the clause does not name.
func (t Table) namedParam(x Type, i int) string {
	count, last := 0, -1
	for _, s := range t.Sources(x) {
		if s.At < 0 || s.At == last {
			continue
		}
		if s.At == i {
			if count < 11 {
				return string(rune('p' + count))
			}
			return "p" + strconv.Itoa(count+1)
		}
		count, last = count+1, s.At
	}
	return ""
}
