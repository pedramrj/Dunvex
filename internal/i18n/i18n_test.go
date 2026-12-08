package i18n

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRegistry(t *testing.T) {
	seen := map[string]bool{}
	for _, l := range All {
		if seen[l.Code] {
			t.Errorf("%s listed twice", l.Code)
		}
		seen[l.Code] = true
		if l.Name == "" || l.English == "" || l.Tag == "" || len(l.Calendars) == 0 {
			t.Errorf("%s is missing its name, tag or calendars", l.Code)
		}
		if _, ok := zero[l.Numerals]; !ok {
			t.Errorf("%s: unknown numbering system %q", l.Code, l.Numerals)
		}
		if _, ok := seps[l.Code]; !ok {
			t.Errorf("%s has no separators", l.Code)
		}
		if l.Code != "zh" && l.Code != "en" {
			if _, ok := gregorianMonths[l.Code]; !ok {
				t.Errorf("%s has no month names", l.Code)
			}
		}
		if _, ok := ago[l.Code]; !ok && l.Code != "ar" {
			t.Errorf("%s has no 'ago' words", l.Code)
		}
		if l.Reviewed && l.Wave > 0 {
			t.Errorf("%s is marked reviewed: record who reviewed it in docs/LANGUAGES.md first", l.Code)
		}
	}
	if !seen[Source] || !seen[Original] {
		t.Fatal("English and Persian must stay in the list")
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"fa": "fa", "FA-ir": "fa", "prs": "fa", "en_US": "en", "zh": "zh", "zh-CN": "zh", "zh-Hans-SG": "zh",
		"zh-TW": "", "zh-Hant": "", "zh-HK": "", "ar-EG": "ar", "ru": "ru", "tr-TR": "tr", "ur-PK": "ur",
		"my": "my", "tk": "tk", "de": "", "": "", "x-klingon": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"de-DE,de;q=0.9,ru;q=0.8,en;q=0.7": "ru",
		"zh-TW,zh;q=0.8,en;q=0.5":          "zh",
		"zh-TW,en;q=0.5":                   "en",
		"en;q=0.2, ar;q=0.9":               "ar",
		"de, fr":                           "",
		"fa;q=0":                           "",
	} {
		if got := FromAccept(in); got != want {
			t.Errorf("FromAccept(%q) = %q, want %q", in, got, want)
		}
	}
	for cc, want := range map[string]string{"IR": "fa", "ir": "fa", "CN": "zh", "RU": "ru", "EG": "ar", "TR": "tr", "PK": "ur", "MM": "my", "TM": "tk", "DE": "en", "": "en"} {
		if got := ForCountry(cc); got != want {
			t.Errorf("ForCountry(%q) = %q, want %q", cc, got, want)
		}
	}
	if MustGet("xx").Code != Source || MustGet("ar-SA").Code != "ar" {
		t.Error("MustGet does not fall back to English")
	}
}

// The expected strings below are what Node's Intl (ICU 78, CLDR 48) writes,
// so the server's pages and the panel show the same numbers.
func TestNumbers(t *testing.T) {
	for code, want := range map[string][5]string{
		"fa": {"۱٬۲۳۴٬۵۶۷", "۱٬۲۳۴", "۱۲٬۳۴۵٫۵", "۲۵٫۵٪", "‎−۱٬۲۳۴٫۵۰"},
		"en": {"1,234,567", "1,234", "12,345.5", "25.5%", "-1,234.50"},
		"zh": {"1,234,567", "1,234", "12,345.5", "25.5%", "-1,234.50"},
		"ru": {"1 234 567", "1 234", "12 345,5", "25,5 %", "-1 234,50"},
		"ar": {"١٬٢٣٤٬٥٦٧", "١٬٢٣٤", "١٢٬٣٤٥٫٥", "٢٥٫٥٪؜", "؜-١٬٢٣٤٫٥٠"},
		"tr": {"1.234.567", "1.234", "12.345,5", "%25,5", "-1.234,50"},
		"ur": {"1,234,567", "1,234", "12,345.5", "25.5%", "‎-1,234.50"},
		"my": {"၁,၂၃၄,၅၆၇", "၁,၂၃၄", "၁၂,၃၄၅.၅", "၂၅.၅%", "-၁,၂၃၄.၅၀"},
		"tk": {"1 234 567", "1 234", "12 345,5", "25,5 %", "-1 234,50"},
	} {
		l := MustGet(code)
		got := [5]string{l.Int(1234567), l.Int(1234), l.Float(12345.5, 2), l.Percent(25.5, 1), l.Fixed(-1234.5, 2)}
		if got != want {
			t.Errorf("%s numbers = %q, want %q", code, got, want)
		}
	}
	en, fa := MustGet("en"), MustGet("fa")
	if en.Int(999) != "999" || en.Int(0) != "0" || fa.Num("26.4") != "۲۶٫۴" {
		t.Error("small numbers")
	}
	// the subscription page's sizes, as they were before the other languages
	for _, c := range []struct {
		b      int64
		en, fa string
	}{
		{512, "512 B", "۵۱۲ بایت"},
		{26*1<<30 + 400<<20, "26.4 GB", "۲۶٫۴ گیگ"},
		{150 << 30, "150 GB", "۱۵۰ گیگ"},
		{3 << 40, "3 TB", "۳ ترابایت"},
	} {
		if got := en.Bytes(c.b); got != c.en {
			t.Errorf("en.Bytes(%d) = %q, want %q", c.b, got, c.en)
		}
		if got := fa.Bytes(c.b); got != c.fa {
			t.Errorf("fa.Bytes(%d) = %q, want %q", c.b, got, c.fa)
		}
	}
	if got := MustGet("ru").Bytes(26*1<<30 + 400<<20); got != "26,4 ГБ" {
		t.Errorf("ru.Bytes = %q", got)
	}
	if got := en.Data(50 << 30); got != "50 GB" {
		t.Errorf("Data = %q", got)
	}
	if got := en.Data(512 << 20); got != "512 MB" {
		t.Errorf("Data = %q", got)
	}
	if got := fa.Data(1536 << 20); got != "۱٫۵ گیگ" {
		t.Errorf("fa.Data = %q", got)
	}
}

func TestDates(t *testing.T) {
	days := []time.Time{
		time.Date(2026, 12, 8, 15, 4, 0, 0, time.UTC),
		time.Date(2027, 3, 21, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 29, 23, 59, 0, 0, time.UTC),
		time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC),
	}
	for _, c := range []struct {
		code, cal string
		want      [4]string
	}{
		{"fa", Persian, [4]string{"۱۷ آذر ۱۴۰۵", "۱ فروردین ۱۴۰۶", "۱۰ اسفند ۱۴۰۲", "۱۲ دی ۱۴۰۳"}},
		{"fa", Gregory, [4]string{"۸ دسامبر ۲۰۲۶", "۲۱ مارس ۲۰۲۷", "۲۹ فوریهٔ ۲۰۲۴", "۱ ژانویهٔ ۲۰۲۵"}},
		{"en", Gregory, [4]string{"8 Dec 2026", "21 Mar 2027", "29 Feb 2024", "1 Jan 2025"}},
		{"zh", Gregory, [4]string{"2026年12月8日", "2027年3月21日", "2024年2月29日", "2025年1月1日"}},
		{"ru", Gregory, [4]string{"8 декабря 2026 г.", "21 марта 2027 г.", "29 февраля 2024 г.", "1 января 2025 г."}},
		{"ar", Gregory, [4]string{"٨ ديسمبر ٢٠٢٦", "٢١ مارس ٢٠٢٧", "٢٩ فبراير ٢٠٢٤", "١ يناير ٢٠٢٥"}},
		{"ar", Hijri, [4]string{"٢٧ جمادى الآخرة ١٤٤٨ هـ", "١٢ شوال ١٤٤٨ هـ", "١٩ شعبان ١٤٤٥ هـ", "١ رجب ١٤٤٦ هـ"}},
		{"tr", Gregory, [4]string{"8 Aralık 2026", "21 Mart 2027", "29 Şubat 2024", "1 Ocak 2025"}},
		{"ur", Gregory, [4]string{"8 دسمبر، 2026", "21 مارچ، 2027", "29 فروری، 2024", "1 جنوری، 2025"}},
		{"my", Gregory, [4]string{"၂၀၂၆ ဒီဇင်ဘာ ၈", "၂၀၂၇ မတ် ၂၁", "၂၀၂၄ ဖေဖော်ဝါရီ ၂၉", "၂၀၂၅ ဇန်နဝါရီ ၁"}},
		{"tk", Gregory, [4]string{"8 dekabr 2026", "21 mart 2027", "29 fewral 2024", "1 ýanwar 2025"}},
	} {
		l := MustGet(c.code)
		for i, d := range days {
			if got := l.Date(d, c.cal); got != c.want[i] {
				t.Errorf("%s %s Date(%s) = %q, want %q", c.code, c.cal, d.Format("2006-01-02"), got, c.want[i])
			}
		}
	}
	// a calendar the language does not use falls back to its own
	if got := MustGet("en").Date(days[0], Persian); got != "8 Dec 2026" {
		t.Errorf("en with the Persian calendar = %q", got)
	}
	if got := MustGet("fa").Date(days[0], ""); got != "۱۷ آذر ۱۴۰۵" {
		t.Errorf("fa default calendar = %q", got)
	}
	if got := MustGet("fa").DateTime(days[0], Persian); got != "۱۷ آذر ۱۴۰۵، ۱۵:۰۴" {
		t.Errorf("fa DateTime = %q", got)
	}
}

// TestCalendars checks the Persian and Hijri conversions against the dates the
// browsers' Intl writes (testdata/calendars.txt, from Node's ICU): one day in
// every 61 from 1930 to 2090, every Nowruz from 1990 to 2070, and the edges of
// every Hijri month from 2025 to 2028.
func TestCalendars(t *testing.T) {
	f, err := os.Open("testdata/calendars.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		var date, persian, hijri string
		if _, err := fmt.Sscan(line, &date, &persian, &hijri); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Fatal(err)
		}
		if y, m, dd := Jalali(d); fmt.Sprintf("%d-%d-%d", y, m, dd) != persian {
			t.Errorf("Jalali(%s) = %d-%d-%d, want %s", date, y, m, dd, persian)
		}
		if y, m, dd := HijriCivil(d); fmt.Sprintf("%d-%d-%d", y, m, dd) != hijri {
			t.Errorf("HijriCivil(%s) = %d-%d-%d, want %s", date, y, m, dd, hijri)
		}
		n++
	}
	if n < 1000 {
		t.Fatalf("only %d fixture dates", n)
	}
}

func TestAgo(t *testing.T) {
	for _, c := range []struct {
		code string
		sec  int64
		want string
	}{
		{"en", 10, "just now"}, {"en", 300, "5 min ago"}, {"en", 7200, "2 h ago"},
		{"fa", 10, "همین حالا"}, {"fa", 300, "۵ دقیقه پیش"}, {"fa", 7200, "۲ ساعت پیش"},
		{"zh", 300, "5分钟前"}, {"ru", 300, "5 мин. назад"}, {"tr", 7200, "2 sa. önce"},
		{"ar", 10, "الآن"}, {"ar", 60, "قبل دقيقة"}, {"ar", 120, "قبل دقيقتين"}, {"ar", 300, "قبل ٥ دقائق"},
		{"ar", 660, "قبل ١١ دقيقة"}, {"ar", 3600, "قبل ساعة"}, {"ar", 10 * 3600, "قبل ١٠ ساعات"},
		{"ar", 102 * 3600, "قبل ١٠٢ ساعة"}, {"ur", 3600, "1 گھنٹہ پہلے"}, {"ur", 7200, "2 گھنٹے پہلے"},
		{"my", 300, "ပြီးခဲ့သည့် ၅ မိနစ်"}, {"tk", 300, "5 min. öň"},
	} {
		if got := MustGet(c.code).Ago(c.sec); got != c.want {
			t.Errorf("%s.Ago(%d) = %q, want %q", c.code, c.sec, got, c.want)
		}
	}
}

func TestZones(t *testing.T) {
	if Location("Asia/Tehran").String() != "Asia/Tehran" || Location("") != time.UTC || Location("Mars/Olympus") != time.UTC {
		t.Error("Location")
	}
	for name, ok := range map[string]bool{"Asia/Tehran": true, "Europe/Moscow": true, "UTC": true, "": true, "Mars/Olympus": false, "../etc/passwd": false, "Asia/Tehran ": false} {
		if ValidZone(name) != ok {
			t.Errorf("ValidZone(%q) != %v", name, ok)
		}
	}
	// Tehran has kept +03:30 all year since 2022
	if _, off := time.Date(2026, 7, 1, 0, 0, 0, 0, Location("Asia/Tehran")).Zone(); off != 3*3600+1800 {
		t.Errorf("Tehran offset %d", off)
	}
}
