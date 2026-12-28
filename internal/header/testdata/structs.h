// point struct_three node struct_list union_num enum_color mode struct_anon struct_bits struct_packed struct_flex struct_wide cells callback next_fn text any const_text struct_packed_parts struct_packed_rows
// Structs, unions, enums and other names of types.
typedef struct { int x, y; } point;
struct three { char a; double b; short c; };
typedef struct node node;
struct node { node *next; struct list *in; void *any; const char *name; };
union num { int i; double d; };
enum color { RED, GREEN = 5 };
typedef enum { ON = -1, OFF } mode;
struct anon { int tag; struct { int x, y; }; union { int i; float f; }; int end; };
struct bits { int a : 3; int b : 5; int c; };
struct packed { char a; int b; } __attribute__((packed));
struct flex { int n; char data[]; };
struct wide { _Alignas(16) int a; };
typedef int cells[3][4];
typedef int (*callback)(void *, int, const char *);
typedef struct next_fn { callback f; void (*stop)(void); struct next_fn *(*next)(struct next_fn *); } next_fn;
typedef const char *text;
typedef void *any;
typedef char *const const_text;
struct packed_parts { char a; int *p; double d; } __attribute__((packed));
struct packed_rows { char a; int rows[3][2]; cells at; struct three in[2]; } __attribute__((packed));
