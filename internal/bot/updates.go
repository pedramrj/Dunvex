package bot

import (
	"regexp"
	"slices"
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
	{regexp.MustCompile(`(?s)^new cores here: (.+)$`), "up_cores", 1, true},
	{regexp.MustCompile(`^GitHub could not be reached$`), "why_github", 0, false},
	{regexp.MustCompile(`^this panel has not been able to get new versions from GitHub for a week$`), "up_blind", 0, false},
}

// quietParts are the ones of a night in which nothing went wrong here.
var quietParts = []string{"up_on", "up_left", "up_away", "up_cores", "why_github"}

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
	{regexp.MustCompile(`^GitHub could not be reached$`), "why_github"},
	{regexp.MustCompile(`^there is not enough room on the disk$`), "why_full"},
	{regexp.MustCompile(`^the program did not arrive$`), "why_sent"},
	{regexp.MustCompile(`^the answer did not arrive$`), "why_lost"},
	{regexp.MustCompile(`^there was no time left for the change$`), "why_late"},
	{regexp.MustCompile(`^this panel stopped before it knew$`), "why_open"},
	{regexp.MustCompile(`^Dunvex (\S+) is on trial here: `), "why_trial"},
}

// updateText is the line about an update in lang, as HTML: who, and under it
// each part. quiet says that nobody has to be woken for it.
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
		text, _ := part(rest)
		quiet = text == "up_cores"
	case "nightly update":
		out, quiet = append(out, "<b>"+tl(lang, "up_night")+"</b>"), true
	default:
		out = append(out, "<b>"+esc(who)+"</b>")
	}
	for _, s := range parts {
		text, said := part(s)
		if text == "up_not" && strings.HasSuffix(s, ": GitHub could not be reached") {
			text = "why_github"
		}
		quiet = quiet && slices.Contains(quietParts, text)
		out = append(out, said)
	}
	return strings.Join(out, "\n"), quiet
}
