package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/comeback-lang/comeback/internal/nfc"
)

// TestTablesAreCurrent writes the tables again from the copy of the Unicode Character
// Database on the disk (CB_UCD, or /usr/share/unicode), when there is one of the version
// the tables are of, and compares them with the file that is committed: `just ucd`
// writes it again.
func TestTablesAreCurrent(t *testing.T) {
	dir := os.Getenv("CB_UCD")
	if dir == "" {
		dir = "/usr/share/unicode"
	}
	if _, err := os.Stat(filepath.Join(dir, "UnicodeData.txt")); err != nil {
		t.Skip("no copy of the Unicode Character Database: " + err.Error())
	}
	// A system may hold another version of the database than the one the tables were
	// written from, as an older release of Ubuntu does.
	version, _, err := exclusions(filepath.Join(dir, "DerivedNormalizationProps.txt"))
	if err != nil {
		t.Skip("no version of the Unicode Character Database: " + err.Error())
	}
	if version != nfc.UnicodeVersion {
		t.Skipf("the database in %s is of Unicode %s, and the tables of Unicode %s", dir, version, nfc.UnicodeVersion)
	}
	want, err := Generate(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "internal", "nfc", "tables.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("internal/nfc/tables.go differs from what the database in %s gives: run `just ucd`", dir)
	}
}
