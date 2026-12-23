package util

import (
	"regexp"
	"strconv"
	"strings"
)

// LatinDigits writes the digits of any keyboard as 0 to 9: Persian, Arabic and
// Burmese ones, and the full width of a Chinese one.
func LatinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		for _, zero := range [...]rune{'۰', '٠', '၀', '０'} {
			if zero <= r && r <= zero+9 {
				return '0' + r - zero
			}
		}
		return r
	}, s)
}

var (
	decimalSigns  = strings.NewReplacer("٫", ".", "/", ".", "،", ",") // Windows in Persian writes 50/5
	groupedNumber = regexp.MustCompile(`^[1-9]\d{0,2}([,٬]\d{3})+(\.\d*)?$`)
	plainNumber   = regexp.MustCompile(`^(\d+\.?\d*|\.\d+)$`)
)

// ReadNumber reads a number, zero or more, that somebody typed on any keyboard:
// 50, ۵۰, 50.5, 50,5 or 1,500. It is false for anything else, nothing at all
// included: 0 is "no limit" in many places, so nobody may take it for one.
func ReadNumber(s string) (float64, bool) {
	s = decimalSigns.Replace(LatinDigits(strings.TrimSpace(s)))
	if groupedNumber.MatchString(s) {
		s = strings.NewReplacer(",", "", "٬", "").Replace(s)
	} else if strings.Count(s, ",") == 1 {
		s = strings.Replace(s, ",", ".", 1)
	}
	if !plainNumber.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}
