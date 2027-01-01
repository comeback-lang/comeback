//go:build !linux && !darwin

package host

// over reports whether a program that this process has started is over, which is not known here before its input has ended.
func over(_ int) (Output, bool) {
	return Output{}, false
}
