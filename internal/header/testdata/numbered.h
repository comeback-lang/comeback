// SHORT LONG PLAIN
// The letter `é` may be written with its number.
#define STR_(x) #x
#define STR(x) STR_(x)
#define \u00e9 __LINE__
#define SHORT sizeof(STR(é))
#define LONG sizeof(STR(\u00e9))
#define PLAIN 5
