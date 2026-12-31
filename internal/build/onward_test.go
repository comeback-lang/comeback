package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// onwardText is a loop whose body leads a borrow of a view to a variable, gives the view in that variable a list, and puts off a
// call that is lent what the borrow leads to.
const onwardText = `
type Twig view struct {
	kids []Twig
	key  []byte
}

func seen(t Twig) { println(len(t.kids)) }

func f(b []byte) {
	none := []Twig{}
	list := []Twig{Twig{kids: none, key: b}}
	one := Twig{kids: none, key: b}
	cur := &one
	for v := range count(2) {
		println(v)
		defer seen(cur)
		one.kids = list
		cur = &one
	}
	println(len(cur.kids))
}
`

// onwardBody returns the program of onwardText, the body of its loop, and the numbers of the parameters that stand for the borrow
// `cur`, which is handed over in a slot without a name, for the variable `one` and for the list.
func onwardBody(t *testing.T) (mir.Program, mir.Func, int, int, int) {
	program := loweredText(t, strings.Replace(ledViewText, "\nfunc main() {}\n", onwardText, 1)+"\nfunc main() {}\n")
	body, _ := ledBody(program)
	if body < 0 {
		t.Fatal("no body of a loop leads a borrow elsewhere")
	}
	f := program.Funcs[body]
	number := func(name string) int {
		for i := range int(f.Captures) {
			if f.Locals[f.Params[i]].Name == name {
				return i
			}
		}
		t.Fatalf("the body has no parameter for `%s`", name)
		return -1
	}
	one := number("one")
	for _, l := range f.Leads {
		if l.Slot != one && program.OfViews(f, l.Slot) {
			return program, f, l.Slot, one, number("list")
		}
	}
	t.Fatal("no borrow of a view is led anywhere")
	return program, f, -1, -1, -1
}

// TestWhatFollowsFromTwoLeads asks what follows where the body of a loop leads a borrow of a view to a variable and gives the
// variable something in turn: the borrow may lead there as well, or the view behind it borrows that, or either may be so.
func TestWhatFollowsFromTwoLeads(t *testing.T) {
	t.Parallel()
	program, f, cur, one, list := onwardBody(t)
	if !program.OfViews(f, cur) || program.OfViews(f, one) {
		t.Fatal("`cur` is to be a borrow of a view, and `one` a view")
	}
	for _, c := range []struct {
		name  string
		lead  mir.Lead
		next  mir.Lead
		wants string
	}{
		{"what a variable borrows, which is given something", mir.Lead{Slot: cur, From: types.Source{At: one}}, mir.Lead{Slot: one, From: types.Source{At: list}}, "place view"},
		{"the variable itself, which is given something", mir.Lead{Slot: cur, From: types.Source{At: one, Self: true}}, mir.Lead{Slot: one, From: types.Source{At: list}}, "view"},
		{"the view there borrows it already", mir.Lead{Slot: cur, From: types.Source{At: one}, Behind: true}, mir.Lead{Slot: one, From: types.Source{At: list}}, "view"},
		{"another borrow, whose view borrows it", mir.Lead{Slot: cur, From: types.Source{At: cur}}, mir.Lead{Slot: cur, From: types.Source{At: list}, Behind: true}, "view"},
		{"another borrow, which is led there", mir.Lead{Slot: cur, From: types.Source{At: cur}}, mir.Lead{Slot: cur, From: types.Source{At: one, Self: true}}, "place"},
		{"a view, of which nothing is told apart", mir.Lead{Slot: one, From: types.Source{At: cur}}, mir.Lead{Slot: cur, From: types.Source{At: list}, Behind: true}, "place"},
	} {
		says := []string{}
		for _, l := range program.Onward(f, c.lead, c.next) {
			if l.Slot != c.lead.Slot || l.From.At != c.next.From.At || l.From.Self != c.next.From.Self {
				t.Errorf("%s: from parameter %d to %d follows, and it goes from %d to %d", c.name, l.From.At, l.Slot, c.next.From.At, c.lead.Slot)
			}
			if l.Behind {
				says = append(says, "view")
			} else {
				says = append(says, "place")
			}
		}
		if got := strings.Join(says, " "); got != c.wants {
			t.Errorf("%s: %q follows, want %q", c.name, got, c.wants)
		}
	}
}

// TestWhatACallPutOffIsLentLater asks what a call is lent that waits since an earlier turn: what the borrow leads to by then, and
// what the view there borrows. The call has no slot of its own, so nothing is told apart there. The checker refuses a call that is
// lent what such a view borrows, so what the body says is written by hand here.
func TestWhatACallPutOffIsLentLater(t *testing.T) {
	t.Parallel()
	_, f, cur, _, list := onwardBody(t)
	if len(f.Lends) == 0 {
		t.Fatal("the body lends nothing to the call that it puts off")
	}
	call := f.Lends[0].Slot
	f.Lends = []mir.Lead{{Slot: call, From: types.Source{At: cur}}}
	f.Leads = []mir.Lead{{Slot: cur, From: types.Source{At: list}}, {Slot: cur, From: types.Source{At: list}, Behind: true}}
	got := f.LendsOnward()
	if len(got) != 2 {
		t.Fatalf("%d things are lent, want what is in the slot and the list, once each", len(got))
	}
	if l := got[1]; l.Behind || l.From.At != list || l.Slot != call {
		t.Errorf("what follows is %+v, want the list, and nothing about a view behind it", l)
	}
}
