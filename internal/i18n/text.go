package i18n

import (
	"strings"
	"unicode"
)

// joins is each language's comma between items, and its "and" and "or"
// before the last one (Arabic's و and أو lean on the next word).
var joins = map[string][3]string{
	"en": {", ", " and ", " or "},
	"fa": {"، ", " و ", " یا "},
	"zh": {"、", "和", "或"},
	"ru": {", ", " и ", " или "},
	"ar": {"، ", " و", " أو "},
	"tr": {", ", " ve ", " veya "},
	"ur": {"، ", " اور ", " یا "},
	"my": {"၊ ", " နှင့် ", " သို့မဟုတ် "},
	"tk": {", ", " we ", " ýa-da "},
}

// List joins names as a sentence does: "A, B and C", «الف، ب یا ج».
func (l Lang) List(names []string, or bool) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	j, ok := joins[l.Code]
	if !ok {
		j = joins[Source]
	}
	last := j[1]
	if or {
		last = j[2]
	}
	return strings.Join(names[:len(names)-1], j[0]) + last + names[len(names)-1]
}

// Semicolon is the language's semicolon with the space after it.
func (l Lang) Semicolon() string {
	switch l.Code {
	case "fa", "ar", "ur":
		return "؛ "
	case "zh":
		return "；"
	}
	return "; "
}

// Comma is the language's comma with the space after it.
func (l Lang) Comma() string { return joins[l.Code][0] }

// Plural is the CLDR plural category of a whole number n in the language:
// "one", "two", "few", "many" or "other" (Chinese and Burmese have only
// "other").
func (l Lang) Plural(n int64) string {
	if n < 0 {
		n = -n
	}
	switch l.Code {
	case "zh", "my":
		return "other"
	case "fa":
		if n <= 1 {
			return "one"
		}
	case "ru":
		switch d, h := n%10, n%100; {
		case d == 1 && h != 11:
			return "one"
		case d >= 2 && d <= 4 && (h < 12 || h > 14):
			return "few"
		}
		return "many"
	case "ar":
		switch h := n % 100; {
		case n == 0:
			return "zero"
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case h >= 3 && h <= 10:
			return "few"
		case h >= 11:
			return "many"
		}
	default:
		if n == 1 {
			return "one"
		}
	}
	return "other"
}

// ArabicScript reports whether s has a letter in the Arabic script (Persian,
// Arabic, Urdu). Such text joins its letters, so a page never letter-spaces
// it or sets it in capitals.
func ArabicScript(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
