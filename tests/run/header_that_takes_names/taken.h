typedef enum { OFF, ON = 200 } bool;
typedef struct { int hi, lo; } int32;
typedef unsigned char int8;
typedef struct { int n; } c;
struct entry { int struct_entry_foo; struct { int a, b; } foo; };
struct entry_foo { long c; };
void entry_foo(struct entry *e);
struct one { int struct_one_part; struct { short s; } part; };
int struct_one_part(int n);

bool turned(bool now);
int joined(const int32 *of);
int8 letter(int8 n);
c *counted(void);
int count_of(const c *of);
int one_of(const struct one *o);
struct entry *entry_of(int n);
int entry_sum(const struct entry *e);

#define PATTERN "\\d+\\.\\41"
#define NONE ""
#define ZEROS "\0\0"
#define PATH "C:\\temp\\new"
#define SIZE sizeof(struct { char c; int n; })

struct price { int in$; int whole; };
int price_of(const struct price *p);

int older(volatile int n, const int m);
