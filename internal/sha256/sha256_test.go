package sha256

import (
	gosha256 "crypto/sha256"
	"encoding/hex"
	"math/rand"
	"strings"
	"testing"
)

// The examples of FIPS 180-4 and its companion document of examples.
func TestKnownDigests(t *testing.T) {
	cases := map[string]string{
		"":    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"abc": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq":                                                         "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
		"abcdefghbcdefghicdefghijdefghijkefghijklfghijklmghijklmnhijklmnoijklmnopjklmnopqklmnopqrlmnopqrsmnopqrstnopqrstu": "cf5b16a778af8380036ce59e7b0492370b249b11e8f07a51afac45037afee9d1",
		strings.Repeat("a", 1000000): "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0",
	}
	for text, want := range cases {
		if got := Sum(text); got != want {
			t.Errorf("Sum of %d bytes = %s, want %s", len(text), got, want)
		}
	}
}

// Every length around the edges of a block, and random texts, as Go's own package gives.
func TestAsGo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	check := func(text string) {
		want := gosha256.Sum256([]byte(text))
		if got := Sum(text); got != hex.EncodeToString(want[:]) {
			t.Fatalf("Sum of %d bytes = %s, want %x", len(text), got, want)
		}
	}
	for n := 0; n <= 200; n++ {
		b := make([]byte, n)
		r.Read(b)
		check(string(b))
	}
	for i := 0; i < 200; i++ {
		b := make([]byte, r.Intn(5000))
		r.Read(b)
		check(string(b))
	}
}
