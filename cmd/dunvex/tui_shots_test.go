package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// sampleMenu is the login menu of a panel in use, on made-up data: protocols,
// twelve users, their traffic of the last hours and a few events.
func sampleMenu(t *testing.T, hours int) *model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DUNVEX_DB", pgtest.DSN(t))
	st, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Now()
	for i, p := range []string{"vless-reality-vision", "hysteria2", "vless-ws-tls", "tuic", "trojan-reality", "shadowsocks-2022"} {
		st.CreateInbound(&store.Inbound{Preset: p, Port: 2443 + i*1000, Enabled: i != 5, Params: map[string]any{}, CreatedAt: now.Unix()})
	}
	names := []string{"taraneh", "kaveh-android", "parisa", "sara-iphone", "farhad", "behnam-mac", "office-1", "yasaman", "arash-tv", "negar", "dariush", "family-pack"}
	for i, n := range names {
		ends := now.Add(time.Duration(i*3-4)*24*time.Hour + 12*time.Hour) // and half a day, or a second later each page would say one day less
		u := &store.User{Name: n, UUID: fmt.Sprintf("00000000-0000-0000-0000-%012d", i), Password: "p", SubToken: fmt.Sprintf("tok%d", i), Enabled: i != 9,
			DataLimit: int64(50+i*10) << 30, ExpireAt: ends.Unix(), ResetPeriod: "none", InboundIDs: []int64{},
			CreatedAt: now.Add(-40 * 24 * time.Hour).Unix(), LastOnlineAt: now.Unix() - int64(i%3)*500}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		tr := map[int64]store.Traffic{}
		for h := 0; h < hours; h++ {
			k := 1 + math.Sin(float64(h)/24*2*math.Pi)
			tr[u.ID] = store.Traffic{Up: int64(k * float64(20+i*5) * (1 << 20)), Down: int64(k * float64(180+i*40) * (1 << 20))}
			st.AddTraffic(now.Add(-time.Duration(h)*time.Hour), tr, nil)
		}
	}
	ins, _ := st.Inbounds()
	day := now.Unix() / 86400
	rows := []store.ISPRow{}
	for k, asn := range []uint32{44244, 197207, 58224, 31549, 3320} {
		st.SetISPOrg(asn, "", "IR")
		for j, in := range ins {
			rows = append(rows, store.ISPRow{Day: day - int64(j%3), ASN: asn, CC: "IR", Inbound: in.ID, Who: fmt.Sprintf("u:%s", names[(k+j)%len(names)]), Bytes: int64(40-k*6) * int64(9-j) << 28})
		}
	}
	st.AddISPUsage(rows)
	st.Log("auth", "admin admin signed in from 203.0.113.17")
	st.Log("auth", "failed sign-in for \"root\" from 198.51.100.12 (wrong password)")
	st.Log("user", "office-1 used 4 devices at once (limit 3) and is paused for 10 minutes")

	m := newModel(home, st)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	if msg, ok := m.snapCmd()().(snapMsg); ok {
		m.Update(msg)
	}
	m.Update(panelMsg("https://vpn.example.com:2096/panel/"))
	m.snap.service, m.snap.xray, m.snap.sbox = "active", true, true
	for i := 0; i < 70; i++ {
		w := math.Sin(float64(i)/7) + 1.2
		m.Update(sampleMsg{cpu: 18 + 14*w, ram: 46 + float64(i%5), disk: 38, sent: uint64(i) * uint64(3_000_000*w), recv: uint64(i) * uint64(24_000_000*w), at: now.Add(time.Duration(i) * time.Second)})
	}
	return m
}

// TestTUIShots writes every screen of the login menu, with sample data, as
// terminal text (ANSI colours) for a visual check: set DUNVEX_TUI_SHOTS to a
// folder. Skipped otherwise.
func TestTUIShots(t *testing.T) {
	dir := os.Getenv("DUNVEX_TUI_SHOTS")
	if dir == "" {
		t.Skip("set DUNVEX_TUI_SHOTS to a folder to write the menu's screens")
	}
	lipgloss.SetColorProfile(termenv.ANSI256)
	m := sampleMenu(t, 24*8)
	menu := menusOf(m)
	shot := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name+".ans"), []byte(m.View()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := range sections {
		m.sec, m.navSel, m.navFocus = section(i), i, i == 0
		shot(fmt.Sprintf("%02d", i))
	}
	m.sec, m.navSel, m.navFocus, m.userSel = secUsers, int(secUsers), false, 0
	m.userActions(m.visibleUsers()[0])
	shot("user-menu")
	m.modal = nil
	m.newUser()
	shot("user-new")
	m.modal = nil
	m.sec, m.navFocus = secDash, true
	m.palette = true
	shot("palette")
	m.palette = false
	for m.opening, m.shake = openingPictures, 0; m.opening > 1; m.glitch() {
		shot(fmt.Sprintf("opening-%d", openingPictures-m.opening))
	}
	for m.opening, m.shaking = 0, shakingPictures; m.shaking > 1; m.glitch() {
		shot(fmt.Sprintf("shaking-%d", shakingPictures-m.shaking))
	}
	m.shaking = 0
	m.Update(tea.WindowSizeMsg{Width: 92, Height: 32})
	shot("small")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	shot("smaller")
	press(m, "pgdown")
	shot("smaller-below")
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 18})
	shot("smallest")
	press(m, "?", "down")
	shot("smallest-keys")
	press(m, "x", "2", "enter", "l")
	shot("smallest-link")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	shot("smaller-link")
	for _, size := range [][2]int{{40, 14}, {40, 22}, {40, 46}, {48, 34}, {96, 12}} {
		for _, p := range phonePages {
			m = menu(size[0], size[1])
			for i := 0; i < 30; i++ {
				m.Update(logMsg(fmt.Sprintf("2026-12-15T10:%02d:11+0330 host dunvex[812]: %s", i, []string{"core xray started", "warning: the update check of sing-box did not answer in time", "user sara-iphone connected from Irancell", "failed sign-in for \"root\" from 198.51.100.12"}[i%4])))
			}
			press(m, p.keys...)
			shot(fmt.Sprintf("phone-%dx%d-%s", size[0], size[1], strings.NewReplacer(" ", "-", ",", "").Replace(p.name)))
		}
	}
}
