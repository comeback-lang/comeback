typedef struct db db;
struct blob { int length; char data[]; };
db *db_open(void);
