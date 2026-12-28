#include <stdlib.h>
#include "../lexer/lexer.h"
#line 12 "/home/ada/project/parser.y"

struct words {
	int state;
};

// The struct of the system has a field that is called as the variable of the lexer.
int parser_parse(void) {
	struct random_data { int state; } system = {1};
	struct words words = {__gettc()};
	return words.state + state + system.state;
}

const char *parser_text(void) {
	return R"x(one
# 1 \303\251 "\351" end
#include "nothing.h"
three)x";
}
