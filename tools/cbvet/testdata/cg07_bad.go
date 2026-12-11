package fixture

type base struct{ id int }

type derived struct {
	base // want CG07
	name string
}
