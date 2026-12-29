#include <errno.h>

// Has a number of its own as that of the last error, calls the function, and returns the number that stands there then.
int asks(int (*what)(int), int n) {
    errno = 1000 + n;
    what(n);
    return errno;
}
