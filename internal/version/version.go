// Package version holds the version of the cb command.
package version

// Version is stamped by the linker when cb is built through the justfile.
// A plain `go build` leaves the development placeholder in place.
var Version = "0.0.0-dev"

// Language is the version of the comeback language that this cb compiles: what the
// `cb` line of a `cb.mod` is held against.
const Language = "0.1"
