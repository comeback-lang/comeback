package fixture

import "fmt"

type point struct{ x, y int }

func show(p point, format string, err error) string {
	a := fmt.Sprintf("%v", p.x)   // want CG13
	b := fmt.Sprintf(format, p.x) // want CG13
	c := fmt.Sprintf("%d", p)     // want CG13
	d := fmt.Sprint(p)            // want CG13
	e := fmt.Sprintf("%s", err)   // want CG13
	return a + b + c + d + e
}
