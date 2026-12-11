package fixture

import "errors"

var errBad = errors.New("bad")

func wrongOrder() (error, int) { // want CG08
	return errBad, 0
}

func partial(n int) (int, error) {
	if n < 0 {
		return n, errBad // want CG08
	}
	return n, nil
}
