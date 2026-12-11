package fixture

type buffer struct{ data []byte }

type pair struct{ head []byte }

func cut(b *buffer, raw []byte) []byte {
	raw = raw[1:]             // want CG06
	b.data = raw[0:2]         // want CG06
	p := pair{head: raw[0:1]} // want CG06
	_ = p
	return raw[2:] // want CG06
}
