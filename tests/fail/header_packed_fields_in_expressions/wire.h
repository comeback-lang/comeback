typedef union { void *ptr; int fd; } data_t;
enum mode { OFF, ON };
struct in { int a; };
struct __attribute__((packed)) record {
    char kind;
    int count;
    short part;
    double weight;
    const char *name;
    int rows[2];
    data_t data;
    enum mode mode;
    struct in in;
    int (*call)(int);
    long long big;
};
