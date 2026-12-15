package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pedramrj/dunvex/internal/analytics"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The menu changes users straight in the database; the running service picks
// the change up on its next pass (every few seconds) and rebuilds the cores'
// configs, as it does for a user who runs out of time.

// menuItem is one action in an action menu: its letter, name and what it does.
type menuItem struct {
	key, name, desc string
	danger          bool
	run             func(m *model) tea.Cmd
}

// userActions opens the action menu of one user.
func (m *model) userActions(u *store.User) tea.Cmd {
	id, name := u.ID, u.Name
	toggle := "Turn off"
	toggleDesc := "the user cannot connect until turned on again"
	if !u.Enabled {
		toggle, toggleDesc = "Turn on", "the user can connect again"
	}
	m.modal = &modal{kind: "menu", title: name, items: []menuItem{
		{"l", "Link & QR", "the subscription link to send", false, func(m *model) tea.Cmd { return m.showLink(id) }},
		{"r", "Renew 30 days", "30 more days from the end (or from today)", false, func(m *model) tea.Cmd {
			return m.editUser(id, "renewed for 30 days", func(u *store.User) error {
				now := time.Now().Unix()
				switch {
				case u.ExpireAt > now:
					u.ExpireAt += 30 * 86400
				case u.ExpireAt == 0 && u.DurationDays > 0 && u.FirstUseAt == 0:
					u.DurationDays += 30
				default:
					u.ExpireAt = now + 30*86400
				}
				return nil
			})
		}},
		{"d", "Add data", "more gigabytes on the data limit", false, func(m *model) tea.Cmd { return m.addData(id) }},
		{"z", "Reset usage", "start the data count from zero", false, func(m *model) tea.Cmd {
			return m.editUser(id, "usage reset", func(u *store.User) error {
				u.ResetUsage, u.LastResetAt, u.Notified = true, time.Now().Unix(), ""
				return nil
			})
		}},
		{"e", toggle, toggleDesc, false, func(m *model) tea.Cmd {
			return m.editUser(id, "saved", func(u *store.User) error { u.Enabled = !u.Enabled; return nil })
		}},
		{"x", "Delete", "remove the user for good", true, func(m *model) tea.Cmd {
			m.modal = &modal{kind: "confirm", title: "Delete " + name + "?", danger: true,
				msg: "The user and their usage history are removed;\ntheir links stop working at once.",
				onOK: func(m *model, _ []string) tea.Cmd {
					return m.busy("Deleting "+name, func() (string, error) {
						if err := m.st.DeleteUser(id); err != nil {
							return "", err
						}
						m.st.Log("user", "user %s deleted from the SSH menu", name)
						return name + " deleted", nil
					})
				}}
			return nil
		}},
	}}
	return nil
}

// editUser loads a user, changes it and saves it.
func (m *model) editUser(id int64, done string, change func(u *store.User) error) tea.Cmd {
	st := m.st
	return m.busy("Saving", func() (string, error) {
		u, err := st.UserByID(id)
		if err != nil {
			return "", err
		}
		if err := change(u); err != nil {
			return "", err
		}
		if err := st.UpdateUser(u); err != nil {
			return "", err
		}
		st.Log("user", "user %s changed from the SSH menu (%s)", u.Name, done)
		return u.Name + ": " + done, nil
	})
}

func (m *model) addData(id int64) tea.Cmd {
	gb := field("gigabytes to add, e.g. 20", "")
	m.modal = &modal{kind: "input", title: "Add data", inputs: []textinput.Model{gb},
		onOK: func(m *model, vals []string) tea.Cmd {
			n, err := strconv.ParseFloat(latinDigits(strings.TrimSpace(vals[0])), 64)
			if err != nil || n <= 0 || n > 100000 {
				m.say("", errors.New("type a number of gigabytes"))
				return toastLater(m.toastAt)
			}
			return m.editUser(id, fmt.Sprintf("%g GB added", n), func(u *store.User) error {
				if u.DataLimit == 0 {
					return errors.New("this user has no data limit")
				}
				u.DataLimit += int64(n * (1 << 30))
				return nil
			})
		}}
	return m.modal.inputs[0].Focus()
}

var userNameRe = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,40}$`)

// newUser asks for a name, data and days, and adds the user with every protocol.
func (m *model) newUser() tea.Cmd {
	m.modal = &modal{kind: "input", title: "New user",
		msg:    "Gets every protocol. 0 gigabytes or 0 days means no limit.",
		inputs: []textinput.Model{field("name (letters, digits, . _ - @)", ""), field("gigabytes", "50"), field("days", "30")},
		onOK: func(m *model, vals []string) tea.Cmd {
			name := strings.TrimSpace(vals[0])
			gb, err1 := strconv.ParseFloat(latinDigits(strings.TrimSpace(vals[1])), 64)
			days, err2 := strconv.Atoi(latinDigits(strings.TrimSpace(vals[2])))
			switch {
			case !userNameRe.MatchString(name):
				m.say("", errors.New("a name of letters, digits and . _ - @ (up to 40)"))
				return toastLater(m.toastAt)
			case err1 != nil || gb < 0 || err2 != nil || days < 0:
				m.say("", errors.New("gigabytes and days are numbers (0 = no limit)"))
				return toastLater(m.toastAt)
			}
			st := m.st
			return m.busy("Adding "+name, func() (string, error) {
				priv, pub := util.WireGuardKeys()
				u := &store.User{Name: name, UUID: util.UUID(), Password: util.RandomString(20), SubToken: util.RandomString(22),
					Enabled: true, ResetPeriod: "none", WGPrivate: priv, WGPublic: pub, WGIndex: st.NextWGIndex(),
					DataLimit: int64(gb * (1 << 30)), InboundIDs: []int64{}}
				if days > 0 {
					u.ExpireAt = time.Now().Unix() + int64(days)*86400
				}
				if err := st.CreateUser(u); err != nil {
					return "", err
				}
				st.Log("user", "user %s added from the SSH menu", name)
				return name + " added · Enter on it shows the link", nil
			})
		}}
	return m.modal.inputs[0].Focus()
}

// showLink shows a user's subscription link and its QR code.
func (m *model) showLink(id int64) tea.Cmd {
	u, err := m.st.UserByID(id)
	if err != nil {
		m.say("", err)
		return toastLater(m.toastAt)
	}
	link := subLink(m.st, m.panel, u.SubToken)
	lines := []string{ss("subscription link"), stElec.Render(link), ""}
	if m.h >= 40 {
		for _, l := range qrLines(link) {
			lines = append(lines, l)
		}
	} else {
		lines = append(lines, stDim.Render("make the terminal taller (40 rows) to see the QR code"))
	}
	m.modal = &modal{kind: "show", title: u.Name, msg: strings.Join(lines, "\n"), link: link}
	return nil
}

// subLink is a user's subscription address, as the panel builds it.
func subLink(st *store.Store, panel, token string) string {
	path := "/" + strings.Trim(strings.TrimSpace(st.GetSetting("sub_path", "/sub/")), "/") + "/"
	if path == "//" {
		path = "/"
	}
	if b := strings.TrimRight(st.GetSetting("sub_base_url", ""), "/"); b != "" {
		return b + path + token
	}
	tls := st.GetSetting("panel_tls", "false") == "true"
	scheme, port := "http", st.GetSetting("panel_port", "2096")
	if tls {
		scheme = "https"
	}
	if sub := domains.Load(st).SubName(); sub != "" {
		if (tls && port == "443") || (!tls && port == "80") {
			return scheme + "://" + sub + path + token
		}
		return scheme + "://" + net.JoinHostPort(sub, port) + path + token
	}
	if u, err := url.Parse(panel); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host + path + token
	}
	return path + token
}

// ---------------------------------------------------------------- analytics

type rankRow struct {
	name   string
	bytes  int64
	colour lipgloss.Color
}

// analyticsSnap is what the Analytics section shows, read from the database.
type analyticsSnap struct {
	week, weekPrev    int64
	active            int64
	days              []store.Bucket
	protocols         []rankRow
	operators         []rankRow
	revenue           int64
	paid, waiting     int
	currency          string
	failed            int64
	newMonth, ending3 int
	nearLimit         int
}

// everyday names of the networks most users connect from, by AS number
var operatorNames = map[uint32]string{
	44244: "Irancell", 197207: "MCI", 58224: "TCI", 57218: "RighTel", 31549: "Shatel", 16322: "ParsOnline",
	43754: "Asiatech", 12880: "ITC", 48159: "TIC", 50810: "Mobinnet", 49100: "Pishgaman", 42337: "Respina", 25184: "Afranet", 24631: "Fanava",
}

var rankColours = []lipgloss.Color{"#3987E5", "#D95926", "#199E70", "#C98500", "#D55181", "#9085E9"}

func readAnalytics(st *store.Store, users []*store.User) analyticsSnap {
	var a analyticsSnap
	var src analytics.Source = st // the same numbers the panel's Analytics reads
	now := time.Now()
	_, off := now.Zone()
	day := int64(86400)
	start := (now.Unix()+int64(off))/day*day - int64(off)
	got, _ := src.TrafficBuckets(0, start-13*day, day, int64(off))
	by := map[int64]store.Bucket{}
	for _, b := range got {
		by[b.T] = b
	}
	for t := start - 13*day; t <= start; t += day {
		b := by[t]
		b.T = t
		a.days = append(a.days, b)
	}
	for _, b := range a.days {
		if b.T >= start-6*day {
			a.week += b.Up + b.Down
		} else {
			a.weekPrev += b.Up + b.Down
		}
	}
	a.active = src.DistinctUsers(start-6*day, now.Unix()+1)
	since := (now.Unix() - 7*day) / day
	if parts, err := src.ISPBreakdown(since, store.ISPFilter{}, "inbound", 6); err == nil {
		ins, _ := st.Inbounds()
		for _, p := range parts {
			name, colour := "#"+p.Key, colDim
			for _, in := range ins {
				if strconv.FormatInt(in.ID, 10) == p.Key {
					name = in.Preset
					if pr := protocol.Get(in.Preset); pr != nil {
						name, colour = pr.Name, famColor(pr.Group)
					}
					if in.Remark != "" {
						name = in.Remark
					}
				}
			}
			a.protocols = append(a.protocols, rankRow{name, p.Bytes, colour})
		}
	}
	if parts, err := src.ISPBreakdown(since, store.ISPFilter{}, "asn", 6); err == nil {
		orgs, _ := st.ISPOrgs()
		for i, p := range parts {
			asn, _ := strconv.ParseUint(p.Key, 10, 32)
			name := operatorNames[uint32(asn)]
			if name == "" {
				name = orgs[uint32(asn)][0]
			}
			if name == "" {
				name = "AS" + p.Key
			}
			a.operators = append(a.operators, rankRow{name, p.Bytes, rankColours[i%len(rankColours)]})
		}
	}
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Unix()
	if orders, err := src.OrdersSince(month); err == nil {
		for _, o := range orders {
			switch {
			case o.Status == store.OrderPaid && o.PaidAt >= month:
				a.revenue += o.Amount
				a.paid++
			case o.Status == store.OrderPending || o.Status == store.OrderReview:
				a.waiting++
			}
		}
	}
	a.currency = strings.TrimSpace(st.GetSetting("bill_currency", "Toman"))
	if ev, err := src.EventCounts(now.Unix()-7*day, int64(off), "failed sign-in"); err == nil {
		for _, e := range ev {
			a.failed += e.N
		}
	}
	for _, u := range users {
		if u.CreatedAt >= month {
			a.newMonth++
		}
		if u.Status(now.Unix()) == store.StatusActive {
			if u.ExpireAt > now.Unix() && u.ExpireAt-now.Unix() <= 3*day {
				a.ending3++
			}
			if u.DataLimit > 0 && u.Used()*100 >= u.DataLimit*80 {
				a.nearLimit++
			}
		}
	}
	return a
}
