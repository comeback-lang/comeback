package host

import (
	"syscall"
	"time"
)

// arrived reports whether each of two inputs has something to read, or has ended. The second one is a file, or less than 0
// for none, and the first one is the standard input, which is not looked at where it is less than 0. It waits as long as
// it is told to, and without end for less than 0.
func arrived(first int, second int, wait time.Duration) (bool, bool, error) {
	var limit *syscall.Timeval
	if wait >= 0 {
		t := syscall.NsecToTimeval(int64(wait))
		limit = &t
	}
	input, output, other := syscall.FdSet{}, syscall.FdSet{}, syscall.FdSet{}
	const word = 64
	for _, file := range [2]int{first, second} {
		if file >= word*len(input.Bits) {
			return false, false, syscall.EBADF
		}
		if file >= 0 {
			input.Bits[file/word] |= 1 << (file % word)
		}
	}
	// What is left in the set is ready, and nothing is once the time is over.
	_, err := syscall.Select(max(first, second)+1, &input, &output, &other, limit)
	if err != nil {
		return false, false, err
	}
	in := func(file int) bool { return file >= 0 && input.Bits[file/word]&(1<<(file%word)) != 0 }
	return in(first), in(second), nil
}
