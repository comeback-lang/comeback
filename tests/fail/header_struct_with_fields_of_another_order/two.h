struct fine { int x; };
struct pair {
#ifdef TURNED
	int b, a;
#else
	int a, b;
#endif
};
