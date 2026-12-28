#include "lexer.h"

int state = 40;

int __gettc(void) { return ++state; }

int lexer_state(void) { return state; }
