package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"rsc.io/qr/coding"
)

// The QR codes of the menu, read from the screen as a phone's camera sees them:
// from the colours of their half blocks.

// codeRow is a row of a code: half blocks in black and white, nothing between.
var codeRow = regexp.MustCompile(`(?:\x1b\[38;5;(?:16|231);48;5;(?:16|231)m▀)+`)

// scan is the text of the QR code on a screen, or "" where there is none. A code
// that is not whole, or not as it has to be, ends the test.
func scan(t *testing.T, screen string) string {
	t.Helper()
	const border = 2                               // light modules around it: with fewer, cameras miss it on a black screen
	dark, left, first, last := [][]bool{}, 0, 0, 0 // the modules, and where they are
	for y, line := range strings.Split(screen, "\n") {
		runs := codeRow.FindAllStringIndex(line, -1)
		if len(runs) == 0 {
			continue
		}
		at := lipgloss.Width(line[:runs[0][0]])
		if len(dark) == 0 {
			left, first = at, y
		} else if at != left || y != last+1 {
			t.Fatalf("a row of the code is at %d:%d, the one before at %d:%d", y, at, last, left)
		}
		last = y
		up, down := []bool{}, []bool{}
		for _, cell := range strings.SplitAfter(line[runs[0][0]:runs[0][1]], "▀") {
			if cell != "" {
				up, down = append(up, strings.Contains(cell, "[38;5;16;")), append(down, strings.Contains(cell, ";48;5;16m"))
			}
		}
		if len(runs) > 1 || len(dark) > 0 && len(up) != len(dark[0]) {
			t.Fatalf("row %d of the code is %d modules wide, in %d pieces", y-first, len(up), len(runs))
		}
		dark = append(dark, up, down)
	}
	if len(dark) == 0 {
		return ""
	}
	size := len(dark[0]) - 2*border
	if size < 21 || size%4 != 1 || len(dark) != (size+2*border+1)/2*2 {
		t.Fatalf("a code of %d by %d modules is not whole", len(dark[0]), len(dark))
	}
	for y, row := range dark {
		for x := range row {
			if in := x >= border && x < size+border && y >= border && y < size+border; !in && row[x] {
				t.Fatalf("there is no light border at %d:%d", y, x)
			}
		}
	}
	// what is the same in every code of this size, and its format, tell how the rest is laid out
	for level := coding.L; level <= coding.H; level++ {
		for mask := range coding.Mask(8) {
			plan, err := coding.NewPlan(coding.Version((size-17)/4), level, mask)
			if err != nil {
				t.Fatal(err)
			}
			data, fits := make([]byte, plan.DataBytes+plan.CheckBytes), true
			for y, row := range plan.Pixel {
				for x, p := range row {
					turned := dark[y+border][x+border] != (p&coding.Black != 0)
					switch p.Role() {
					case coding.Data, coding.Check:
						if o := p.Offset(); turned {
							data[o/8] |= 1 << (7 - o%8)
						}
					default:
						fits = fits && !turned
					}
				}
			}
			if !fits {
				continue
			}
			text := "" // four bits for the kind, the length in one byte or two, and the text
			next := func(i int) int { return int(data[i]&15)<<4 | int(data[i+1]>>4) }
			long, from := next(0), 1
			if plan.Version >= 10 {
				long, from = long<<8|next(1), 2
			}
			if data[0]>>4 != 4 || from+long >= plan.DataBytes {
				t.Fatalf("the code has a text of the kind %d with %d letters", data[0]>>4, long)
			}
			for i := range long {
				text += string([]byte{byte(next(from + i))})
			}
			// all of it, with the part that repairs damage, is as it has to be
			want, err := plan.Encode(coding.String(text))
			if err != nil {
				t.Fatal(err)
			}
			for y := range size {
				for x := range size {
					if want.Black(x, y) != dark[y+border][x+border] {
						t.Fatalf("%q: the module at %d:%d is wrong", text, y, x)
					}
				}
			}
			return text
		}
	}
	t.Fatal("the code has no format")
	return ""
}

// codeNeeds reads from a page or a box how large the window has to be for its code.
func codeNeeds(texts string) (n int, side string) {
	found := regexp.MustCompile(`the QR code needs a window (\d+) (columns wide|rows high)`).FindStringSubmatch(strings.Join(strings.Fields(texts), " "))
	if found == nil {
		return 0, ""
	}
	n, _ = strconv.Atoi(found[1])
	return n, found[2]
}

// linkOf is a subscription link with n letters.
func linkOf(n int) string {
	const start, path = "https://vpn.example.com", ":2096/nxjzqjlw/"
	host := max(0, n-len(start)-len(path)-22)
	return (start[:8] + strings.Repeat("a", host) + start[8:] + path + strings.Repeat("Ab3dE5gH", 40))[:n]
}

// showsLink opens the box with a link in a window.
func showsLink(m *model, w, h int, name, link string) {
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.modal = &modal{kind: "show", title: name, token: "tok", link: link}
}

// The window that a terminal opens with has room for the code of every link that
// has one row there.
func TestLinkCodeInTheUsualWindow(t *testing.T) {
	m := wideMenus(t)(80, 24)
	m.st.SetSetting("sub_base_url", "https://panel.my-company.example:2096")
	m.st.SetSetting("sub_path", "/nxjzqjlw/")
	defer func() { m.st.SetSetting("sub_base_url", ""); m.st.SetSetting("sub_path", "") }()
	press(m, "2", "enter", "l") // as people open it
	if m.modal == nil || m.modal.kind != "show" {
		t.Fatal("no link")
	}
	if got := scan(t, m.View()); got == "" || got != m.modal.link || !strings.HasPrefix(got, "https://panel.my-company.example:2096/nxjzqjlw/") {
		t.Errorf("the code says %q, and the link is %q:\n%s", got, m.modal.link, strings.Join(boxRows(t, m), "\n"))
	}
	shows(t, m, m.modal.title, m.modal.link, "press any key to close")
	for n := 30; n <= 72; n++ {
		link := linkOf(n)
		showsLink(m, 80, 24, "family-pack", link)
		if got := scan(t, m.View()); got != link {
			t.Errorf("a link of %d letters, %s, has the code %q:\n%s", n, link, got, strings.Join(boxRows(t, m), "\n"))
		}
		shows(t, m, "family-pack", link, "press any key to close")
	}
}

// Nobody can scan a code with a piece missing: the box shows all of it, or says
// how large the window has to be, and no less is enough.
func TestLinkCodeIsWholeOrSaysWhatItNeeds(t *testing.T) {
	once(t)
	m := wideMenus(t)(80, 24)
	names := map[string]string{"short": "taraneh", "long": strings.Repeat("family-", 8) + "x"}
	for _, letters := range []int{38, 58, 64, 78, 90, 150, 300} {
		for _, name := range names {
			link := linkOf(letters)
			for _, size := range [][2]int{{64, 18}, {64, 30}, {71, 24}, {80, 24}, {100, 30}, {120, 36}, {160, 50}} {
				w, h := size[0], size[1]
				asks := func(w, h int) (int, string) {
					showsLink(m, w, h, name, link)
					box := strings.Join(textsOf(boxRows(t, m)), " ")
					n, side := codeNeeds(box)
					if code := scan(t, m.View()); (code == "") != (n > 0) || code != "" && code != link {
						t.Fatalf("%dx%d, %d letters: the code says %q, and the box asks for %d %s:\n%s", w, h, letters, code, n, side, box)
					}
					// the name, the link and the way out are there in any case
					if all := strings.Join(strings.Fields(box), ""); !strings.Contains(all, name) || !strings.Contains(all, link) || !strings.Contains(all, "pressanykeytoclose") {
						t.Fatalf("%dx%d, %d letters: the box says %q", w, h, letters, box)
					}
					return n, side
				}
				for range 3 { // once for the width and once for the height
					n, side := asks(w, h)
					if n == 0 {
						break
					}
					if side == "columns wide" {
						if less, s := asks(n-1, h); less == 0 || s != side {
							t.Errorf("%v, %d letters: it asks for %d columns, and one less is enough", size, letters, n)
						}
						w = n
						continue
					}
					if less, s := asks(w, n-1); less != n || s != side {
						t.Errorf("%v, %d letters: it asks for %d rows, and with one less for %d %s", size, letters, n, less, s)
					}
					h = n
				}
				if n, side := asks(w, h); n != 0 {
					t.Errorf("%v, %d letters: at %dx%d it still asks for %d %s", size, letters, w, h, n, side)
				}
			}
		}
	}
}

// The box is drawn anew when the window changes, and says all it has room for.
func TestLinkCodeFollowsTheWindow(t *testing.T) {
	m := wideMenus(t)(80, 24)
	link := linkOf(58)
	showsLink(m, 80, 24, "taraneh", link)
	for _, step := range []struct {
		w, h        int
		code, label bool
	}{{80, 24, true, false}, {80, 23, false, true}, {80, 24, true, false}, {80, 26, true, true}, {120, 40, true, true}, {64, 18, false, true}, {50, 40, true, true}, {80, 31, true, true}} {
		m.Update(tea.WindowSizeMsg{Width: step.w, Height: step.h})
		if m.modal == nil {
			t.Fatal("the box is closed")
		}
		if got := scan(t, m.View()); (got == link) != step.code {
			t.Errorf("%dx%d: the code says %q", step.w, step.h, got)
		}
		if got := strings.Contains(ansi.Strip(m.View()), "S U B S C R I P T I O N   L I N K"); got != step.label && !m.phone() {
			t.Errorf("%dx%d: the link has its label: %v", step.w, step.h, got)
		}
	}
	if press(m, "x"); m.modal != nil {
		t.Error("a key does not close the box")
	}
}

// On a server without a domain the menu asks others for its address, and where they
// are blocked that takes a while. Until it is there nobody could open a link: there
// is none, and no code. Then both are there, also in a box that has been open.
func TestNoCodeBeforeTheAddress(t *testing.T) {
	const address = "http://203.0.113.140:20530/x7k2p9q4w1ab/"
	for name, menu := range map[string]func() *model{
		"beside the menu": func() *model { return wideMenus(t)(100, 40) },
		"in 24 rows":      func() *model { return wideMenus(t)(80, 24) },
		"on a phone":      func() *model { return phoneMenus(t)(40, 46) },
	} {
		start := func() *model {
			m := menu()
			m.panel = newModel(m.home, m.st).panel // as the menu begins
			return m
		}
		none := func(m *model, what string) {
			t.Helper()
			if got := scan(t, m.View()); got != "" {
				t.Errorf("%s, %s: there is no address, and the code says %q", name, what, got)
			}
			shows(t, m, "reading…")
			showsNot(t, m, "/sub/tok", "scan to", "not found")
		}
		m := start()
		press(m, "2", "enter", "l")
		none(m, "a user's link")
		if m.phone() {
			if cmd := press(m, "c"); cmd != nil || m.modal == nil {
				t.Errorf("%s: c copies a link that is not there", name)
			}
			showsNot(t, m, "copy")
		}
		m.Update(panelMsg(address))
		if m.modal == nil {
			t.Fatalf("%s: the box is closed", name)
		}
		if got := scan(t, m.View()); !strings.HasPrefix(got, "http://203.0.113.140:20530/sub/tok") || got != m.modal.link {
			t.Errorf("%s: the address is there, and the code says %q", name, got)
		}
		showsNot(t, m, "reading…")

		for _, token := range []string{"", "0123456789abcdef"} { // and before the setup
			m = start()
			m.st.SetSetting("setup_token", token)
			press(m, "0")
			none(m, "the login")
			if m.phone() {
				if cmd := press(m, "c"); cmd != nil {
					t.Errorf("%s: c copies an address that is not there", name)
				}
				showsNot(t, m, "copy")
			}
			m.Update(panelMsg(address))
			want := address
			if token != "" {
				want += "#/setup/" + token
			}
			if got := scan(t, m.View()); got != want && m.h > 24 {
				t.Errorf("%s: the address is there, and the code says %q, not %q", name, got, want)
			}
			m.st.SetSetting("setup_token", "")
		}

		m = start() // links with a name of their own do not wait for it
		m.st.SetSetting("sub_base_url", "https://sub.example.com")
		press(m, "2", "enter", "l")
		if got := scan(t, m.View()); !strings.HasPrefix(got, "https://sub.example.com/sub/tok") || got != m.modal.link {
			t.Errorf("%s: the links have their own name, and the code says %q", name, got)
		}
		m.st.SetSetting("sub_base_url", "")
	}
}

// Where no address was found, as on a server with IPv6 alone, the port and the path
// are shown, and no code: it would lead nowhere.
func TestNoCodeWhereNoAddressWasFound(t *testing.T) {
	for name, m := range map[string]*model{"beside the menu": wideMenus(t)(100, 40), "on a phone": phoneMenus(t)(40, 46)} {
		m.Update(panelMsg("http://:20530/x7k2p9q4w1ab/"))
		for _, page := range []struct {
			keys []string
			link string
		}{{[]string{"0"}, "http://:20530/x7k2p9q4w1ab/"}, {[]string{"2", "enter", "l"}, "http://:20530/sub/tok"}} {
			press(m, page.keys...)
			if got := scan(t, m.View()); got != "" {
				t.Errorf("%s: there is no address, and the code says %q", name, got)
			}
			shows(t, m, page.link, "was not found")
			showsNot(t, m, "scan to", "reading…")
		}
	}
}

// An address that was typed wrong is said to be wrong. Nobody waits for one that
// came long ago, and nobody looks for one that only lacks its https://.
func TestAnAddressThatCannotBeUsed(t *testing.T) {
	const wrong, short, none = "the address in the settings cannot be used", "the Base URL in the settings has no https://", "was not found"
	says := func(m *model, what string) bool {
		text := ""
		for _, row := range screenOf(t, m) {
			if _, pane, ok := strings.Cut(row, "││"); ok { // beside the menu
				row = pane
			}
			text += squeeze(row)
		}
		return strings.Contains(text, squeeze(what))
	}
	wide, phone := wideMenus(t), phoneMenus(t)
	for name, menu := range map[string]func() *model{
		"beside the menu": func() *model { return wide(100, 40) },
		"in 24 rows":      func() *model { return wide(80, 24) },
		"on a phone":      func() *model { return phone(40, 46) },
	} {
		linkOf := func(setting, value string) *model {
			m := menu()
			m.st.SetSetting(setting, value)
			t.Cleanup(func() { m.st.SetSetting(setting, "") })
			m.Update(panelMsg(panelURL(m.st)))
			press(m, "2", "enter", "l")
			return m
		}
		for _, host := range []string{"https://vpn.example.com", "vpn.example.com:2096", "my server"} {
			m := linkOf("host", host)
			if !says(m, "/sub/"+m.modal.token) || !says(m, wrong) || says(m, none) || says(m, "reading…") || scan(t, m.View()) != "" {
				t.Errorf("%s, %q: the link:\n%s", name, host, strings.Join(screenOf(t, m), "\n"))
			}
			press(m, "x", "0")
			if !says(m, wrong) || says(m, none) || scan(t, m.View()) != "" {
				t.Errorf("%s, %q: the login:\n%s", name, host, strings.Join(screenOf(t, m), "\n"))
			}
			m.st.SetSetting("host", "")
		}
		for host, want := range map[string]string{"[2001:db8::1]": "http://[2001:db8::1]:", "2001:db8::1": "http://[2001:db8::1]:", " 203.0.113.140 ": "http://203.0.113.140:"} {
			m := linkOf("host", host)
			if got := scan(t, m.View()); !strings.HasPrefix(got, want) || got != m.modal.link {
				t.Errorf("%s, %q: the code says %q", name, host, got)
			}
			m.st.SetSetting("host", "")
		}
		for _, base := range []string{"sub.example.com", "sub.example.com:2096", "sub.example.com:2096/vpn/", "//sub.example.com"} {
			m := linkOf("sub_base_url", base)
			if !says(m, short) || says(m, wrong) || says(m, none) || says(m, "reading…") || scan(t, m.View()) != "" {
				t.Errorf("%s, %q: the link:\n%s", name, base, strings.Join(screenOf(t, m), "\n"))
			}
			m.st.SetSetting("sub_base_url", "")
		}
	}
}

// On a phone a code can be higher than the room between the heading and the buttons,
// which take one row or two. The page then says so, and only then.
func TestPhoneSaysThatTheCodeIsTooHigh(t *testing.T) {
	once(t)
	menu := phoneMenus(t)
	for _, silent := range []bool{false, true} { // a row more says that the database does not answer
		for _, letters := range []int{0, 38, 50, 58} { // the login, and links of so many letters
			for w := 33; w < 64; w += 2 {
				for h := 8; h <= 45; h++ {
					m := menu(w, h)
					m.snap.silent = silent
					link := "http://203.0.113.140:20530/x7k2p9q4w1ab/"
					if letters == 0 {
						m.Update(panelMsg(link))
						press(m, "0")
					} else {
						link = linkOf(letters)
						press(m, "2")
						showsLink(m, w, h, "taraneh", link)
					}
					code, _, _ := qrFor(link, w, math.MaxInt)
					if code == nil {
						continue // it is too wide, and the page says that
					}
					p, _, _, _ := m.layout()
					*p.top = len(p.lines) // the code is at the end
					m.settle()
					inView, above := len(codeRow.FindAllString(m.View(), -1)), ""
					for _, l := range p.lines {
						if codeRow.MatchString(l.text) {
							break
						}
						above += " " + strings.TrimSpace(ansi.Strip(l.text))
					}
					said := strings.HasSuffix(above, "Close the keyboard to see all of the QR code.")
					if said != (inView < len(code)) || strings.Contains(above, "keyboard") != said {
						t.Fatalf("%dx%d, %d letters, database silent %v: %d of %d rows are in view, and above them stands %q", w, h, letters, silent, inView, len(code), above)
					}
				}
			}
		}
	}
}
