package i18n

// The panel's texts (web/src) against this package: the same languages in
// web/src/lib/langs.ts, and every language's files in web/src/locales
// complete, with the English texts' values and markup, in their script.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

const webSrc = "../../web/src"

var entryRe = regexp.MustCompile(`^\s+"?([A-Za-z0-9_-]+)"?: ("(?:[^"\\]|\\.)*"),?\s*$`)

// objectAt reads the entries of the object literal that opens on the line
// matching start, up to the line that closes it.
func objectAt(path string, start *regexp.Regexp) ([][2]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var out [][2]string
	in, line := false, 0
	for sc.Scan() {
		line++
		s := sc.Text()
		if !in {
			in = start.MatchString(s)
			continue
		}
		if strings.HasPrefix(s, "}") {
			return out, nil
		}
		t := strings.TrimSpace(s)
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "...") {
			continue
		}
		m := entryRe.FindStringSubmatch(s)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: not one text per line: %s", path, line, t)
		}
		var v string
		if err := json.Unmarshal([]byte(m[2]), &v); err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, line, err)
		}
		out = append(out, [2]string{m[1], v})
	}
	if !in {
		return nil, fmt.Errorf("%s: no %s", path, start)
	}
	return nil, fmt.Errorf("%s: the object never closes", path)
}

// englishTexts are the panel's English texts by key, and the file each is in.
func englishTexts(t *testing.T) (map[string]string, map[string]string) {
	t.Helper()
	texts, from := map[string]string{}, map[string]string{}
	add := func(file string, list [][2]string) {
		for _, kv := range list {
			if f, ok := from[kv[0]]; ok {
				t.Errorf("the key %s is in both %s and %s: one of them never shows", kv[0], f, file)
			}
			texts[kv[0]], from[kv[0]] = kv[1], file
		}
	}
	parts, _ := filepath.Glob(filepath.Join(webSrc, "lib", "i18n-*.ts"))
	sort.Strings(parts)
	for _, p := range parts {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "i18n-"), ".ts")
		list, err := objectAt(p, regexp.MustCompile(`^export const `+name+`En\b.*\{\s*$`))
		if err != nil {
			t.Fatal(err)
		}
		add(filepath.Base(p), list)
	}
	list, err := objectAt(filepath.Join(webSrc, "lib", "i18n.tsx"), regexp.MustCompile(`^const en: Dict = \{`))
	if err != nil {
		t.Fatal(err)
	}
	add("i18n.tsx", list)
	if len(texts) < 1000 {
		t.Fatalf("only %d English texts: the reader is broken", len(texts))
	}
	return texts, from
}

// localeTexts are one language's texts from web/src/locales/<code>, and the
// problems in its files.
func localeTexts(code string) (map[string]string, []string) {
	dir := filepath.Join(webSrc, "locales", code)
	files, _ := filepath.Glob(filepath.Join(dir, "*.ts"))
	index, err := os.ReadFile(filepath.Join(dir, "index.ts"))
	if err != nil {
		return nil, []string{code + ": no " + dir + "/index.ts"}
	}
	texts, from := map[string]string{}, map[string]string{}
	var bad []string
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".ts")
		if base == "index" {
			continue
		}
		if !strings.Contains(string(index), `from "./`+base+`"`) {
			bad = append(bad, fmt.Sprintf("%s: %s.ts is not joined in index.ts", code, base))
		}
		if base == "forms" { // the texts that change with a number: TestPanelForms
			continue
		}
		list, err := objectAt(f, regexp.MustCompile(`^export default \{\s*(\} satisfies Partial<Dict>;)?$`))
		if err != nil {
			if strings.Contains(err.Error(), "never closes") { // "export default {} satisfies…": an empty part
				continue
			}
			bad = append(bad, err.Error())
			continue
		}
		for _, kv := range list {
			if f0, ok := from[kv[0]]; ok {
				bad = append(bad, fmt.Sprintf("%s: %s is in both %s and %s", code, kv[0], f0, base))
			}
			texts[kv[0]], from[kv[0]] = kv[1], base
		}
	}
	return texts, bad
}

func TestPanelTranslations(t *testing.T) {
	en, _ := englishTexts(t)
	for _, l := range All {
		if l.Code == "fa" || l.Code == "en" {
			continue
		}
		texts, bad := localeTexts(l.Code)
		for _, b := range bad {
			t.Error(b)
		}
		missing := 0
		for k, src := range en {
			v, ok := texts[k]
			if !ok {
				missing++
				continue
			}
			if p := l.CheckText(src, v); p != "" {
				t.Errorf("%s: %s: %s (%q)", l.Code, k, p, v)
			}
		}
		for k := range texts {
			if _, ok := en[k]; !ok {
				t.Errorf("%s: %s is not a text of the panel (removed, or a typo)", l.Code, k)
			}
		}
		if l.Complete && missing > 0 {
			t.Errorf("%s is marked complete but %d of %d panel texts are missing", l.Code, missing, len(en))
		}
		t.Logf("%s: %d of %d panel texts", l.Code, len(en)-missing, len(en))
	}
}

// A language's forms.ts gives texts that change with the number in them or
// before them: each is "<panel key>_<plural category>", for a category the
// language's numbers fall into, with its key's values and markup (a form for
// one exact number may leave the count out: "كل ساعتين", every two hours) and
// in the language's script.
func TestPanelForms(t *testing.T) {
	en, _ := englishTexts(t)
	found := 0
	for _, l := range All {
		f := filepath.Join(webSrc, "locales", l.Code, "forms.ts")
		if _, err := os.Stat(f); err != nil {
			continue
		}
		list, err := objectAt(f, regexp.MustCompile(`^export default {$`))
		if err != nil {
			t.Error(err)
			continue
		}
		found++
		cats := append(l.PluralForms(), "other") // other: a fraction
		for _, kv := range list {
			i := strings.LastIndex(kv[0], "_")
			if i < 0 {
				t.Errorf("%s: forms: %s has no plural category", l.Code, kv[0])
				continue
			}
			key, cat, v := kv[0][:i], kv[0][i+1:], kv[1]
			src, ok := en[key]
			switch {
			case !ok:
				t.Errorf("%s: forms: %s is not a text of the panel", l.Code, key)
				continue
			case !slices.Contains(cats, cat):
				t.Errorf("%s: forms: %s: %s numbers fall into %v, not %q", l.Code, kv[0], l.Name, cats, cat)
			case strings.TrimSpace(v) == "":
				t.Errorf("%s: forms: %s is empty", l.Code, kv[0])
			}
			if have, want := Marks(v), Marks(src); !slices.Equal(have, want) {
				// only the count may go, and only in a form for one exact number
				left := slices.DeleteFunc(slices.Clone(want), func(m string) bool { return !slices.Contains(have, m) })
				if !l.Exact(cat) || len(have) != len(left) || len(want)-len(have) > 1 {
					t.Errorf("%s: forms: %s: values or markup differ: %v in English, %v here", l.Code, kv[0], want, have)
				}
			}
			if l.Script != "Latn" {
				if share := l.ScriptShare(v); share >= 0 && share < 0.5 && len(letters(v)) > 3 {
					t.Errorf("%s: forms: %s: only %.0f%% of its letters are in the %s script", l.Code, kv[0], share*100, l.Script)
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("no language has a forms.ts: the check would pass over nothing")
	}
}

// The web's list of languages is this package's.
func TestWebLanguagesAgree(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(webSrc, "lib", "langs.ts"))
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile(`\{ code: "(\w+)", name: "([^"]+)", english: "([^"]+)", rtl: (true|false), script: "(\w+)", tag: "([\w-]+)", numerals: "(\w+)", calendars: \[([^\]]*)\], wave: (\d), complete: (true|false), reviewed: (true|false) \}`)
	rows := row.FindAllStringSubmatch(string(b), -1)
	if len(rows) != len(All) {
		t.Fatalf("langs.ts lists %d languages, i18n.All %d", len(rows), len(All))
	}
	for i, m := range rows {
		l := All[i]
		cals := strings.ReplaceAll(strings.ReplaceAll(m[8], `"`, ""), " ", "")
		got := fmt.Sprintf("%s %s %s %s %s %s %s %s %s %s %s", m[1], m[2], m[3], m[4], m[5], m[6], m[7], cals, m[9], m[10], m[11])
		want := fmt.Sprintf("%s %s %s %v %s %s %s %s %d %v %v", l.Code, l.Name, l.English, l.RTL, l.Script, l.Tag, l.Numerals,
			strings.Join(l.Calendars, ","), l.Wave, l.Complete, l.Reviewed)
		if got != want {
			t.Errorf("language %d:\n langs.ts %s\n i18n.go  %s", i, got, want)
		}
	}
}

// The checks above can fail: each kind of broken translation is caught.
func TestTranslationChecksFail(t *testing.T) {
	zh, tr := MustGet("zh"), MustGet("tr")
	for _, c := range []struct {
		l       Lang
		en, got string
	}{
		{zh, "Delete {n} users?", "删除用户？"},                  // a value lost
		{zh, "Open <b>%s</b> in the app", "在应用中打开 %s"},      // markup lost
		{zh, "Server settings", "Server settings"},          // left in English
		{zh, "Server settings", "Fuwuqi shezhi"},            // the wrong letters
		{tr, "Server settings", ""},                         // empty
		{tr, "Renew in %d days", "%s gün içinde yenileyin"}, // another verb
	} {
		if c.l.CheckText(c.en, c.got) == "" {
			t.Errorf("%s: %q passed for %q", c.l.Code, c.got, c.en)
		}
	}
	if p := zh.CheckText("Open <b>%s</b> in Hiddify", "在 Hiddify 中打开 <b>%s</b>"); p != "" {
		t.Errorf("a good translation failed: %s", p)
	}
	if p := tr.CheckText("VLESS · Reality", "VLESS · Reality"); p != "" {
		t.Errorf("names kept as they are failed: %s", p)
	}
	// an empty registry or no English must not pass quietly
	if _, err := objectAt(filepath.Join(webSrc, "lib", "langs.ts"), regexp.MustCompile(`^const en: Dict = \{`)); err == nil {
		t.Error("a file without the English texts was read as if it had them")
	}
}

// The panel joins lists as the server does (listJoins in langs.ts, joins in text.go).
func TestWebListJoins(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(webSrc, "lib", "langs.ts"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	start := strings.Index(s, "const listJoins")
	if start < 0 {
		t.Fatal("langs.ts has no listJoins")
	}
	s = s[start:]
	if end := strings.Index(s, "\n};"); end > 0 {
		s = s[:end]
	}
	row := regexp.MustCompile(`(?m)^  (\w+): \["([^"]*)", "([^"]*)", "([^"]*)"\],$`)
	got := map[string][3]string{}
	for _, m := range row.FindAllStringSubmatch(s, -1) {
		got[m[1]] = [3]string{m[2], m[3], m[4]}
	}
	if len(got) != len(All) {
		t.Errorf("langs.ts joins lists in %d languages, i18n.All has %d", len(got), len(All))
	}
	for _, l := range All {
		if got[l.Code] != joins[l.Code] {
			t.Errorf("%s: langs.ts joins with %q, text.go with %q", l.Code, got[l.Code], joins[l.Code])
		}
	}
}

// haveTexts checks that the page knows the server's words: each raw text finds its key in this list of
// errors.ts, and that has a text.
func haveTexts(t *testing.T, list string, want map[string]string) {
	t.Helper()
	texts, _ := englishTexts(t)
	b, err := os.ReadFile(webSrc + "/lib/errors.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, source, ok := strings.Cut(string(b), "\nconst "+list+": Rule[] = [\n")
	source, _, end := strings.Cut(source, "\n];")
	if !ok || !end {
		t.Fatalf("errors.ts has no list %q", list)
	}
	type rule struct {
		re  *regexp.Regexp
		key string
	}
	var rules []rule
	for _, m := range regexp.MustCompile(`(?m)^  \[/(.+)/(i?), .*?\bk: "(\w+)"`).FindAllStringSubmatch(source, -1) {
		re, err := regexp.Compile(strings.Replace("(?"+m[2]+")", "(?)", "", 1) + m[1])
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, rule{re, m[3]})
	}
	if len(rules) < 10 {
		t.Fatalf("only %d rules found: has their form changed?", len(rules))
	}
	for raw, key := range want {
		i := slices.IndexFunc(rules, func(r rule) bool { return r.re.MatchString(raw) })
		if i < 0 || rules[i].key != key || texts[key] == "" {
			t.Errorf("rule %d, want %s with a text: %s", i, key, raw)
		}
	}
}

// A refusal that a form shows in passing (a toast) is looked for in the first list only.
func TestRefusedSettingsHaveTexts(t *testing.T) {
	haveTexts(t, "anywhere", map[string]string{"the hours between two updates of a subscription are a whole number up to 8760": "errUpdateHours"})
}

// Why an update did not go through, in the words of internal/server (rollout.go, proof.go), selfupdate and release.
func TestUpdateReasonsHaveTexts(t *testing.T) {
	haveTexts(t, "rules", map[string]string{
		"it did not come back on v1.48.0 within 9m0s":               "errUpGone",
		"no answer any more from Reality; Hysteria2; and 2 more":    "errUpConfigs",
		"xray, sing-box does not run":                               "errUpCore",
		"it did not come up in 3 starts":                            "errUpStarts",
		"a restore is under way":                                    "errUpBusy",
		"an import is under way":                                    "errUpBusy",
		"a backup is being made":                                    "errUpBusy",
		"a point-in-time backup is being made":                      "errUpBusy",
		"the signature is not Dunvex's: nothing of it is installed": "errUpForged",
	})
}

// How a restore went reaches the panel in the words of the server's log.
func TestRestoreOutcomesHaveTexts(t *testing.T) {
	const unusable = "the panel cannot use the database as it was at that moment: "
	haveTexts(t, "rules", map[string]string{
		unusable + "nobody had set the panel up by then: it would be empty, and ask for a new owner. The database is back to what it was before":                                                   "errMomentUnusable",
		unusable + "cannot use the database postgres://dunvex:xxxxx@127.0.0.1:5432/dunvex: dial tcp 127.0.0.1:5432: connect: connection refused. The database is back to what it was before":       "errMomentUnusable",
		unusable + "nobody had set the panel up by then. The database is back to what it was before, but not with all of it: the archive did not give its last changes.":                           "errMomentPartly",
		"pgbackrest restore: exit status 82: No space left on device. The database is back to what it was before, but not with all of it: the archive did not give its last changes.":              "errMomentPartly",
		unusable + "nobody had set the panel up by then; and going back to what it was failed too: pgbackrest restore: exit status 50; the copy from before it is in place now (its":               "errMomentCopy",
		unusable + "nobody had set the panel up by then. The archive did not give all of the database from before back, so the copy from before it is in place now (its analytics are older)":      "errMomentCopy",
		"PostgreSQL did not stop at that moment, and the WAL goes on after it: its log says why. The database is back to what it was before":                                                       "errMomentPast",
		"PostgreSQL did not stop at that moment, and the WAL goes on after it: its log says why. The database is back to what it was before, but not with all of it: the archive did not give its": "errMomentPartly",
		"the panel could not look at the database as it was at that moment: the look at it was cut off 6 times (the service or the server stopped in the middle of it). The database is back":      "errMomentSilent",
		"the panel could not look at the database as it was at that moment: dial tcp 127.0.0.1:5432: connect: connection refused. The database is back to what it was before":                      "errMomentSilent",
		"the panel could not look at the database as it was at that moment: x. The database is back to what it was before, but not with all of it: the archive did not give its":                   "errMomentPartly",
		"the earliest moment a restore can reach is 2026-12-02 14:30:00 UTC. The restore before this one went through, and the database stays at its moment (the copy from before that is x)":      "errMomentFirst",
		"WAL archiving does not work, so no restore: x. The restore before this one went through, and the database stays at its moment (the copy from before that is x)":                           "errMomentFirst",
		"PostgreSQL archives its WAL in a way of its own (archive_command), and Dunvex keeps out of that":                                                                                          "errPitrOthers",
		"no restore: going back to what the database is now, if the restore fails, needs about 1.2 GB more on the disk of /var/lib/postgresql/17/main/pg_wal, and 300 MB is free: make room":       "errPitrRoom",
		"no restore: the replay of the WAL up to that moment needs about 1.2 GB more on the disk of /var/lib/postgresql/17/main/pg_wal, and 300 MB is free: PostgreSQL would stop half way.":       "errPitrRoom",
		"no restore: the archive does not say which backup leads to that moment: pgbackrest repo-get: exit status 41":                                                                              "errPitrArchive",
		"no restore: the backup right before it failed, and without one the disk has no room for the way back: pgbackrest backup: exit status 82":                                                  "errRestoreNotBegun",
	})
}

// What an import leaves behind, and what it warns about, reaches the panel
// as a code: every code has its text, so the owner never sees a bare one.
func TestImportCodesHaveTexts(t *testing.T) {
	texts, _ := englishTexts(t)
	files, _ := filepath.Glob("../migrate/*.go")
	call := regexp.MustCompile(`\bb\.(leave|warn)\("(\w+)"`)
	found := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			found++
			key := map[string]string{"leave": "mgLeft_", "warn": "mgW_"}[m[1]] + m[2]
			if texts[key] == "" {
				t.Errorf("%s: %s(%q) has no text %s", filepath.Base(f), m[1], m[2], key)
			}
		}
	}
	if found < 10 {
		t.Errorf("only %d codes found: has their call changed?", found)
	}
	if texts["mgLeft_taken"] == "" { // the one the server counts
		t.Error("old links that are taken have no text")
	}
}
