package migrate

import (
	"regexp"
	"strings"
	"testing"
)

// A user name in Dunvex has Latin letters, digits and - _ . only, and people
// name their users in their own script: the name must still be readable.
func TestLatin(t *testing.T) {
	for in, want := range map[string]string{
		// already a Dunvex name: not touched
		"ali_reza": "ali_reza", "office-laptop": "office-laptop", "20260001": "20260001", "__x..y--": "__x..y--",
		// spaces and signs
		"Reza Karimi": "Reza_Karimi", "  nima  ": "nima", "ali (2)": "ali_2", "a  b": "a_b",
		// Persian
		"بهرام کاوه":       "Bahram_Kaveh",
		"مریم ۲":           "Maryam_2",
		"🌟 سارا":           "Sara",
		"رضا":              "Reza",
		"محمدرضا حسینی":    "Mohammadreza_Hosseini",
		"امیرحسین کریمیان": "Amirhossein_Karimian",
		"حسن‌زاده":         "Hassanzadeh",
		"حسن زاده":         "Hassan_Zadeh",
		"عبدالله":          "Abdollah",
		"سید محمد موسوی":   "Seyed_Mohammad_Mousavi",
		"آرش":              "Arash",
		"ارش":              "Arash", // آ is often typed as ا
		"علی2":             "Ali2",
		"علی-رضا":          "Ali-Reza",
		"vip علی":          "vip_Ali",
		"فاطمه  -  احمدی":  "Fatemeh-Ahmadi",
		"بهرامی":           "Bahrami",
		"مُحَمَّد":         "Mohammad",
		"محـــمد":          "Mohammad",
		"كيان‌مهر ٣":       "Kianmehr_3", // Arabic kaf, yeh and digit
		"‫علی‬":            "Ali",
		"شرکت پارس ۱۴۰۴":   "Sherkat_Pars_1404",
		// other scripts
		"Иван Петров": "Ivan_Petrov", "Şükrü Çağ": "Sukru_Cag", "Zoë": "Zoe", "Łukasz Żak": "Lukasz_Zak",
		// nothing that can be read: the caller finds another name
		"💎": "", "": "", "   ": "", "小明": "", "—": "",
	} {
		if got := Latin(in); got != want {
			t.Errorf("Latin(%q) = %q, want %q", in, got, want)
		}
	}
}

// A word the list of names does not have is read letter by letter, with the
// short vowels Persian does not write put in so it can be said.
func TestLatinUnknownWords(t *testing.T) {
	word := regexp.MustCompile(`^[A-Z][a-z]+$`)
	clump := regexp.MustCompile(`(?i)[bcdfgjklmnpqrstvwxz]{5}`)
	for _, in := range []string{"کرمشی", "بلوند", "زیبک", "نیاک", "ورزنه", "اوستا", "ایلقار", "شبستر", "خشتچی", "ئاسو", "عجبشیر"} {
		if got := Latin(in); !word.MatchString(got) || clump.MatchString(got) {
			t.Errorf("Latin(%q) = %q: nobody can say it", in, got)
		}
	}
	for in, want := range map[string]string{"کرمشی": "Karmashi", "ساخن": "Sakhen", "زیبک": "Zibk", "نیاک": "Niak", "ورزنه": "Varzaneh", "اوستا": "Usta"} {
		if got := Latin(in); got != want {
			t.Errorf("Latin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLatinIsAlwaysAName(t *testing.T) {
	ok := regexp.MustCompile(`^[A-Za-z0-9._-]{0,48}$`)
	for _, in := range []string{
		"مشتری خیلی خیلی قدیمی با یک نام بسیار بلند برای آزمایش کوتاه شدن نام کاربر",
		strings.Repeat("ش", 400), strings.Repeat("a", 60), strings.Repeat("ab ", 40), strings.Repeat("_", 60),
		"user@example.com", "a/b\\c", "../../etc/passwd", "x\ny\tz", "\x00\x01", "ععع", "وووو", "ییی", "ههه", "ءئؤأإ", "\xff\xfe",
		"ჯონი", "Ωmega", "मोहन", "မောင်",
	} {
		got := Latin(in)
		if !ok.MatchString(got) {
			t.Errorf("Latin(%q) = %q: not a Dunvex name", in, got)
		}
		if again := Latin(got); again != got {
			t.Errorf("Latin(%q) = %q, and that again is %q", in, got, again)
		}
	}
	long := Latin("مشتری خیلی خیلی قدیمی با یک نام بسیار بلند برای آزمایش کوتاه شدن نام کاربر")
	if len(long) < 30 || strings.HasSuffix(long, "_") || !strings.HasPrefix(long, "Moshtari_") {
		t.Errorf("a long name is cut where a word ends: %q", long)
	}
}
