package host

import (
	"syscall"
	"time"
)

// arrived reports whether the standard input has something to read, or has ended. It waits as long as it is told to,
// and without end for less than 0.
func arrived(wait time.Duration) (bool, error) {
	var limit *syscall.Timeval
	if wait >= 0 {
		t := syscall.NsecToTimeval(int64(wait))
		limit = &t
	}
	input, output, other := syscall.FdSet{}, syscall.FdSet{}, syscall.FdSet{}
	input.Bits[0] = 1 // the standard input is number 0, and nothing else is asked about
	// What is left in the set is ready, and nothing is once the time is over.
	err := syscall.Select(1, &input, &output, &other, limit)
	if err != nil {
		return false, err
	}
	return input.Bits[0] != 0, nil
}
