struct pair { int x, y; };
int same(struct pair p) { return p.x; }
struct wide { double at[3]; };
struct wide wide(struct wide w) { return w; }
struct long_one { long long b; double a, c; };
struct long_one long_one(struct long_one l) { return l; }
int point(struct pair *p) { return p->x; }
int list(int n) { return n; }
int by_pointer(struct pair *p) { return p->x; }
int by_struct(struct wide w) { return w.at[0]; }
