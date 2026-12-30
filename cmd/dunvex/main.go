// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-only
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

// Command dunvex is the Dunvex VPN panel: one binary for the panel, the
// subscription server, core supervision and the admin command line.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/edge"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/jobs"
	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/pgbus"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/restart"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/server"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
	"github.com/pedramrj/dunvex/internal/util"
	"github.com/pedramrj/dunvex/internal/webhook"
	"github.com/pedramrj/dunvex/web"
)

// Version is set at build time with -ldflags "-X main.Version=v1.0.0".
var Version = "dev"

func defaultHome() string {
	if h := os.Getenv("DUNVEX_HOME"); h != "" {
		return h
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(".", "dunvex-home")
	}
	return "/usr/local/dunvex"
}

func main() {
	log.SetFlags(log.LstdFlags)
	home := defaultHome()
	args := os.Args[1:]
	// global --home flag
	for i := 0; i < len(args); i++ {
		if args[i] == "--home" && i+1 < len(args) {
			home = args[i+1]
			args = append(args[:i], args[i+2:]...)
			break
		}
		if strings.HasPrefix(args[i], "--home=") {
			home = strings.TrimPrefix(args[i], "--home=")
			args = append(args[:i], args[i+1:]...)
			break
		}
	}
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	coremgr.Running = Version // no update brings an older one
	selfupdate.Running = Version
	coremgr.Home = home
	sysinfo.AddressFile = filepath.Join(home, "run", "public-ip")
	notice.Version = Version       // the blocked, plan-ended and warning pages sign with it
	engine.SetCoreVersion(Version) // Dunvex Core's engines report the app version
	store.Release = Version        // a backup says which version made it
	switch cmd {
	case "serve", "run":
		guard(home)
		err = serve(home)
	case "setup":
		err = setup(home, args)
	case "info":
		err = info(home)
	case "admin":
		err = admin(home, args)
	case "set":
		err = set(home, args)
	case "core":
		err = core(home, args)
	case "geoip":
		err = geoipCmd(home, args)
	case "warp":
		err = warpCmd(home, args)
	case "clock":
		err = clockCmd(args)
	case "node":
		dbRole = "node" // nodes and relays get a small PostgreSQL
		err = nodeCmd(home, args)
	case "db":
		err = dbCmd(home, args)
	case "menu":
		err = menu(home)
	case "login-menu":
		err = loginMenuCmd(home, args)
	case "qr":
		if len(args) == 0 {
			err = fmt.Errorf("usage: dunvex qr <text>")
		} else {
			err = printQR(strings.Join(args, " "), "")
		}
	case "update":
		var tag string
		tag, err = coremgr.UpdateSelf()
		if errors.Is(err, coremgr.ErrHere) {
			fmt.Println("Dunvex", tag, "is the newest version, and it is here already")
			err = nil
		} else if err == nil {
			// the running service still has the old binary: restart it, as the
			// menu's update does (a new file alone changes nothing until then)
			if out, rerr := exec.Command("systemctl", "is-active", "dunvex").Output(); rerr == nil && strings.TrimSpace(string(out)) == "active" {
				if rerr := exec.Command("systemctl", "restart", "dunvex").Run(); rerr == nil {
					fmt.Println("Dunvex updated to", tag, "and the service restarted")
					break
				}
			}
			fmt.Println("Dunvex updated to", tag, "- restart the service: systemctl restart dunvex")
		}
	case "version", "-v", "--version":
		fmt.Println("Dunvex", Version, "by Pedram")
	case "signed": // <version> <list> <signature>
		os.Exit(signedCmd(args, os.Stdout))
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// guard counts the starts of a new version: one that keeps failing to come up
// gives way to the previous one, and its cores to the ones that ran with that.
func guard(home string) {
	_, binDir, _ := paths(home)
	undo := func(version string) { coremgr.PutCoresBack(binDir, version) }
	selfupdate.Guard(undo)
	if selfupdate.Pending() != nil {
		asked := make(chan os.Signal, 1)
		signal.Notify(asked, os.Interrupt, syscall.SIGTERM)
		go heed(asked, os.Exit)
	}
	selfupdate.Overdue(15*time.Minute, func() bool { return setsUp(home) }, undo)
}

// signedCmd says for install.sh in one word whether the list of a release is
// signed by Dunvex: it asks where the server's openssl is too old to read that.
func signedCmd(args []string, out io.Writer) int {
	if len(args) != 3 {
		return 2
	}
	list, _ := os.ReadFile(args[1])
	sig, _ := os.ReadFile(args[2])
	if l, err := release.Open(list, sig); err != nil || l.Version != args[0] {
		fmt.Fprintln(out, "not signed")
		return 1
	}
	fmt.Fprintln(out, "signed")
	return 0
}

func usage() {
	fmt.Print(`Dunvex ` + Version + ` — VPN panel by Pedram

Usage: dunvex [--home DIR] <command>

  serve                 run the panel (default)
  setup [flags]         first-time setup: create admin, pick port/path, install cores
  info                  show panel address and admin user
  admin <user> <pass>   reset the admin username and password
  set <key> <value>     change a setting (panel_port, panel_path, sub_path, domain, host)
  core install          download the cores that belong to this version, and the GeoIP data
  geoip [update]        show (or download) the offline country data for the map
  warp [on|check|off]   Cloudflare WARP for this server (choose what uses it in the panel: Routing)
  clock                 how this server's clock is kept (NTP, or Dunvex from HTTPS sites); changes nothing
  node <init|serve|token|reset>   run protocols for a panel on this server (see: dunvex node)
  db [status|install-postgres|migrate-to-postgres|backup|restore]
                        the PostgreSQL database (see: dunvex db help)
  menu                  interactive control centre for SSH (status, users, logs, restart, update…)
  login-menu [on|off]   open that menu by itself when root logs in over SSH (on by default)
  qr <text>             print a QR code in the terminal
  update                update Dunvex itself
  version               print version
`)
}

func paths(home string) (db, bin, run string) {
	return filepath.Join(home, "data.db"), filepath.Join(home, "bin"), filepath.Join(home, "run")
}

// ensureDefaults creates the first admin and random secrets when missing.
func ensureDefaults(st *store.Store) (user, pass string, created bool) {
	if st.GetSetting("panel_port", "") == "" {
		// 443 when free: the panel, the subscription page and Reality share it
		// through the edge router, so a server needs one open port and looks
		// like any other HTTPS site
		port := 443
		if !util.FreePort(port) {
			port = randomPort()
		}
		st.SetSetting("panel_port", strconv.Itoa(port))
	}
	if st.GetSetting("panel_path", "") == "" {
		st.SetSetting("panel_path", "/"+util.RandomLower(12)+"/")
	}
	if st.GetSetting("sub_path", "") == "" {
		st.SetSetting("sub_path", "/"+util.RandomLower(8)+"/")
	}
	// no random password: the owner chooses one on the first visit, through a one-time link
	if st.NoAdmin() && st.GetSetting("setup_token", "") == "" {
		st.SetSetting("setup_token", util.RandomString(32))
		created = true
	}
	return
}

// setupLink is the one-time first-run link, or "" when the owner already exists.
func setupLink(st *store.Store, panel string) string {
	tok := st.GetSetting("setup_token", "")
	if tok == "" || !st.NoAdmin() {
		return ""
	}
	return panel + "#/setup/" + tok
}

// checkPanelPort says whether the panel may move to port: the inbounds already
// there must be able to share it, and no other program may hold it.
func checkPanelPort(st *store.Store, port int) error {
	if strconv.Itoa(port) == st.GetSetting("panel_port", "") {
		return nil
	}
	all, _ := st.Inbounds()
	var list []*store.Inbound
	for _, in := range all {
		if in.NodeID == 0 {
			list = append(list, in)
		}
	}
	if msg := protocol.PanelPortConflict(list, port); msg != "" {
		return errors.New(msg)
	}
	if !protocol.UsesPort(list, port) && !util.FreePort(port) {
		return fmt.Errorf("port %d is used by another program on this server", port)
	}
	return nil
}

// listenEdge opens the shared port, waiting a little for a previous process
// (or a core that used to listen there) to let it go.
func listenEdge(addr string) (*edge.Router, error) {
	var err error
	for i := 0; i < 30; i++ {
		var r *edge.Router
		if r, err = edge.Listen(addr); err == nil {
			return r, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil, err
}

func randomPort() int {
	for i := 0; i < 50; i++ {
		b := util.RandomBytes(2)
		p := 10000 + (int(b[0])<<8|int(b[1]))%50000
		if util.FreePort(p) {
			return p
		}
	}
	return 2096
}

func serve(home string) error {
	st, err := openService(home)
	if err != nil {
		return err
	}
	defer st.Close()
	ensureDefaults(st)
	upgradeInbounds(st)
	ensureLoginMenu(home)
	if st.NoAdmin() {
		log.Printf("first-run setup is waiting: run `dunvex info` on this server for the one-time setup link")
	}
	_, binDir, runDir := paths(home)
	takeCores(st, binDir)
	sys := sysinfo.NewSampler()
	srv := &server.Server{Home: home, Version: Version, St: st, Sys: sys}
	srv.Clock = clockkeeper.New(clockkeeper.Options{Config: srv.ClockConfig}) // started by RunClock
	mgr := engine.NewManager(st, binDir, runDir, func() protocol.Env { return srv.Env() })
	mgr.InstallUsque = func() error { _, err := coremgr.InstallUsque(binDir); return err }
	mgr.Names = resolver.New(log.Printf)
	srv.Mgr = mgr
	coremgr.Ways = srv.WaysToGitHub // where the direct one is blocked
	if ui, err := fs.Sub(web.Dist, "dist"); err == nil {
		srv.UI = ui
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	toStop.Store((*func())(&stop))
	srv.Ending = ctx.Done()
	again := false
	srv.Restart = func() {
		again = true
		selfupdate.Stopped()
		stop()
	}

	go followAddress(sys.PublicIP(), sys, st, mgr.RequestApply)
	bill := &billing.Service{St: st, NewUser: srv.NewUser, Apply: mgr.RequestApply, ReceiptDir: srv.ReceiptDir()}
	srv.Bill = bill
	go bill.Run(ctx)

	// the live events also travel through PostgreSQL (LISTEN/NOTIFY), so every
	// panel process on this database sends them to its streams
	if _, err := pgbus.Start(ctx, st.DSN(), st.DB, srv.LiveHub()); err != nil {
		log.Printf("live events: PostgreSQL LISTEN/NOTIFY is not available (%v); this process's streams only", err)
	}
	// the periodic and background work on the job queue (River, in PostgreSQL)
	var tg *bot.Bot
	periodic, tasks := srv.JobList(func() {
		if tg != nil {
			tg.Tick()
		}
	})
	if runner, err := jobs.Start(ctx, st.DSN(), st.DB, periodic, tasks); err != nil {
		log.Printf("job queue: %v; the periodic work runs in this process's own loops", err)
	} else {
		srv.Jobs = runner
		mgr.GuardByJobs = true
		defer runner.Stop()
	}
	tg = bot.New(bot.Deps{Ticks: srv.Jobs != nil, St: st, Mgr: mgr, Sys: sys, Version: Version, NewUser: srv.NewUser, Bill: bill,
		SubURL:     func(u *store.User) string { return srv.SubURL(nil, u) },
		ShopURL:    func() string { return srv.ShopURL(nil) },
		SupportDir: srv.SupportDir(), Emergency: srv.EmergencyPack})
	srv.Bot = tg
	tg.Start()
	// every event also goes to the webhooks (and is counted for the metrics)
	srv.Hooks = &webhook.Sender{St: st, Version: Version, Panel: func() string { return st.GetSetting("sub_title", "Dunvex") }}
	prevLog := st.OnLog
	st.OnLog = func(kind, msg string) {
		if prevLog != nil {
			prevLog(kind, msg)
		}
		srv.OnEvent(kind, msg)
	}

	// the panel's port is shared: Reality inbounds on it are reached by SNI,
	// everything else (panel, subscription page, probes) gets the panel
	panelPort, _ := strconv.Atoi(st.GetSetting("panel_port", "2096"))
	addr := os.Getenv("DUNVEX_LISTEN") + ":" + strconv.Itoa(panelPort)
	router, err := listenEdge(addr)
	if err != nil {
		return fmt.Errorf("panel port %d: %w", panelPort, err)
	}
	srv.InitDomains() // the older domain settings become the Domains page's list (once)
	env := srv.Env()
	cert, key := env.CertFile, env.KeyFile
	useTLS := st.GetSetting("panel_tls", "false") == "true" && util.FileExists(cert) && util.FileExists(key)
	router.PanelTLS = useTLS
	mgr.SharedPort = func() int { return panelPort }
	mgr.PanelTLS = func() bool { return useTLS } // the CDN protocols share the panel's port only behind HTTPS
	mgr.OnRoutes = router.SetRoutes
	// TrustTunnel's QUIC when it shares the panel's port: the public UDP port
	// is passed on to its loopback port
	quic := relay.New(nil)
	defer quic.Close()
	mgr.OnUDP = func(m map[int]string) {
		var list []relay.Forward
		for port, addr := range m {
			list = append(list, relay.Forward{Name: "TrustTunnel (HTTP/3)", Listen: port, Network: "udp", Target: addr})
		}
		for _, s := range quic.Stats() {
			if !s.Listening { // a port that could not be opened is tried again
				quic.Apply(nil)
				break
			}
		}
		quic.Apply(list)
	}
	mgr.ClientOf = router.ClientOf
	mgr.OnApplied = func() {
		srv.KickNodes()     // other servers follow every change
		srv.ApplyOldLinks() // another panel's old links: a CDN front may have taken or left their port
	}
	mgr.NoticeBrand = srv.NoticeBrand // the notice pages are signed with the panel's name, shop and support
	go router.Serve()
	if b := selfupdate.RolledBack(); b != nil {
		srv.WentBack(b)
	}
	engine.EnsureHealthKey(st)                           // the config check's user, on this server and (synced) on the nodes
	go srv.Prove(ctx.Done(), panelAnswers(addr, useTLS)) // a new version is kept once everything works again
	stopMgr := make(chan struct{})
	mgrDone := make(chan struct{})
	go func() { mgr.Run(stopMgr); close(mgrDone) }()
	go keepGeoIP(home, stopMgr)
	go srv.RunCertRenewal(stopMgr)
	srv.Tunnels = relay.NewTunnels(os.Getenv("DUNVEX_LISTEN")) // links to reverse relays in front of this server
	defer srv.Tunnels.Close()
	mgr.Alias = srv.Tunnels.ResolveAlias // users through a relay are seen at their own address
	// Bridge carriers that end on this server: its certificate, its DNS zone
	panelShutdownWiring(mgr, srv.CertPaths)
	go srv.RunNodes(stopMgr)
	go srv.RunNightly(stopMgr)   // the update of this panel and its servers, every night at four
	go srv.RunArchive(stopMgr)   // PostgreSQL's archive, so that it never fills the disk
	go srv.RunClock(stopMgr)     // this server's clock, kept where NTP is blocked
	go srv.RunAnalytics(stopMgr) // the notice pages' view counts, kept across restarts
	go srv.RunLive(stopMgr)      // the live stream's publisher (GET /api/live)
	if srv.Jobs == nil {         // no job queue: the periodic work in loops of this process
		go srv.RunHealthChecks(stopMgr) // config health: every config tested from here
		go srv.RunISP(stopMgr)          // what each operator's traffic rides on, for the subscriptions' order
		go srv.RunBackups(stopMgr)      // automatic backups, kept here and sent off the server
		go srv.RunSeries(stopMgr)       // the analytics series' minutes
		go srv.RunNotices(stopMgr)      // the app notifications' schedule and automatic notices
	}

	srv.ApplyOldLinks() // the ports another panel's old subscription links come to
	defer srv.CloseOldLinks()
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		var err error
		log.Printf("Dunvex %s panel on %s%s (tls=%v, shared with Reality by SNI)", Version, addr, st.GetSetting("panel_path", "/"), useTLS)
		if useTLS {
			hs.TLSConfig = &tls.Config{GetCertificate: srv.PanelCert().GetCertificate}
			err = hs.ServeTLS(router.PanelListener(), "", "")
		} else {
			err = hs.Serve(router.PanelListener())
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("panel server: %v", err)
			stop()
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hs.Shutdown(sctx)
	router.Close()
	close(stopMgr)
	<-mgrDone
	if again {
		startAgain()
	}
	return nil
}

// startAgain starts Dunvex again, after an update the new one: at once and in
// this process, since nobody is served until then. Where that does not work,
// systemd does it two seconds later (Restart=always).
func startAgain() {
	log.Printf("Dunvex could not start itself again, systemd does it: %v", restart.Here())
	os.Exit(3)
}

// followAddress puts right what depends on the server's address when the
// answer comes: the first one of a new server, or another one than before it. A
// server that gets no answer works without it, and says what is missing.
func followAddress(before string, sys *sysinfo.Sampler, st *store.Store, apply func()) {
	<-sys.Asked()
	ip := sys.PublicIP()
	switch {
	case st.GetSetting("host", "") != "" || st.GetSetting("domain", "") != "": // links carry that
	case !sysinfo.Public(ip):
		st.Log("settings", "the public address of this server is not known: the services that tell it do not answer from here. Links need it: enter it in Settings, under Server address")
	case ip != before:
		apply()
	}
}

// goodSite tests a site for Reality's camouflage; tests stand in for it.
var goodSite = func(host string) bool { return tlsmgr.TestSNI(host).OK }

// oneSetup lets one installation at a time fetch the programs and make the
// protocols: one whose connection broke goes on to the end of its step, beside
// the next one that the owner has begun meanwhile.
func oneSetup(home string) (*os.File, error) {
	wait := time.AfterFunc(2*time.Second, func() {
		fmt.Println("• Another installation is still at this step: this one waits for it ...")
	})
	defer wait.Stop()
	return util.LockFile(filepath.Join(home, "setup.lock"))
}

func setup(home string, args []string) error {
	fsf := flag.NewFlagSet("setup", flag.ExitOnError)
	port := fsf.Int("port", 0, "panel port (443 when free, else random; shared with Reality)")
	path := fsf.String("path", "", "panel path (random when empty)")
	user := fsf.String("user", "", "admin username")
	pass := fsf.String("pass", "", "admin password (random when empty)")
	noCores := fsf.Bool("no-cores", false, "skip downloading cores")
	starter := fsf.Bool("starter", true, "turn on every protocol that needs no domain on a fresh install")
	fsf.Parse(args)
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	one, err := oneSetup(home)
	if err != nil {
		return err
	}
	defer one.Close()
	first := *starter && starterOpen(st)
	u, p, _ := ensureDefaults(st)
	if *port > 0 {
		if err := checkPanelPort(st, *port); err != nil {
			return err
		}
		st.SetSetting("panel_port", strconv.Itoa(*port))
	}
	if *path != "" {
		st.SetSetting("panel_path", "/"+strings.Trim(*path, "/")+"/")
	}
	if *pass != "" { // unattended installs may still set the password up front
		if *user == "" {
			*user = "admin"
		}
		h, _ := server.HashPassword(*pass)
		if a, err := st.FirstAdmin(); err == nil {
			st.UpdateAdmin(a.ID, *user, h)
		} else {
			st.UpsertAdmin(*user, h)
		}
		u, p = *user, *pass
		st.SetSetting("setup_token", "")
	}
	_, binDir, _ := paths(home)
	if !*noCores {
		fmt.Println("• Downloading Xray-core ...")
		if v, err := coremgr.InstallXray(binDir); err != nil {
			fmt.Println("  ! Xray:", err)
		} else {
			fmt.Println("  ✓ Xray", v)
		}
		fmt.Println("• Downloading sing-box ...")
		if v, err := coremgr.InstallSingBox(binDir); err != nil {
			fmt.Println("  ! sing-box:", err)
		} else {
			fmt.Println("  ✓ sing-box", v)
		}
		fmt.Println("• Downloading mtg (Telegram proxy) ...")
		if v, err := coremgr.InstallMTG(binDir); err != nil {
			fmt.Println("  ! mtg:", err)
		} else {
			fmt.Println("  ✓ mtg", v)
		}
		fmt.Println("• Downloading amneziawg-go (AmneziaWG) ...")
		if v, err := coremgr.InstallAWG(binDir); err != nil {
			fmt.Println("  ! amneziawg-go:", err)
		} else {
			fmt.Println("  ✓ amneziawg-go", v)
		}
		fmt.Println("• Downloading mita (Mieru) ...")
		if v, err := coremgr.InstallMita(binDir); err != nil {
			fmt.Println("  ! mita:", err)
		} else {
			fmt.Println("  ✓ mita", v)
		}
		fmt.Println("• Downloading the TrustTunnel endpoint ...")
		if v, err := coremgr.InstallTrustTunnel(binDir); err != nil {
			fmt.Println("  ! trusttunnel:", err)
		} else {
			fmt.Println("  ✓ trusttunnel", v)
		}
		fmt.Println("• Downloading GeoIP country data ...")
		if src, err := coremgr.InstallGeoIP(home); err != nil {
			fmt.Println("  ! GeoIP:", err)
		} else {
			fmt.Println("  ✓", src)
		}
	}
	if first {
		fmt.Println("• Turning on the protocols that need no domain ...")
		items := starterInbounds(st, starterEnv{
			binDir: binDir,
			free: func(port int, udp bool) bool {
				if udp {
					return util.FreeUDPPort(port)
				}
				return util.FreePort(port)
			},
			goodSNI:  goodSite,
			icmpOK:   engine.XICMPReady,
			randPort: starterPort,
		})
		st.SetSetting("starter_set", "")
		fmt.Println("  ✓ starter inbounds:", starterLine(items))
		fmt.Println("    " + starterDetails(items))
	} else if list, _ := st.Inbounds(); *starter && len(list) > 0 { // an installation that goes on: the installer opens their ports
		fmt.Println("  ✓ starter inbounds:", starterLine(starterItems(list)))
	}
	printInfo(st, u, p)
	return nil
}

func printInfo(st *store.Store, user, pass string) {
	url := panelURL(st)
	fmt.Println()
	fmt.Println("  ╭──────────────────── Dunvex ────────────────────╮")
	fmt.Println("    Panel:    ", url)
	fmt.Println("    Database: ", engineLine(st))
	if link := setupLink(st, url); link != "" {
		fmt.Println("    Setup:    ", link)
		fmt.Println("    Username:  (you choose it on the first visit)")
		fmt.Println("    Password:  (you choose it on the first visit)")
	} else {
		if user != "" {
			fmt.Println("    Username: ", user)
		} else if a, err := st.FirstAdmin(); err == nil {
			fmt.Println("    Username: ", a.Username)
		}
		if pass != "" {
			fmt.Println("    Password: ", pass)
		} else {
			fmt.Println("    Password:  (unchanged — reset with: dunvex admin <user> <pass>)")
		}
	}
	fmt.Println("  ╰────────────────────────────────────────────────╯")
	fmt.Println()
}

func info(home string) error {
	st, err := openStore(home)
	if err != nil {
		return err
	}
	if isNode(st) { // a node has no panel: show its token or pairing
		st.Close()
		return nodeToken(home, false)
	}
	defer st.Close()
	ensureDefaults(st) // a database that was never set up gets its setup link here
	printInfo(st, "", "")
	return nil
}

func admin(home string, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: dunvex admin <username> [password]")
	}
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	pass := ""
	if len(args) > 1 {
		pass = args[1]
	} else {
		pass = util.RandomString(14)
	}
	h, _ := server.HashPassword(pass)
	// SSH access is the recovery path: it also turns two-step login off
	if a, err := st.FirstAdmin(); err == nil {
		a.Username, a.PasswordHash, a.TOTPSecret, a.Enabled = args[0], h, "", true
		if err := st.SaveAdmin(a); err != nil {
			return err
		}
	} else if err := st.UpsertAdmin(args[0], h); err != nil {
		return err
	}
	st.SetSetting("setup_token", "")
	printInfo(st, args[0], pass)
	fmt.Println("  Two-step login is off for this admin; turn it on again in Settings › Security.")
	return nil
}

func set(home string, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: dunvex set <key> <value>")
	}
	allowed := map[string]bool{"panel_port": true, "panel_path": true, "sub_path": true, "domain": true, "host": true, "panel_tls": true, "sub_base_url": true}
	if !allowed[args[0]] {
		return fmt.Errorf("unknown key %q", args[0])
	}
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	v := args[1]
	if args[0] == "panel_path" || args[0] == "sub_path" {
		v = "/" + strings.Trim(v, "/") + "/"
	}
	if args[0] == "panel_port" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid port %q", v)
		}
		if err := checkPanelPort(st, p); err != nil {
			return err
		}
	}
	if err := st.SetSetting(args[0], v); err != nil {
		return err
	}
	fmt.Println("saved; restart the service to apply: systemctl restart dunvex")
	return nil
}

func core(home string, args []string) error {
	_, binDir, runDir := paths(home)
	if len(args) > 0 && args[0] == "prepare" {
		if len(args) > 1 { // what they have to leave free on the disk
			coremgr.Leave, _ = strconv.ParseInt(args[1], 10, 64)
		}
		return prepareCores(binDir, runDir)
	}
	if len(args) == 0 || args[0] != "install" {
		return errors.New("usage: dunvex core install")
	}
	for _, p := range corePrograms {
		v, err := p.install(binDir)
		switch {
		case err != nil && !p.optional:
			return fmt.Errorf("%s: %w", p.name, err)
		case err != nil:
			fmt.Printf("! %s: %v\n", p.name, err)
		default:
			fmt.Println("✓", p.name, v)
		}
	}
	if src, err := coremgr.InstallGeoIP(home); err != nil {
		fmt.Println("! GeoIP:", err)
	} else {
		fmt.Println("✓ GeoIP", src)
	}
	return nil
}

// prepareCores is what a running Dunvex asks of the one that is going to take
// its place: to fetch the cores that belong to it and to try them with this
// server's configs (coremgr.ReadyBy reads what it says). The database still
// belongs to the other one, so it is not opened here.
func prepareCores(binDir, runDir string) error {
	coremgr.Ways = coremgr.Borrowed
	left, err := coremgr.MakeReady(binDir, runDir, func(name, dir string) error { return engine.Try(name, dir, binDir, runDir) })
	if err != nil {
		return err
	}
	for _, name := range coremgr.Waiting(binDir) {
		fmt.Println("ready", name)
	}
	for _, name := range slices.Sorted(maps.Keys(left)) {
		fmt.Println("left", name, strings.Join(strings.Fields(left[name].Error()), " "))
	}
	return nil
}

// takeCores puts the cores that prepareCores fetched for this version into use.
func takeCores(st *store.Store, binDir string) {
	server.NewCores(st, Version, coremgr.TakeCores(binDir, Version))
}

// geoipCmd shows the offline country data, or downloads it with "update".
func geoipCmd(home string, args []string) error {
	if len(args) > 0 && args[0] == "update" {
		src, err := coremgr.InstallGeoIP(home)
		if err != nil {
			return err
		}
		fmt.Println("✓", src)
		return nil
	} else if len(args) > 0 {
		return errors.New("usage: dunvex geoip [update]")
	}
	l := &geoip.Loader{Paths: []string{filepath.Join(home, coremgr.GeoIPFile), filepath.Join(home, "bin", "geoip.dat")}}
	db, err := l.Get()
	if err != nil {
		return fmt.Errorf("%v; run: dunvex geoip update", err)
	}
	v4, v6 := db.Ranges()
	fmt.Println(db.Source)
	fmt.Printf("%d countries · %d IPv4 + %d IPv6 ranges\n", db.Countries(), v4, v6)
	return nil
}

// keepGeoIP fetches the country data when it is missing or older than 40
// days (each release publishes a fresh copy), and checks again every day.
func keepGeoIP(home string, stop <-chan struct{}) {
	for {
		st, err := os.Stat(filepath.Join(home, coremgr.GeoIPFile))
		_, cityErr := os.Stat(filepath.Join(home, coremgr.GeoCityFile))
		// the city file is newer than some releases: ask again for it at most daily
		if err != nil || time.Since(st.ModTime()) > 40*24*time.Hour || (cityErr != nil && time.Since(st.ModTime()) > 24*time.Hour) {
			if src, err := coremgr.InstallGeoIP(home); err != nil {
				log.Printf("GeoIP data: %v", err)
			} else {
				log.Printf("GeoIP data updated: %s", src)
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(24 * time.Hour):
		}
	}
}
