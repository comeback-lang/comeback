union value { double real; long whole; };
static inline union value value_of(double real) { return (union value){ real }; }
static inline double real_of(union value v) { return v.real; }
