//go:build !linux && !darwin

package host

import "time"

// arrived reports whether the standard input is to be read now. Whether it has something is not known here, so nothing
// has arrived for whoever cannot wait without end: what was read is worked off at once.
func arrived(wait time.Duration) (bool, error) {
	return wait < 0, nil
}
