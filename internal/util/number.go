package util

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// LatinDigits writes the digits of any keyboard as 0 to 9: Persian, Arabic and
// Burmese ones, and the full width of a Chinese one. Marks of direction, which are
// copied along unseen, are left out.
func LatinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '\u200b' && r <= '\u200f' || r == '\u061c' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' || r == '\ufeff' {
			return -1
		}
		for _, zero := range [...]rune{'۰', '٠', '၀', '０'} {
			if zero <= r && r <= zero+9 {
				return '0' + r - zero
			}
		}
		return r
	}, s)
}

var (
	thousands = regexp.MustCompile(`^[1-9]\d{0,2}$`) // before three more digits
	wholePart = regexp.MustCompile(`^(\d*|\d{1,3}((\.\d{3})+|(,\d{3})+|(٬\d{3})+|( \d{3})+))$`)
	fraction  = regexp.MustCompile(`^\d*$`)
	grouping  = strings.NewReplacer(".", "", ",", "", "٬", "", " ", "")
)

// ReadNumber reads a number, zero or more, that somebody typed on any keyboard:
// 50, ۵۰, 50.5, 50,5 or 1 500. It is false for anything else, nothing at all
// included: 0 is "no limit" in many places, so nobody may take it for one. So
// is 1,500, which is 1500 to some and one and a half to others. The panel's
// pages read the same (web/src/lib/digits.ts); web/test/numbers.json holds both
// to it.
func ReadNumber(s string) (float64, bool) {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '،':
			return ','
		case r == '/':
			return '٫' // Windows in Persian writes 50/5
		}
		return r
	}, LatinDigits(s))
	whole, part, decimal := strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "+"), "٫")
	if at := strings.LastIndexAny(whole, ".,"); !decimal && at >= 0 && strings.IndexByte(whole, whole[at]) == at { // one sign: 50,5
		if whole[at] == ',' && len(whole) == at+4 && thousands.MatchString(whole[:at]) {
			return 0, false
		}
		whole, part = whole[:at], whole[at+1:]
	}
	if !wholePart.MatchString(whole) || !fraction.MatchString(part) || whole+part == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat("0"+grouping.Replace(whole)+"."+part+"0", 64)
	return v, err == nil
}
