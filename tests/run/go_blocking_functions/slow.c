#include <errno.h>
#include <unistd.h>

/* Waits for some milliseconds, and fails with a number of its own. */
int waits(int milliseconds, int fails) {
	usleep(milliseconds * 1000);
	errno = fails;
	return fails ? -1 : milliseconds;
}

/* Waits, asks the program, waits again, and leaves the error as the program found it. */
int asks(int (*answer)(int), int n) {
	int sum = 0;
	for (int i = 0; i < 3; i++) {
		usleep(500);
		errno = 40 + i;
		int got = answer(n + i);
		if (errno != 40 + i) return -1000;
		sum += got;
	}
	errno = n;
	return sum;
}
