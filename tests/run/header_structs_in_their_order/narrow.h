union value { double real; float narrow; };
static inline union value value_of(double real) { return (union value){ real }; }
