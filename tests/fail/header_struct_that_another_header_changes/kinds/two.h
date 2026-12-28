struct card {
#ifdef NARROW
	short a, b;
#else
	int a, b;
#endif
};
