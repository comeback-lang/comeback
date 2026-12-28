#include "shapes.h"

struct pair { vec first; div_t second; };
struct pair of_pair(struct pair p) {
	p.first.x += p.second.rem;
	p.second.quot *= 2;
	return p;
}
vec of_mine(vec v) { return (vec){ v.y, v.x }; }
