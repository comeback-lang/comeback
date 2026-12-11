package fixture

func guard() {
	defer func() {
		recover() // want CG10
	}()
}
