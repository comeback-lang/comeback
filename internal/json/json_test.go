package json

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// plain returns a value as encoding/json would have read it.
func plain(v Value) any {
	switch v.Kind {
	case Bool:
		return v.True
	case Number:
		return json.Number(v.Text)
	case String:
		return v.Text
	case Array:
		out := []any{}
		for _, item := range v.Items {
			out = append(out, plain(item))
		}
		return out
	case Object:
		out := map[string]any{}
		for i, item := range v.Items {
			out[v.Names[i]] = plain(item)
		}
		return out
	}
	return nil
}

// agree reads a text with both readers, and what is written again.
func agree(t *testing.T, text string) {
	t.Helper()
	var want any
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	err := d.Decode(&want)
	if err == nil && d.More() {
		err = json.Unmarshal([]byte(text), &want)
	}
	if !json.Valid([]byte(text)) {
		if v, wrong := Parse(text); wrong == nil {
			t.Errorf("%q is no JSON, and it was read as %s", text, v.Write())
		}
		return
	}
	v, wrong := Parse(text)
	if err != nil || wrong != nil {
		t.Errorf("%q: %v and %v", text, err, wrong)
		return
	}
	if got := plain(v); !reflect.DeepEqual(got, want) && strings.ToValidUTF8(text, "") == text {
		t.Errorf("%q was read as %#v, and it is %#v", text, got, want)
	}
	if !json.Valid([]byte(v.Write())) {
		t.Errorf("%q is written as %q", text, v.Write())
	}
	if again, wrong := Parse(v.Write()); wrong != nil || strings.ToValidUTF8(text, "") == text && !reflect.DeepEqual(again, v) {
		t.Errorf("%q is written as %q, which is read as %#v", text, v.Write(), again)
	}
}

func TestReads(t *testing.T) {
	for _, text := range []string{
		`null`, `true`, ` false `, `0`, `-0`, `12`, `-1.5e+3`, `1E9`, `""`, `"a"`, `[]`, `{}`, `[1,2,[3]]`, `{"a":1,"b":{"c":[]}}`,
		"\t{ \"a\" : [ 1 , \"x\" ] }\r\n", `"\"\\\/\b\f\n\r\t"`, `"\u00e8\u20AC"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\ud83dx"`, `"\ud83d\n"`,
		`"\ude00"`, `"\ud83d\ud83d\ude00"`, "\"\u00e8\u2028\x7f\"", "\"a\xffb\"",
		``, ` `, `nul`, `tru`, `truex`, `01`, `-`, `1.`, `.5`, `1e`, `+1`, `"`, `"a`, `"\x"`, `"\u12"`, `"\u12g4"`, `"\u+123"`, "\"\n\"", `[`, `[1`, `[1,`, `[1,]`,
		`[1 2]`, `{`, `{"a"`, `{"a":`, `{"a":1`, `{"a":1,`, `{"a":1,}`, `{a:1}`, `{"a" 1}`, `1 2`, `[] []`, `'a'`,
	} {
		agree(t, text)
	}
	deep := strings.Repeat("[", 100000) + strings.Repeat("]", 100000)
	if _, err := Parse(deep); err == nil {
		t.Errorf("values that lie 100,000 deep in each other were read")
	}
}

// TestBrokenTexts changes a text at random: whatever comes of it is read as encoding/json reads it.
func TestBrokenTexts(t *testing.T) {
	const text = `{"jsonrpc":"2.0","id":1,"params":{"list":[1,-2.5,true,null,"\u00e8\n",{}],"x":"\ud83d\ude00"}}`
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		b := []byte(text)
		for range 1 + r.Intn(3) {
			i := r.Intn(len(b))
			switch r.Intn(3) {
			case 0:
				b[i] = text[r.Intn(len(text))]
			case 1:
				b = append(b[:i], b[i+1:]...)
			case 2:
				b = append(b[:i], append([]byte{text[r.Intn(len(text))]}, b[i:]...)...)
			}
		}
		agree(t, string(b))
	}
}

func TestValues(t *testing.T) {
	v, err := Parse(`{"a":{"b":[1,2.0,2.5,9e99]},"a2":"x"}`)
	if err != nil {
		t.Fatal(err)
	}
	items := v.At("a", "b").Items
	for i, want := range []struct {
		n  int
		is bool
	}{{1, true}, {2, true}, {0, false}, {0, false}} {
		if n, is := items[i].Int(); n != want.n || is != want.is {
			t.Errorf("%s is %d (%v)", items[i].Text, n, is)
		}
	}
	if v.At("a", "c", "d").Kind != Missing || v.Get("a2").At("x").Kind != Missing {
		t.Errorf("something under a name that is not there")
	}
	made := New().With("list", List([]Value{Int(1), Flag(true), Nothing()})).With("text", Strings([]string{"a\"b", "\x01"}))
	if got := made.Write(); got != `{"list":[1,true,null],"text":["a\"b","\u0001"]}` {
		t.Errorf("written as %s", got)
	}
}
