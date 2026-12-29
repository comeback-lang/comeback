// fields unions many volatile_int atomic handle GLvoid vector ld i128 cx va fnt struct_opq arr_of_flex bigenum struct_late uses_late uses_late2 stdcall_like enum_level enum_later set_later enum_wide128 WIDE_ONE struct_has_level
// Types and fields for which comeback has nothing.
#include <stdarg.h>
typedef struct { long double a; __int128 b; _Complex float c; volatile int d; _Atomic int e; int f[]; } fields;
typedef struct { union { int i; float f; }; union { int j; } named; int g : 2; } unions;
struct flex { int n; char data[]; };
typedef struct { struct flex last; } many;
typedef volatile int volatile_int;
typedef _Atomic int atomic;
typedef void handle;
typedef void GLvoid;
typedef int vector __attribute__((vector_size(16)));
typedef long double ld;
typedef __int128 i128;
typedef _Complex double cx;
typedef va_list va;
typedef int fnt(int);
struct opq;
typedef struct flex arr_of_flex[2];
enum bigenum_ { A_ = 0x7fffffff, B_ = 0xffffffffffLL };
typedef enum bigenum_ bigenum;
int uses_late(struct late *p);
int uses_late2(struct late *p);
struct late { int n; };
int stdcall_like(int a) __attribute__((ms_abi));
enum level : unsigned char;
enum later; void set_later(enum later *p, enum level *l);
enum wide128 : __int128 { WIDE_ONE = 1 };
struct has_level { enum level l; char next; };
