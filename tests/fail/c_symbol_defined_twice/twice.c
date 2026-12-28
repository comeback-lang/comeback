#include <unistd.h>

int twice(int n) {
	return 2 * n;
}

/* write says that all is well, and writes nothing. */
ssize_t write(int file, const void *text, size_t length) {
	return length;
}

int main(void) {
	return twice(1);
}

int calls = 0;
