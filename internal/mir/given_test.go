package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestPlacesThatWereGivenUp checks what counts as said by the body of a loop of a place that the pass did not follow to its end.
// Of such a place only the first steps are known, so it counts where it may lie in what the body names, and nowhere else. A part
// that a call lent is not of that kind: it is known where that starts.
func TestPlacesThatWereGivenUp(t *testing.T) {
	const cur, x, other = 0, 1, 2 // the slot, a view that it may lead to, and one that nothing is said of
	table := types.New()
	bytes := table.Slice(types.Uint8)
	view := table.ViewStruct([]types.Field{{Name: "low", Type: bytes, By: bytes}, {Name: "key", Type: bytes, By: bytes}})
	f := Func{Name: "main.main.func1", Loop: true, Params: []int32{cur, x, other}, Captures: 3, Locals: []Local{
		{Kind: LocalParam, Name: "cur", Type: table.Borrow(view, true, false), Ref: true},
		{Kind: LocalParam, Name: "x", Type: view, Ref: true},
		{Kind: LocalParam, Name: "other", Type: view, Ref: true},
	}}
	self := func(path ...int32) types.Source { return types.Source{At: x, Self: true, Path: path} }
	up := func(p Place) reach { return reach{place: p, deep: true} }
	lent := func(p Place) reach { return reach{place: p, deep: true, any: true} }
	for _, k := range []struct {
		name string
		from types.Source
		r    reach
		asks func(c *staleCheck, r reach) bool
		want bool
	}{
		{"in the variable that is named by a part", self(0), up(fieldsOf(x)), where, true},
		{"the same, of what a call lent", self(0), lent(fieldsOf(x)), where, false},
		{"in the part that is named", self(0), up(fieldsOf(x, 0)), where, true},
		{"in the part in front of the one that is named", self(0, 1), up(fieldsOf(x, 0)), where, true},
		{"in another part", self(0, 1), up(fieldsOf(x, 1)), where, false},
		{"in another variable", self(), up(fieldsOf(other)), where, false},
		{"behind the view that is named", types.Source{At: x}, up(fieldsOf(x)), where, true},
		{"the same, of what a call lent there", types.Source{At: x}, lent(fieldsOf(x)), where, false},
		{"what the slot led to before", self(), up(fieldsOf(cur)), where, true},
		{"the same, of what a call lent there", self(), lent(fieldsOf(cur)), where, false},
		{"what the view borrows to which the slot is led", self(), up(fieldsOf(x)), withTheView, true},
		{"the same, of what a call lent there", self(), lent(fieldsOf(x)), withTheView, false},
		{"what a view borrows, where the slot is led to it", self(), up(fieldsOf(x)), behindTheSlot, true},
		{"the same, of what a call lent there", self(), lent(fieldsOf(x)), behindTheSlot, false},
	} {
		c := &staleCheck{p: Program{Types: table}, f: f}
		c.f.Leads = []Lead{{Slot: cur, From: k.from}}
		if got := k.asks(c, k.r); got != k.want {
			t.Errorf("%s: %v, want %v", k.name, got, k.want)
		}
	}
}

func where(c *staleCheck, r reach) bool { return c.saysOf(0, r, false) }

func withTheView(c *staleCheck, r reach) bool { return c.goesWithView(0, r) }

func behindTheSlot(c *staleCheck, r reach) bool { return c.saysBehind(0, r) }

// TestLeadsThatSayTheSame checks which lead is said already: what a view behind a borrow borrows is another thing than where the
// borrow leads, and a part of a variable another one than what the view in it borrows.
func TestLeadsThatSayTheSame(t *testing.T) {
	lead := Lead{Slot: 0, From: types.Source{At: 1}}
	for _, k := range []struct {
		name   string
		change func(l *Lead)
		want   bool
	}{
		{"the same", func(l *Lead) {}, true},
		{"what the view behind the borrow borrows", func(l *Lead) { l.Behind = true }, false},
		{"another slot", func(l *Lead) { l.Slot = 1 }, false},
		{"another variable", func(l *Lead) { l.From.At = 2 }, false},
		{"the variable itself", func(l *Lead) { l.From.Self = true }, false},
		{"a package variable", func(l *Lead) { l.Global = true }, false},
	} {
		more := lead
		k.change(&more)
		if got := saidAlready([]Lead{lead}, more); got != k.want {
			t.Errorf("%s: %v, want %v", k.name, got, k.want)
		}
	}
}
