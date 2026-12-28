#ifndef SHAPES_H
#define SHAPES_H
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#define MAX_SHAPES 32
#define SCALE 1.5
#define NAME "shapes" " of C"
#define ALL (RED | BLUE | 0x10)
#define NOTHING

struct point {
	int x, y;
};

typedef struct {
	struct point at;
	double size;
	unsigned flags : 3;
	const char *name;
	uint8_t code[4];
} shape;

enum color { RED, GREEN = 5, BLUE };
typedef enum { SMALL = -1, LARGE = 1 } size;

// The name that a function has for the linker, as the headers of macOS give one to many functions.
#define TEXT_OF(x) #x
#define JOINED(prefix, name) TEXT_OF(prefix) name
#define LABEL(name) __asm__(JOINED(__USER_LABEL_PREFIX__, name))

typedef struct book book;
typedef int (*visit)(void *with, const shape *s);

double shape_area(const shape *s);
int shape_move(shape *restrict s, int dx, int dy);
bool shape_named(const shape *s);
enum color shape_color(int n);
size shape_size(double of);
const char *shape_name(const shape *s);
int (shape_code)(const shape *s, size_t i);

book *book_open(void);
int book_add(book *b, const shape *s);
int book_count(const book *b) LABEL("book_count$now");
int book_each(book *b, visit f, void *with);
void book_close(book *b);

static inline int32_t twice(int32_t n) { return 2 * n; }
static inline void swapped(struct point *p) {
	int x = p->x;
	p->x = p->y;
	p->y = x;
}
inline double half(double n) { return n / 2; }

#endif
