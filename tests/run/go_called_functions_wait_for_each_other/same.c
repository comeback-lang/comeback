#include <pthread.h>
#include <errno.h>
static _Thread_local int depth, held;
int same(void (*f)(void *, int), void *data, int n) {
	pthread_t me = pthread_self();
	int bad = depth != 0;
	depth++; held = n; errno = n;
	f(data, n);
	bad += held != n || errno != n || !pthread_equal(me, pthread_self());
	depth--;
	return bad;
}
