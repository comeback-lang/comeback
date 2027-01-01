//go:build linux || darwin

package host

import "syscall"

// watches says whether cb can wait here for the first of two inputs that has something.
const watches = true

// over reports whether a program that this process has started is over, and how it ended. Nobody waits for it after that.
func over(pid int) (Output, bool) {
	status, used := syscall.WaitStatus(0), syscall.Rusage{}
	ended, err := syscall.Wait4(pid, &status, syscall.WNOHANG, &used)
	if err != nil || ended != pid {
		return Output{}, false
	}
	if status.Signaled() {
		return Output{Code: -1, Cause: "signal: " + status.Signal().String()}, true
	}
	return Output{Code: status.ExitStatus()}, true
}
