package i18n

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // every IANA zone, also on hosts without a zoneinfo database
)

// gregorianMonths is each language's month names as its dates write them (the
// genitive in Russian, the ezafe in Persian). English keeps the short names of "2 Jan 2006".
var gregorianMonths = map[string][]string{
	"en": {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
	"fa": {"ژانویهٔ", "فوریهٔ", "مارس", "آوریل", "مهٔ", "ژوئن", "ژوئیهٔ", "اوت", "سپتامبر", "اکتبر", "نوامبر", "دسامبر"},
	"ru": {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	"ar": {"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"},
	"tr": {"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"},
	"ur": {"جنوری", "فروری", "مارچ", "اپریل", "مئی", "جون", "جولائی", "اگست", "ستمبر", "اکتوبر", "نومبر", "دسمبر"},
	"my": {"ဇန်နဝါရီ", "ဖေဖော်ဝါရီ", "မတ်", "ဧပြီ", "မေ", "ဇွန်", "ဇူလိုင်", "ဩဂုတ်", "စက်တင်ဘာ", "အောက်တိုဘာ", "နိုဝင်ဘာ", "ဒီဇင်ဘာ"},
	"tk": {"ýanwar", "fewral", "mart", "aprel", "maý", "iýun", "iýul", "awgust", "sentýabr", "oktýabr", "noýabr", "dekabr"},
}

// PersianMonths are the months of the Persian (Solar Hijri) calendar.
var PersianMonths = []string{"فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند"}

// hijriMonths are the months of the Hijri calendar, as Arabic writes them.
var hijriMonths = []string{"محرم", "صفر", "ربيع الأول", "ربيع الآخر", "جمادى الأولى", "جمادى الآخرة", "رجب", "شعبان", "رمضان", "شوال", "ذو القعدة", "ذو الحجة"}

// Date is the day t falls on (in t's own time zone), written the language's
// way in the calendar cal, or in the language's default calendar when it has
// no cal: "8 Dec 2026", "۱۷ آذر ۱۴۰۵", "2026年12月8日", "٢٧ جمادى الآخرة ١٤٤٨ هـ".
// The formats are CLDR's, the ones the browsers write with Intl.
func (l Lang) Date(t time.Time, cal string) string {
	n := func(v int) string { return l.Digits(strconv.Itoa(v)) }
	switch l.Calendar(cal) {
	case Persian:
		y, m, d := Jalali(t)
		return n(d) + " " + PersianMonths[m-1] + " " + n(y)
	case Hijri:
		y, m, d := HijriCivil(t)
		return n(d) + " " + hijriMonths[m-1] + " " + n(y) + " هـ"
	}
	y, mo, d := t.Date()
	if l.Code == "zh" {
		return strconv.Itoa(y) + "年" + strconv.Itoa(int(mo)) + "月" + strconv.Itoa(d) + "日"
	}
	months, ok := gregorianMonths[l.Code]
	if !ok {
		months = gregorianMonths[Source]
	}
	m := months[mo-1]
	switch l.Code {
	case "my":
		return n(y) + " " + m + " " + n(d)
	case "ru":
		return n(d) + " " + m + " " + n(y) + " г."
	case "ur":
		return n(d) + " " + m + "، " + n(y)
	}
	return n(d) + " " + m + " " + n(y)
}

// Clock is t's hour and minute on a 24-hour clock, in the language's digits.
func (l Lang) Clock(t time.Time) string { return l.Digits(t.Format("15:04")) }

// DateTime is Date followed by Clock, joined the language's way.
func (l Lang) DateTime(t time.Time, cal string) string {
	sep := ", "
	switch l.Code {
	case "fa", "ar", "ur":
		sep = "، "
	case "zh", "my":
		sep = " "
	}
	return l.Date(t, cal) + sep + l.Clock(t)
}

// Weekdays are the initials under a week's bars, Sunday first (CLDR's narrow
// names; Urdu's are the first letters of its day names).
func (l Lang) Weekdays() []string {
	switch l.Code {
	case "fa":
		return []string{"ی", "د", "س", "چ", "پ", "ج", "ش"}
	case "zh":
		return []string{"日", "一", "二", "三", "四", "五", "六"}
	case "ru":
		return []string{"В", "П", "В", "С", "Ч", "П", "С"}
	case "ar":
		return []string{"ح", "ن", "ث", "ر", "خ", "ج", "س"}
	case "tr":
		return []string{"P", "P", "S", "Ç", "P", "C", "C"}
	case "ur":
		return []string{"ا", "پ", "م", "ب", "ج", "ج", "ہ"}
	case "my":
		return []string{"တ", "တ", "အ", "ဗ", "က", "သ", "စ"}
	case "tk":
		return []string{"Ý", "D", "S", "Ç", "P", "A", "Ş"}
	}
	return []string{"S", "M", "T", "W", "T", "F", "S"}
}

// ago is each language's "just now", "{n} minutes ago" and "{n} hours ago".
var ago = map[string][3]string{
	"en": {"just now", "{n} min ago", "{n} h ago"},
	"fa": {"همین حالا", "{n} دقیقه پیش", "{n} ساعت پیش"},
	"zh": {"刚刚", "{n}分钟前", "{n}小时前"},
	"ru": {"только что", "{n} мин. назад", "{n} ч назад"},
	"tr": {"az önce", "{n} dk. önce", "{n} sa. önce"},
	"ur": {"ابھی", "{n} منٹ پہلے", "{n} گھنٹے پہلے"},
	"my": {"ယခု", "ပြီးခဲ့သည့် {n} မိနစ်", "ပြီးခဲ့သည့် {n} နာရီ"},
	"tk": {"häzir", "{n} min. öň", "{n} sag. öň"},
}

// Ago is how long ago something was seen: just now, minutes, or hours.
func (l Lang) Ago(sec int64) string {
	if l.Code == "ar" {
		return arabicAgo(sec, l)
	}
	f, ok := ago[l.Code]
	if !ok {
		f = ago[Source]
	}
	switch {
	case sec < 60:
		return f[0]
	case sec < 3600:
		return strings.Replace(f[1], "{n}", l.Digits(strconv.FormatInt(sec/60, 10)), 1)
	}
	h := sec / 3600
	if l.Code == "ur" && h == 1 {
		return l.Digits("1") + " گھنٹہ پہلے"
	}
	return strings.Replace(f[2], "{n}", l.Digits(strconv.FormatInt(h, 10)), 1)
}

// arabicAgo follows Arabic's number agreement: one and two take the noun's
// own singular and dual, three to ten its plural, the rest its singular.
func arabicAgo(sec int64, l Lang) string {
	if sec < 60 {
		return "الآن"
	}
	v, forms := sec/60, [4]string{"دقيقة", "دقيقتين", "دقائق", "دقيقة"}
	if sec >= 3600 {
		v, forms = sec/3600, [4]string{"ساعة", "ساعتين", "ساعات", "ساعة"}
	}
	switch r := v % 100; {
	case v == 1:
		return "قبل " + forms[0]
	case v == 2:
		return "قبل " + forms[1]
	case r >= 3 && r <= 10:
		return "قبل " + l.Digits(strconv.FormatInt(v, 10)) + " " + forms[2]
	}
	return "قبل " + l.Digits(strconv.FormatInt(v, 10)) + " " + forms[3]
}

// Jalali converts t's date to the Persian (Solar Hijri) calendar with the
// 33-year arithmetic rule, the one the browsers' "persian" calendar follows
// for every year a panel will show.
func Jalali(t time.Time) (jy, jm, jd int) {
	gy, gm, gd := t.Year(), int(t.Month()), t.Day()
	gdm := []int{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}
	gy2 := gy
	if gm > 2 {
		gy2 = gy + 1
	}
	days := 355666 + 365*gy + (gy2+3)/4 - (gy2+99)/100 + (gy2+399)/400 + gd + gdm[gm-1]
	jy = -1595 + 33*(days/12053)
	days %= 12053
	jy += 4 * (days / 1461)
	days %= 1461
	if days > 365 {
		jy += (days - 1) / 365
		days = (days - 1) % 365
	}
	if days < 186 {
		jm, jd = 1+days/31, 1+days%31
	} else {
		jm, jd = 7+(days-186)/30, 1+(days-186)%30
	}
	return
}

// hijriEpoch is the Julian day number of 1 Muharram AH 1 in the civil
// reckoning: Friday 16 July 622 (Julian), the epoch of the browsers'
// "islamic-civil" calendar.
const hijriEpoch = 1948440

// HijriCivil converts t's date to the tabular Hijri calendar (islamic-civil),
// the arithmetic one every browser computes the same way. Lunar sightings can
// put the observed month a day either side of it.
func HijriCivil(t time.Time) (y, m, d int) {
	days := julianDay(t) - hijriEpoch
	y = floorDiv(30*days+10646, 10631)
	m = int(math.Ceil(float64(days-29-hijriYearStart(y)) / 29.5))
	m = min(max(m, 0), 11)
	d = days - hijriMonthStart(y, m) + 1
	return y, m + 1, d
}

func hijriYearStart(y int) int { return 354*(y-1) + floorDiv(3+11*y, 30) }

func hijriMonthStart(y, m int) int {
	return int(math.Ceil(29.5*float64(m))) + hijriYearStart(y)
}

// julianDay is the Julian day number of t's date in the Gregorian calendar.
func julianDay(t time.Time) int {
	y, mo, d := t.Date()
	a := (14 - int(mo)) / 12
	yy := y + 4800 - a
	mm := int(mo) + 12*a - 3
	return d + (153*mm+2)/5 + 365*yy + yy/4 - yy/100 + yy/400 - 32045
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

var zones sync.Map

// Location is the IANA time zone called name, or UTC for an empty or unknown
// name.
func Location(name string) *time.Location {
	if name == "" || name == "UTC" {
		return time.UTC
	}
	if v, ok := zones.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	zones.Store(name, loc)
	return loc
}

// ValidZone reports whether name is an IANA time zone ("Asia/Tehran").
func ValidZone(name string) bool {
	if name == "" || name == "UTC" {
		return true
	}
	if strings.ContainsAny(name, " \\") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}
