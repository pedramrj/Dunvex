package i18n

// Persian is written without the hamza everywhere in this project: «شبکه ما»
// (not «شبکهٔ ما»), «تایید», «جزییات», «سوال». The test reads every text file
// of the project: the panel, the users' pages, the bot, the app and the
// documents. Arabic and Urdu keep theirs. To rewrite what it finds:
//
//	go test ./internal/i18n -run TestPersianHasNoHamza -fix

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var fixSpelling = flag.Bool("fix", false, "rewrite the Persian words that have a hamza")

// hamzas are the letters with a hamza, and the ی after a half space that
// some write in its place («همه‌ی»).
var hamzas = []string{"\u0621", "\u0623", "\u0624", "\u0625", "\u0626", "\u0654", "\u0655", "\u06C0", "\u06C2", "\u06D3", "\u0647\u200C\u06CC"}

func hasHamza(s string) bool {
	return slices.ContainsFunc(hamzas, func(h string) bool { return strings.Contains(s, h) })
}

var (
	// a run of text: quotes, table cells and tags end it
	runRe  = regexp.MustCompile("[^\"'`|<>]+")
	wordRe = regexp.MustCompile("[\u0600-\u060B\u060D-\u061A\u061C-\u061E\u0620-\u06D3\u06D5-\u06FF\u200C]+")
	// the language a line, or the lines after it, are in: "ar": …, const fa = {
	keyRe     = regexp.MustCompile(`["']?\b(fa|en|zh|ru|ar|tr|ur|my|tk)["']?\s*:`)
	sectionRe = regexp.MustCompile(`^\s*(?:(?:export |static )?(?:const|final|var)\b.*\b_?(fa|en|zh|ru|ar|tr|ur|my|tk)\b.*=|["']?(fa|en|zh|ru|ar|tr|ur|my|tk)["']?\s*:)[^{]*\{\s*$`)
	// files of one other language that uses the Arabic script
	arabicFile = regexp.MustCompile(`(^|[/_.-])(ar|ur)([/_.-]|$)`)
	textFile   = regexp.MustCompile(`\.(go|tsx?|m?js|cjs|css|html|dart|md|ya?ml|json|svg|sh|py|txt|xml|desktop|iss|arb)$`)
)

// instead are the words that read badly with the hamza only taken off.
var instead = strings.NewReplacer("ائو", "او", "بمبئی", "مومبای", "برونئی", "برونای", "ژوئن", "جون", "ژوئیه", "جولای",
	"نیکاراگوئه", "نیکاراگوا", "پاراگوئه", "پاراگوای", "اروگوئه", "اروگوای", "نیوئه", "نیووی")

// plain takes the hamza off any other word.
var plain = strings.NewReplacer("\u06C0", "ه", "أ", "ا", "ؤ", "و", "ئ", "ی", "ء", "", "\u0654", "")

// rephrase are the words that need another one in their place, by hand.
var rephrase = regexp.MustCompile("مطمئن|مسئول|سوء|شیء|جزء")

// foreign finds Arabic and Urdu by the letters Persian does not have, and by
// the أ and إ that no Persian word begins with.
var foreign = regexp.MustCompile("[يكةىٹڈڑںےہھۂۓ]|إ|(?:^|[^\u0600-\u06FF])[وفبل]?(?:ال)?أ")

func TestPersianHasNoHamza(t *testing.T) {
	const root = "../.."
	// these read names the way people type them
	skip := map[string]bool{"internal/migrate/latin.go": true, "internal/migrate/latin_test.go": true, "internal/i18n/spelling_test.go": true}
	total := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch name := d.Name(); {
			case rel == ".", name == ".github":
			case name[0] == '.', name == "node_modules", name == "dist", name == "build", name == "testdata": // what tools keep here is no text of ours
				return filepath.SkipDir
			}
			return nil
		}
		if skip[rel] || !textFile.MatchString(rel) || arabicFile.MatchString(rel) || !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !hasHamza(string(b)) {
			return nil
		}
		lines, section, changed := strings.Split(string(b), "\n"), "", false
		for i, line := range lines {
			if m := sectionRe.FindStringSubmatch(line); m != nil {
				section = m[1] + m[2]
			}
			if !hasHamza(line) {
				continue
			}
			out, words := withoutHamza(line, section)
			for _, w := range words {
				byHand := rephrase.MatchString(w)
				if *fixSpelling && !byHand {
					continue
				}
				if total++; byHand {
					t.Errorf("%s:%d: «%s» has a hamza: put another word in its place", rel, i+1, w)
				} else if total <= 40 {
					t.Errorf("%s:%d: «%s» has a hamza", rel, i+1, w)
				}
			}
			if out != line {
				lines[i], changed = out, true
			}
		}
		if changed && *fixSpelling {
			return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if total > 40 {
		t.Errorf("%d words in all; -fix rewrites them", total)
	}
}

// withoutHamza is the line with its Persian written without the hamza, and
// the words that had one.
func withoutHamza(line, section string) (string, []string) {
	var words []string
	var b strings.Builder
	end := 0
	for _, at := range runRe.FindAllStringIndex(line, -1) {
		run := line[at[0]:at[1]]
		b.WriteString(line[end:at[0]])
		end = at[1]
		if !hasHamza(run) {
			b.WriteString(run)
			continue
		}
		lang := section
		if keys := keyRe.FindAllStringSubmatch(line[:at[0]], -1); keys != nil {
			lang = keys[len(keys)-1][1]
		}
		if lang == "ar" || lang == "ur" || foreign.MatchString(run) {
			b.WriteString(run)
			continue
		}
		b.WriteString(wordRe.ReplaceAllStringFunc(run, func(w string) string {
			out := strings.TrimSuffix(w, "\u200C\u06CC")
			if !strings.HasSuffix(out, "ه") {
				out = w
			}
			if !rephrase.MatchString(w) {
				out = plain.Replace(instead.Replace(out))
			}
			if out != w || rephrase.MatchString(w) {
				words = append(words, w)
			}
			return out
		}))
	}
	b.WriteString(line[end:])
	return b.String(), words
}

func TestWithoutHamza(t *testing.T) {
	for in, want := range map[string]string{
		`"شبکهٔ ایرانسل، همه‌ی نسخه‌ها"`:          `"شبکه ایرانسل، همه نسخه‌ها"`,
		`"تأییدشده؛ جزئیات و ارائه‌دهنده‌ها"`:     `"تاییدشده؛ جزییات و ارایه‌دهنده‌ها"`,
		`"لطفاً شبکهٔ خود را"`:                    `"لطفاً شبکه خود را"`,
		`"خانه‌یی"`:                               `"خانه‌یی"`,
		`"fa": "سؤال", "ar": "سؤال"`:              `"fa": "سوال", "ar": "سؤال"`,
		`"ur": {"جنوری", "مئی"}`:                  `"ur": {"جنوری", "مئی"}`,
		`| Settings | الإعدادات | تنظیمات همهٔ |`: `| Settings | الإعدادات | تنظیمات همه |`,
		`"ماکائو", "سوئیس", "اسرائیل"`:            `"ماکاو", "سوییس", "اسراییل"`,
	} {
		if got, _ := withoutHamza(in, ""); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
}
