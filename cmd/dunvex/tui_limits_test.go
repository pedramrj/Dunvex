package main

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Data and time are read in the menu as in the panel: in the digits of any
// keyboard. What is no number, or more than anybody has, makes no user without a
// limit: 1e30 gigabytes would be less than none.
func TestMenuReadsLimits(t *testing.T) {
	m := phoneMenus(t)(140, 42)
	fill := func(open func() tea.Cmd, vals ...string) tea.Cmd {
		open()
		save := m.modal.onOK
		m.modal, m.toast = nil, ""
		return save(m, vals)
	}
	for _, c := range []struct {
		gb, days string
		limit    int64
		ends     int // days from now, 0 = never
	}{
		{"۵۰", "۳۰", 50 << 30, 30},
		{"٥٠", "٣٠", 50 << 30, 30},
		{"0,5", "1", 1 << 29, 1},
		{" ۰٫۵ ", "3650", 1 << 29, 3650},
		{"0", "0", 0, 0},
	} {
		finish(t, m, fill(m.newUser, "nima", c.gb, c.days))
		u, err := m.st.UserByName("nima")
		if err != nil {
			t.Fatalf("%q and %q: %v (%s)", c.gb, c.days, err, m.toast)
		}
		end := int64(0)
		if c.ends > 0 {
			end = time.Now().Unix() + int64(c.ends)*86400
		}
		if u.DataLimit != c.limit || u.ExpireAt < end-60 || u.ExpireAt > end {
			t.Errorf("%q and %q: %d bytes until %d, want %d until %d", c.gb, c.days, u.DataLimit, u.ExpireAt, c.limit, end)
		}
		if err := m.st.DeleteUser(u.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range [][2]string{{"", "30"}, {"50", ""}, {"50 GB", "30"}, {"inf", "30"}, {"1e30", "30"}, {"nan", "30"}, {"99999999999", "30"}, {"-5", "30"},
		{"1,500", "30"}, {"50", "1.5"}, {"50", "-1"}, {"50", "99999999999"}} {
		fill(m.newUser, "nima", bad[0], bad[1])
		if u, err := m.st.UserByName("nima"); err == nil {
			t.Fatalf("%q and %q: a user with %d bytes until %d", bad[0], bad[1], u.DataLimit, u.ExpireAt)
		}
		if m.toast == "" || m.modal != nil {
			t.Errorf("%q and %q: the menu says %q", bad[0], bad[1], m.toast)
		}
	}

	sara, err := m.st.UserByName(m.snap.users[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	sara.DataLimit = 10 << 30
	if err := m.st.UpdateUser(sara); err != nil {
		t.Fatal(err)
	}
	more := func() tea.Cmd { return m.addData(sara.ID) }
	finish(t, m, fill(more, "۵"))
	for _, bad := range []string{"", "0", "-5", "nan", "inf", "1e30", "99999999999", "5 GB"} {
		if fill(more, bad); m.toast == "" || m.modal != nil {
			t.Errorf("%q is added", bad)
		}
	}
	if u, err := m.st.UserByID(sara.ID); err != nil || u.DataLimit != 15<<30 {
		t.Errorf("after 5 more gigabytes: %+v %v", u, err)
	}
}
