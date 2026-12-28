typedef short int32;
typedef struct unsafe { int c; } c;
struct map { int type, func, range, chan, type_; };
enum { string = 7, len = 1 << 4, LETTER = 'a', LAST = -5 };
#define nothing 0
#define BIG 18446744073709551615ULL
#define SMALL (-9223372036854775807L - 1)
#define TINY 0x1p-1074
#define THIRD (1.0f / 3)
#define TEXT "a\ttab, a \"quote\", caf\303\251"
int select(struct map *m);
int print(int32 n);
int sum(c value[], int go);
int same(int a, int a_, int _a);
extern int (*defer(void))(int);
typedef enum { FIRST, SECOND } uint8$;
typedef struct { int n[4]; } $type;
uint8$ one_of(uint8$ *all, int at);
$type *of_four($type *p);
