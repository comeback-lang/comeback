typedef struct { float red, green, blue; } colour;
struct point { int x, y; };
struct dot { char kind; double size; struct point at; colour of; };

int sum_of_two(struct point p) { return p.x * 10 + p.y; }

struct dot drawn(struct point p, colour c, double by) {
	c.red *= by;
	return (struct dot){ 'd', by, { p.y, p.x }, c };
}
double size_of(struct dot d) { return d.size + d.at.x + d.of.blue; }
colour colour_of(struct dot d) { return d.of; }
