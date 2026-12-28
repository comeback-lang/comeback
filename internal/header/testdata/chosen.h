// ROOM IS_MAIN KIND NAMED TYPED LOCK_SIZE LOCK_T PAIR ARRAY OPEN_CALL ENDS_IN_NAME WARNED LOUD PUSHED TAKEN_BACK BACK_LINE BUILT_PRAGMA AS_TEXT DIGRAPHS HALF_DIGRAPH CALLED FUNCTION_NAME map_ type_ struct_big
// A word that changes may choose what a macro stands for and be gone from it; and a macro may close what another opens.
#define STR_(x) #x
#define STR(x) STR_(x)
#define CAT_(a, b) a##b
#define CAT(a, b) CAT_(a, b)
#define SECOND_(a, b, ...) b
#define SECOND(...) SECOND_(__VA_ARGS__)
struct big { char b[64]; }; struct small { char b[4]; };
#define ROOM_0 , struct big
#define ROOM SECOND(CAT(ROOM_, __INCLUDE_LEVEL__), struct small, 0)
#define MAIN_0 , 1
#define IS_MAIN SECOND(CAT(MAIN_, CAT(__INCLUDE_, LEVEL__)), 0, 0)
#define KIND0 , char
#define KIND SECOND(CAT(KIND, __COUNTER__), int, 0)
#define NAMED _Generic((struct CAT(q, __INCLUDE_LEVEL__) *)0, struct q0 *: 1, default: 2)
#define TYPED __typeof__(_Generic((struct CAT(q, __INCLUDE_LEVEL__) *)0, struct q0 *: (char)1, default: 2.0))
#define FUNCTION___func__ , 7
#define FUNCTION_NAME SECOND(CAT(FUNCTION_, __func__), 5, 0)
void take(int l), check(int l);
struct lock { int n; };
#define lock(l) take(l); check(l)
#define LOCK_SIZE sizeof(struct lock)
#define LOCK_T struct lock
#define LP(x) (x
#define RP() )
#define PAIR LP(5) RP()
#define OPENS() [
#define CLOSES() ]
#define ARRAY __typeof__(int OPENS() 4 CLOSES())
#define CALL(x) 5 x
#define OPEN_CALL CALL(
#define ENDS_IN_NAME (1 + sizeof(STR(CALL)))
#define CALLED sizeof(STR(CALL __LINE__))
#define WARNED (CAT(4, 2)) _Pragma("GCC diagnostic ignored \"-Wall\"")
#define LOUD _Pragma("GCC warning \"old\"") 5
#pragma push_macro("__LINE__")
#pragma push_macro("STR")
#define PUSHED (_Pragma("push_macro(\"STR\")") 1)
#define TAKEN_BACK (_Pragma("pop_macro(\"STR\")") CAT(1, 2))
#define BACK_LINE _Pragma("pop_macro(\"__LINE__\")") __LINE__
#define BUILT_PRAGMA CAT(_Prag, ma)(STR(pop_macro("STR"))) 5
#define AS_TEXT STR(_Pragma("pack(1)"))
#define DIGRAPHS sizeof(struct <% char b<:3:>; %>)
#define HALF_DIGRAPH 5 <%
struct words { int map_, type_; }; typedef int map; int type_;
