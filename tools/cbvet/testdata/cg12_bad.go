package fixture

//go:linkname localName runtime.nanotime // want CG12

func init() { // want CG12
}

func jump() {
	goto done // want CG12
done:
}
