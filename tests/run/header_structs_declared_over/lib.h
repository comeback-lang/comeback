// Structs of which the fields alone do not say how they cross.
struct __attribute__((packed)) entry { char kind; int number; double weight; };
struct gaps { int first; int : 32; float last; };
struct tail { short a; int : 0; short b; };

struct entry entry_of(char kind, int number, double weight);
int number_of(struct entry e);
struct gaps gaps_of(int first, float last);
struct tail tail_of(short a, short b);
int sum_of(struct gaps g, struct tail t);
