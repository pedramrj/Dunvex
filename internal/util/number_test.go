package util

import "testing"

// A number somebody typed is read as it was meant, or not at all: 0 is "no
// limit" in many places, so what cannot be read must not become 0.
func TestReadNumber(t *testing.T) {
	for text, want := range map[string]float64{
		"50": 50, "۵۰": 50, "٥٠": 50, "၅၀": 50, "５０": 50, " 50 ": 50, "0": 0, "۰": 0, "007": 7,
		"50.5": 50.5, "50,5": 50.5, "۵۰٫۵": 50.5, "۵۰/۵": 50.5, "۵۰،۵": 50.5, ".5": 0.5, "5.": 5, "0,125": 0.125,
		"1,500": 1500, "۱٬۵۰۰": 1500, "1,500,000": 1500000, "1,500.5": 1500.5, "1.500": 1.5,
	} {
		if v, ok := ReadNumber(text); !ok || v != want {
			t.Errorf("%q: %v %v, want %v", text, v, ok, want)
		}
	}
	for _, text := range []string{"", " ", "abc", "50GB", "50 GB", "-5", "+5", "1e3", "nan", "NaN", "inf", "Infinity", "0x10", "1_000", "1.2.3", "1,5,0", ".", ",", "/", "5//5"} {
		if v, ok := ReadNumber(text); ok {
			t.Errorf("%q is read as %v", text, v)
		}
	}
}
