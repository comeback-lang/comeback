struct pt { int x, y; };
typedef struct pt pt;
typedef struct node node;
node *node_new(const pt *p);
void node_free(node *n);
