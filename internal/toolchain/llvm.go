// Package toolchain describes the external tools cb drives.
//
// This file is the single source of truth for the LLVM versions cb supports. Textual LLVM
// IR is not a stable format across LLVM releases, so the emitter is written against this
// range and every version in it is tested in CI. A test keeps the CI matrix in step.
package toolchain

// The supported range of LLVM major versions, both ends included.
const (
	MinLLVM = 22
	MaxLLVM = 23
)

// Supported reports whether an LLVM major version is inside the supported range.
func Supported(major int) bool {
	return major >= MinLLVM && major <= MaxLLVM
}
