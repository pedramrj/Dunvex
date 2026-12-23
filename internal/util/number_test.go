package util

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// A number somebody typed is read as it was meant, or not at all: 0 is "no
// limit" in many places, so what cannot be read must not become 0. The panel's
// pages are held to the same list (web/test/digits.test.mjs).
func TestReadNumber(t *testing.T) {
	data, err := os.ReadFile("../../web/test/numbers.json")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Read map[string]float64
		None []string
	}
	if err := json.Unmarshal(data, &list); err != nil || len(list.Read) < 20 || len(list.None) < 20 {
		t.Fatalf("the list of numbers: %v, %d and %d", err, len(list.Read), len(list.None))
	}
	for text, want := range list.Read {
		if v, ok := ReadNumber(text); !ok || v != want {
			t.Errorf("%q: %v %v, want %v", text, v, ok, want)
		}
	}
	for _, text := range append(list.None, "-5", "−۵", "-0", strings.Repeat("9", 400)) { // nobody has less than nothing
		if v, ok := ReadNumber(text); ok {
			t.Errorf("%q is read as %v", text, v)
		}
	}
}

// A name typed on a Persian or an Arabic keyboard keeps its digits: "ali۲" is
// not "ali", who may be there already.
func TestSanitizeNameKeepsDigits(t *testing.T) {
	for in, want := range map[string]string{"ali۲": "ali2", "ali٢": "ali2", " mina ۱۲ ": "mina_12", "علی": "", "a.b-c_d": "a.b-c_d"} {
		if got := SanitizeName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
