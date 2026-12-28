// node uses_node also_node list_of enum_late uses_enum pair_of unnamed
// A struct that is named first inside of parameters is one type with the struct that follows.
int uses_node(struct node *n);
int also_node(struct node *n, enum late *kind);
struct node { int n; struct node *next; };
typedef struct node node;
struct list { struct node *first; };
struct list *list_of(node *n);
enum late { EARLY, LATE };
int uses_enum(enum late kind);
typedef struct { node a, b; } pair_of;
typedef struct { struct { int n; } inside; struct { int n; } other; } unnamed;
