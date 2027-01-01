//go:build !linux && !darwin

package host

import "time"

// watches says whether cb can wait here for the first of two inputs that has something.
const watches = false

// arrived reports whether the standard input is to be read now. Whether it has something is not known here, so nothing
// has arrived for whoever cannot wait without end: what was read is worked off at once.
func arrived(first int, _ int, wait time.Duration) (bool, bool, error) {
	return first >= 0 && wait < 0, false, nil
}
