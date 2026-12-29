#include "asks.h"

#include <errno.h>

int asks(int (*what)(int), int n) {
    errno = 7;
    int answer = what(n);
    return errno * 100 + answer;
}

int asks_plainly(void (*what)(void)) {
    errno = 7;
    what();
    return errno;
}
