static int calls;

int third(int n) {
	calls++;
	return n / 3;
}

int getpid(void) { return 1; }

#define DOUBLE(name) int name(int n) { return n + n; }
/* int twice(int n) { } */
static const char *shown = "int twice(int n) {";

int twice(int n)
{
	return shown[0] + n;
}
