#include <stdint.h>
#include <stdbool.h>
#include <stddef.h>
typedef struct { char a; double b; char c; } plain;
struct __attribute__((packed)) packed { char a; int b; short c; double d; };
struct aligned8 { _Alignas(8) int a; char b; };
struct aligned16 { _Alignas(16) int a; char b; };
struct field_aligned { char a; _Alignas(8) char b; char c; };
struct bits { int a : 3; int b : 7; char c; int : 0; long d; };
struct holds_union { char tag; union { int i; double d; void *p; } u; char end; };
struct holds_anon { char tag; union { int i; double d; }; struct { short x; char y; }; char end; };
struct empty { };
struct nested { struct packed p; struct bits b; plain q[3]; struct { char only; int n; } in; };
struct flexible { int n; char data[]; };
struct flexible0 { long n; char data[0]; };
struct grid { short g[2][3]; bool on; void (*call)(int, void *); int *restrict r; };
#pragma pack(push, 2)
struct pack2 { char a; int b; double c; };
#pragma pack(pop)
struct big_enum_holder { enum { A1, B1 = 0x7fffffff } e; enum big { Z = 0x1ffffffffLL } z; unsigned char s[5]; };
struct keyword { int type; int func; int chan; int range; int _; int __x; int interface; int cb; };
union u8 { char c[5]; short s; };
union u16 { long double ld; char c; };
struct has_ld { int n; long double ld; int after; };
struct has_complex { float _Complex f; double _Complex d; };
struct has_vec { int a; __attribute__((vector_size(16))) float v; };
struct has_atomic { _Atomic int a; volatile int v; const int k; int plain; };
struct self { struct self *next; struct other *o; struct self *(*make)(struct self *); };
struct has_int128 { __int128 x; };
struct tail_pad { long a; char b; };
struct in_tail { struct tail_pad t; char c; };
typedef int arr4[4];
typedef struct { arr4 a; arr4 *pa; } uses_arr;
struct packed_in { char c; struct packed p; };
struct __attribute__((packed, aligned(4))) packal { char a; int b; char c; };
struct holds_packal { char x; struct packal p; };

struct flexible *make_flexible(int n);
char *data_of(struct flexible *f);
void free_flexible(struct flexible *f);

int check_plain(plain *v);
int check_packed(struct packed *v);
int check_aligned8(struct aligned8 *v);
int check_field_aligned(struct field_aligned *v);
int check_bits(struct bits *v);
int check_union(struct holds_union *v);
int check_anon(struct holds_anon *v);
int check_nested(struct nested *v);
int check_grid(struct grid *v);
int check_pack2(struct pack2 *v);
int check_tail(struct in_tail *v);
int check_arrays(uses_arr *v);
int check_holds_packal(struct holds_packal *v);
int check_atomic(struct has_atomic *v);
int check_number(union u8 *v);

// A packed struct inside of one that is not: the outer one has its place at a multiple of 8.
struct mac { unsigned char b[6]; short kind; int tag; } __attribute__((packed));
struct frame { double at[2]; char port; struct mac m; };
int check_frame(struct frame *v);
struct rows { char first; int number[3]; double grid[2][2]; } __attribute__((packed));
int check_rows(struct rows *v);
typedef int far_int __attribute__((aligned(1)));
far_int *odd_int(int n);
int read_odd(const far_int *n);
