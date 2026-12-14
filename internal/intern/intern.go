// Package intern gives every distinct string a small integer id, so that the compiler can
// store and compare names as integers.
package intern

// Table maps strings to ids and back. Ids start at 1; 0 never names a string.
type Table struct {
	ids   map[string]int32
	names []string
}

// New returns an empty table.
func New() Table {
	return Table{ids: map[string]int32{}, names: []string{""}}
}

// Intern returns the id of a string, giving it a new one the first time it is seen.
func (t *Table) Intern(s string) int32 {
	id, seen := t.ids[s]
	if seen {
		return id
	}
	id = int32(len(t.names))
	t.names = append(t.names, s)
	t.ids[s] = id
	return id
}

// Clone returns a table of its own with the same strings and ids.
func (t Table) Clone() Table {
	c := Table{ids: map[string]int32{}, names: []string{}}
	for i, name := range t.names {
		c.names = append(c.names, name)
		if i > 0 {
			c.ids[name] = int32(i)
		}
	}
	return c
}

// Lookup returns the id of a string that was interned before.
func (t Table) Lookup(s string) (int32, bool) {
	id, seen := t.ids[s]
	return id, seen
}

// Name returns the string an id stands for.
func (t Table) Name(id int32) string {
	if id <= 0 || int(id) >= len(t.names) {
		return ""
	}
	return t.names[id]
}
