package load

import (
	"slices"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
)

// TestMessagesKnowTheLibrary checks that the checker, which offers to import a package that
// comes with cb, knows the packages that the loader finds in it.
func TestMessagesKnowTheLibrary(t *testing.T) {
	if !slices.Equal(libraryPaths, check.Library) {
		t.Errorf("the loader has the packages %q, and the messages know %q", libraryPaths, check.Library)
	}
}
