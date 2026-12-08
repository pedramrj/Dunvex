package i18n

import (
	"strconv"
	"strings"
)

// zero is the digit zero of each numbering system; the other nine follow it.
var zero = map[string]rune{"latn": '0', "arabext": '۰', "arab": '٠', "mymr": '၀'}

// seps is each language's group and decimal separators (CLDR).
var seps = map[string][2]string{
	"fa": {"٬", "٫"},
	"ar": {"٬", "٫"},
	"en": {",", "."},
	"zh": {",", "."},
	"ru": {"\u00a0", ","},
	"tr": {".", ","},
	"ur": {",", "."},
	"my": {",", "."},
	"tk": {"\u00a0", ","},
}

func (l Lang) seps() (group, dec string) {
	if s, ok := seps[l.Code]; ok {
		return s[0], s[1]
	}
	return ",", "."
}

// Digits writes the ASCII digits of s in the language's own digits and
// leaves everything else as it is.
func (l Lang) Digits(s string) string {
	z, ok := zero[l.Numerals]
	if !ok || z == '0' {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(z + (r - '0'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Num writes an ASCII number ("1234.5") in the language: its digits and its
// decimal sign, without grouping.
func (l Lang) Num(s string) string {
	_, dec := l.seps()
	if dec != "." {
		s = strings.Replace(s, ".", dec, 1)
	}
	return l.Digits(s)
}

// Int is a whole number with the language's grouping: 1,234,567 / ۱٬۲۳۴٬۵۶۷.
func (l Lang) Int(v int64) string {
	return l.group(strconv.FormatInt(v, 10), "")
}

// Float is v with at most maxDigits decimals (trailing zeros dropped) and
// grouping.
func (l Lang) Float(v float64, maxDigits int) string {
	s := strconv.FormatFloat(v, 'f', maxDigits, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	whole, frac, _ := strings.Cut(s, ".")
	return l.group(whole, frac)
}

// Fixed is v with exactly digits decimals, grouped (money: 12.50).
func (l Lang) Fixed(v float64, digits int) string {
	whole, frac, _ := strings.Cut(strconv.FormatFloat(v, 'f', digits, 64), ".")
	return l.group(whole, frac)
}

func (l Lang) group(whole, frac string) string {
	group, dec := l.seps()
	neg := strings.HasPrefix(whole, "-")
	whole = strings.TrimPrefix(whole, "-")
	var b strings.Builder
	if neg {
		b.WriteString(l.minus())
	}
	head := len(whole) % 3
	if head > 0 {
		b.WriteString(whole[:head])
	}
	for i := head; i < len(whole); i += 3 {
		if i > 0 {
			b.WriteString(group)
		}
		b.WriteString(whole[i : i+3])
	}
	if frac != "" {
		b.WriteString(dec)
		b.WriteString(frac)
	}
	return l.Digits(b.String())
}

// minus is the sign of a negative number, with the mark that keeps it on the
// number's left inside right-to-left text.
func (l Lang) minus() string {
	switch l.Code {
	case "fa":
		return "\u200e\u2212"
	case "ar":
		return "\u061c-"
	case "ur":
		return "\u200e-"
	}
	return "-"
}

// Percent is v percent in the language's way: 25%, ۲۵٪, %25, 25 %.
func (l Lang) Percent(v float64, maxDigits int) string {
	n := l.Float(v, maxDigits)
	switch l.Code {
	case "fa":
		return n + "٪"
	case "ar":
		return n + "٪\u061c"
	case "tr":
		return "%" + n
	case "ru", "tk":
		return n + "\u00a0%"
	}
	return n + "%"
}

// byteUnits is each language's B, KB, MB, GB, TB.
var byteUnits = map[string][]string{
	"fa": {"بایت", "کیلوبایت", "مگابایت", "گیگ", "ترابایت"},
	"ar": {"بايت", "كيلوبايت", "ميغابايت", "غيغابايت", "تيرابايت"},
	"ru": {"Б", "КБ", "МБ", "ГБ", "ТБ"},
}

// ByteUnits are the language's B, KB, MB, GB and TB.
func (l Lang) ByteUnits() []string {
	if u, ok := byteUnits[l.Code]; ok {
		return u
	}
	return []string{"B", "KB", "MB", "GB", "TB"}
}

// DigitSet is the language's ten digits, zero first, for a page's own
// script to write numbers with.
func (l Lang) DigitSet() string { return l.Digits("0123456789") }

// Decimal is the language's decimal sign.
func (l Lang) Decimal() string {
	_, d := l.seps()
	return d
}

// Bytes is "26.4 GB" in the language: one decimal below 100, none above.
func (l Lang) Bytes(b int64) string {
	units := l.ByteUnits()
	v, i := float64(b), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if v >= 100 || i == 0 {
		s = strconv.FormatFloat(v, 'f', 0, 64)
	}
	return l.Num(strings.TrimSuffix(s, ".0")) + " " + units[i]
}

// dataUnits is each language's MB and GB for amounts of data on sale.
var dataUnits = map[string][2]string{
	"fa": {"مگ", "گیگ"},
	"ar": {"ميغابايت", "غيغابايت"},
	"ru": {"МБ", "ГБ"},
}

// Data is a plan's or a gift's amount of data in plain words ("50 GB"), in
// megabytes below one gigabyte, with at most two decimals.
func (l Lang) Data(b int64) string {
	u, ok := dataUnits[l.Code]
	if !ok {
		u = [2]string{"MB", "GB"}
	}
	v, unit := float64(b)/(1<<30), u[1]
	if v < 1 {
		v, unit = float64(b)/(1<<20), u[0]
	}
	s := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
	return l.Num(s) + " " + unit
}
