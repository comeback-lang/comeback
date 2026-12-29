package main

type Mat struct {
	data       []float64
	rows, cols int
}

type Layer struct {
	in, weights, out Mat
}

func newMat(rows int, cols int, step float64) Mat {
	m := Mat{data: make([]float64, rows*cols), rows: rows, cols: cols}
	for i := 0; i < rows*cols; i++ {
		m.data[i] = float64(i%7) * step
	}
	return m
}

func (m Mat) At(i int, j int) float64 { return m.data[i*m.cols+j] }

func (m *Mat) Add(i int, j int, v float64) { m.data[i*m.cols+j] += v }

func mul(a Mat, b Mat, c *Mat) {
	for i := 0; i < a.rows; i++ {
		for k := 0; k < a.cols; k++ {
			for j := 0; j < b.cols; j++ {
				c.Add(i, j, a.At(i, k)*b.At(k, j))
			}
		}
	}
}

func main() {
	n := 300
	layers := []Layer{}
	for i := 0; i < 4; i++ {
		layers = append(layers, Layer{in: newMat(n, n, 0.5), weights: newMat(n, n, 0.25), out: newMat(n, n, 0.0)})
	}
	for i := 0; i < 40; i++ {
		l := &layers[i%4]
		mul(l.in, l.weights, &l.out)
	}
	println(layers[1].out.At(7, 9), layers[3].out.At(n-1, n-1))
}
