package rtir

// A program calls some functions of the package `runtime` without a word in its source that names them:
// lowering and the emitter write these calls. The lists here are what both may ask for, so that the checker
// reads the bodies of these functions, and the passes on MIR keep them.

// AskedAlways returns those that any program may call: for a check that fails, for a panic, and for its end.
func AskedAlways() []string {
	return []string{"failed", "uncomparable", "raise", "exhausted", "overflowed", "strayed", "replaced", "again", "unrecovered", "personality", "foreign", "alone", "asks", "answered", "quit", "tooSoon", "cameBack"}
}

// AskedByGoroutines returns those that a program may call which reaches Start.
func AskedByGoroutines() []string {
	return []string{"begun", "begin", "returned", "finish", "enter", "outOfGoroutine", "leave", "ready", "answer", "comesFromC", "goesToC", "waitsInC", "backFromC", "shutsGuard", "opensGuard"}
}

// AskedByChannels returns those that a program may call which has a type of channels, or a `select`.
func AskedByChannels() []string {
	return []string{"newChannel", "nextLeft", "freeChannel", "send", "receive", "shut", "choose", "waitIn", "roomOf"}
}

// The functions that lowering calls: Start for a `go`, Recovered for a call of `recover`, and RangeFailed for the
// body of a loop over a function that is called once too often.
const (
	Start       = "start"
	Recovered   = "recovered"
	RangeFailed = "rangeFailed"
)
