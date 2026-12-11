// Package version holds the version of the cb command.
package version

// Version is stamped by the linker when cb is built through the justfile.
// A plain `go build` leaves the development placeholder in place.
var Version = "0.0.0-dev"
