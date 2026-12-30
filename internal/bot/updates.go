package bot

import (
	"regexp"
	"strings"

	"github.com/pedramrj/dunvex/internal/i18n"
)

// The line about an update as the server writes it (report in
// internal/server/rollout.go), part by part: the text each has here, and which
// of its groups is a server, or servers. web/src/lib/updates.ts knows the same
// parts.
var updateParts = []struct {
	re      *regexp.Regexp
	text    string
	servers int
	many    bool
}{
	{regexp.MustCompile(`(?s)^Dunvex (\S+) is on (.+)$`), "up_on", 2, true},
	{regexp.MustCompile(`(?s)^Dunvex (\S+) was not installed: (.+)$`), "up_not", 0, false},
	{regexp.MustCompile(`(?s)^Dunvex (\S+) did not work on (.+?), so (\S+) is back: (.+)$`), "up_back", 2, false},
	{regexp.MustCompile(`(?s)^the update of (.+?) failed: (.+)$`), "up_failed", 1, false},
	{regexp.MustCompile(`(?s)^so it was not sent to (.+)$`), "up_kept", 1, true},
	{regexp.MustCompile(`(?s)^left for the next night: (.+)$`), "up_left", 1, true},
	{regexp.MustCompile(`(?s)^not in reach: (.+)$`), "up_away", 1, true},
}

// Why an update did not go through. Another reason stays as it is.
var updateWhys = []struct {
	re   *regexp.Regexp
	text string
}{
	{regexp.MustCompile(`^it did not come back on \S+ within \S+$`), "why_gone"},
	{regexp.MustCompile(`^no answer any more from (.+)$`), "why_configs"},
	{regexp.MustCompile(`^(.+) does not run$`), "why_core"},
	{regexp.MustCompile(`^it did not come up in (\d+) starts$`), "why_starts"},
	{regexp.MustCompile(`^(?:a restore|a backup|a point-in-time backup|an import) is (?:under way|being made)$`), "why_busy"},
	{regexp.MustCompile(`the signature is not Dunvex's`), "why_forged"},
}

// updateText is the line about an update in lang, as HTML: who, and under it
// each part. quiet says that it is about a night in which nothing went wrong.
func updateText(lang, line string) (html string, quiet bool) {
	if texts[lang] == nil {
		lang = "en"
	}
	l := i18n.MustGet(lang)
	name := func(s string) string {
		if s == "this server" {
			return tl(lang, "up_here")
		}
		if l.Dir() == "rtl" {
			s = "\u2068" + s + "\u2069"
		}
		return esc(s)
	}
	word := func(s string) string { // a version, or a reason
		for _, w := range updateWhys {
			if m := w.re.FindStringSubmatch(s); m != nil {
				t := tl(lang, w.text)
				if w.text == "why_starts" {
					return strings.Replace(t, "{1}", l.Digits(m[1]), 1)
				}
				if len(m) > 1 {
					t = strings.Replace(t, "{1}", name(m[1]), 1)
				}
				return t
			}
		}
		return name(s)
	}
	part := func(s string) (text, said string) {
		for _, p := range updateParts {
			m := p.re.FindStringSubmatch(s)
			if m == nil {
				continue
			}
			var fill []string
			for i, x := range m[1:] {
				switch {
				case i+1 != p.servers:
					x = word(x)
				case p.many:
					names := strings.Split(x, ", ")
					for j := range names {
						names[j] = name(names[j])
					}
					x = l.List(names, false)
				default:
					x = name(x)
				}
				fill = append(fill, "{"+string(rune('1'+i))+"}", x)
			}
			return p.text, strings.NewReplacer(fill...).Replace(tl(lang, p.text))
		}
		return "", word(s)
	}

	who, rest := "", line
	if text, _ := part(line); text == "" { // a version that went back by itself has nobody before it
		var ok bool
		if who, rest, ok = strings.Cut(line, ": "); !ok {
			return esc(line), false
		}
	}
	var parts []string
	for _, s := range strings.Split(rest, "; ") {
		if text, _ := part(s); text == "" && len(parts) > 0 {
			parts[len(parts)-1] += "; " + s // a reason with a semicolon of its own
			continue
		}
		parts = append(parts, s)
	}
	var out []string
	switch who {
	case "":
	case "nightly update":
		out, quiet = append(out, "<b>"+tl(lang, "up_night")+"</b>"), true
	default:
		out = append(out, "<b>"+esc(who)+"</b>")
	}
	for _, s := range parts {
		text, said := part(s)
		quiet = quiet && (text == "up_on" || text == "up_left" || text == "up_away")
		out = append(out, said)
	}
	return strings.Join(out, "\n"), quiet
}
