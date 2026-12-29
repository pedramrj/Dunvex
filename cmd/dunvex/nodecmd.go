package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// isNode reports whether this home belongs to a node (not a panel).
func isNode(st *store.Store) bool { return st.GetSetting("node_epoch", "") != "" }

func nodeCmd(home string, args []string) error {
	sub := "help"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "init":
		return nodeInit(home, args)
	case "serve", "run":
		selfupdate.Guard() // a new version that keeps failing to come up gives way to the previous one
		return nodeServe(home)
	case "token":
		return nodeToken(home, false)
	case "reset":
		return nodeToken(home, true)
	}
	fmt.Print(`Dunvex node: run protocols for a panel on another server.

  dunvex node init [--port 62050] [--host IP] [--no-cores]   prepare this server and print its token
  dunvex node init --join CODE                               join the panel this code came from, through any firewall
  dunvex node serve                                           run the node (systemd does this)
  dunvex node token                                           show the token again (until a panel pairs)
  dunvex node reset                                           forget the panel and make a new token

Paste the token in the panel under Servers › Add server.
`)
	return nil
}

func nodePort(st *store.Store) int {
	p, _ := strconv.Atoi(st.GetSetting("node_port", ""))
	if p < 1 || p > 65535 {
		p = node.DefaultPort
	}
	return p
}

func nodeHost(st *store.Store) string {
	if h := st.GetSetting("node_host", ""); h != "" {
		return h
	}
	if ip := sysinfo.DetectPublicIP(); ip != "" {
		return ip
	}
	return "127.0.0.1"
}

// printJoin says what happens next on a server joining its panel by itself.
func printJoin(j node.Join) {
	host := j.URL
	if u, err := url.Parse(j.URL); err == nil {
		host = u.Hostname()
	}
	fmt.Println()
	fmt.Println("  ╭──────────────── Dunvex node ────────────────╮")
	fmt.Println("    Panel:    ", host)
	fmt.Println("    Joining:   this server adds itself to the panel,")
	fmt.Println("               through any firewall: watch Servers")
	fmt.Println("  ╰──────────────────────────────────────────────╯")
	fmt.Println()
}

func printToken(tok node.Token) {
	fmt.Println()
	fmt.Println("  ╭──────────────── Dunvex node ────────────────╮")
	fmt.Println("    Agent:    ", tok.Addr)
	fmt.Println("    Token:    ", tok.String())
	fmt.Println("    Next:      panel › Servers › Add server, paste the token")
	fmt.Println("  ╰──────────────────────────────────────────────╯")
	fmt.Println()
}

func nodeInit(home string, args []string) error {
	fs := flag.NewFlagSet("node init", flag.ExitOnError)
	port := fs.Int("port", 0, "agent port (62050 when 0)")
	host := fs.String("host", "", "address the panel reaches this server at (public IP when empty)")
	noCores := fs.Bool("no-cores", false, "skip downloading Xray and sing-box")
	joinCode := fs.String("join", "", "join the panel this code came from (Servers › Add server): the server adds itself, through any firewall")
	fs.Parse(args)
	var join node.Join
	if *joinCode != "" {
		j, err := node.ParseJoin(*joinCode) // before the downloads: a bad code fails at once
		if err != nil {
			return err
		}
		join = j
	}
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	if !st.NoAdmin() {
		return errors.New("this server runs a panel; a node needs its own server (or another --home)")
	}
	one, err := oneSetup(home)
	if err != nil {
		return err
	}
	defer one.Close()
	if *port > 0 {
		st.SetSetting("node_port", strconv.Itoa(*port))
	}
	if *host != "" {
		st.SetSetting("node_host", *host)
	}
	if !*noCores {
		_, binDir, _ := paths(home)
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
	}
	tok, err := node.Init(st, filepath.Join(home, "certs"), nodeHost(st), nodePort(st), false)
	if err != nil {
		return err
	}
	if join.URL != "" {
		if err := node.JoinWith(st, join); err != nil {
			return err
		}
		printJoin(join)
		return nil
	}
	if node.Paired(st) {
		fmt.Println("This node is already paired with a panel. To pair it with another one: dunvex node reset")
		return nil
	}
	printToken(tok)
	return nil
}

func nodeToken(home string, reset bool) error {
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	if !isNode(st) {
		return errors.New("this server is not a node yet: dunvex node init")
	}
	if node.Paired(st) && !reset {
		fmt.Println("This node is paired with a panel. To pair it with another one: dunvex node reset")
		return nil
	}
	tok, err := node.Init(st, filepath.Join(home, "certs"), nodeHost(st), nodePort(st), reset)
	if err != nil {
		return err
	}
	if reset {
		fmt.Println("The old panel can no longer reach this node.")
	}
	printToken(tok)
	return nil
}

// nodeServe runs the cores and the agent the panel talks to.
func nodeServe(home string) error {
	st, err := openService(home)
	if err != nil {
		return err
	}
	defer st.Close()
	ensureLoginMenu(home)
	if !isNode(st) {
		return errors.New("this server is not a node yet: dunvex node init")
	}
	noMoments(st)
	certDir := filepath.Join(home, "certs")
	cert, fp, err := node.LoadOrCreateCert(certDir, "agent", "dunvex-node")
	if err != nil {
		return err
	}
	_, binDir, runDir := paths(home)
	sys := sysinfo.NewSampler()
	// protocols that need TLS use the node's Let's Encrypt certificate once it
	// has a domain and one was issued; until then a self-signed one links pin
	env := func() protocol.Env { return node.EnvFor(st, certDir, nodeHost(st), os.Getenv("DUNVEX_LISTEN")) }
	mgr := engine.NewManager(st, binDir, runDir, env)
	mgr.InstallUsque = func() error { _, err := coremgr.InstallUsque(binDir); return err }
	mgr.Names = resolver.New(log.Printf)
	rl := relay.New(map[int]string{nodePort(st): "the Dunvex agent"})
	defer rl.Close()
	rl.SetCert(cert) // a reverse tunnel serves the agent's certificate, which the panel pins
	tunnels := relay.NewTunnels(os.Getenv("DUNVEX_LISTEN"))
	defer tunnels.Close()
	mgr.Alias = tunnels.ResolveAlias // users through a relay are seen at their own address
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	restart := false
	prober := relay.NewProber() // "seen from" the relay's country: idle until the panel sends a relay its targets

	// a relay watches its own network for a shutdown; idle on other servers
	netw := shutdownWiring(mgr, rl, cert, certDir)
	agent := &node.Agent{Version: Version, St: st, Mgr: mgr, Sys: sys, Env: env, Relay: rl, Tunnels: tunnels, Prober: prober, Net: netw, CertDir: certDir,
		Restart: func() { restart = true; stop() }} // systemd starts the new binary (Restart=always)
	agent.RestoreForwards()
	// the server's clock, kept from HTTPS sites where NTP is blocked: as the
	// panel said last until it calls (in a shutdown it may not)
	agent.Clock = clockkeeper.New(clockkeeper.Options{})
	agent.RestoreClock()

	stopMgr := make(chan struct{})
	mgrDone := make(chan struct{})
	go func() { mgr.Run(stopMgr); close(mgrDone) }()
	go agent.RunCerts(stopMgr)
	go agent.Clock.Run(stopMgr)
	go prober.Run(stopMgr)
	go netw.Run(stopMgr, func(ctx context.Context, cfg relay.NetConfig) relay.Round {
		return relay.ProbeRound(ctx, cfg, rl.BridgeHealth)
	})

	addr := os.Getenv("DUNVEX_LISTEN") + ":" + strconv.Itoa(nodePort(st))
	hs := &http.Server{Addr: addr, Handler: agent.Handler(), TLSConfig: agent.TLSConfig(cert),
		ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second}
	go agent.RunLink(stopMgr, hs, fp) // the link to the panel, so it reaches this server through any firewall
	go func() {
		paired := "waiting for a panel to pair (dunvex node token)"
		if node.Paired(st) {
			paired = "paired"
		}
		log.Printf("Dunvex %s node agent on %s (%s)", Version, addr, paired)
		if err := hs.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("node agent: %v", err)
			stop()
		}
	}()
	// a new version proves itself by running with its database and its port: then it is kept
	if rb := selfupdate.RolledBack(); rb != "" {
		st.Log("update", "a new version did not come up, so the previous one came back (%s)", strings.TrimSpace(rb))
	}
	go func() {
		select {
		case <-time.After(selfupdate.HealthyAfter):
			selfupdate.MarkGood()
		case <-ctx.Done():
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hs.Shutdown(sctx)
	close(stopMgr)
	<-mgrDone
	if restart {
		st.Close()
		os.Exit(3)
	}
	return nil
}
