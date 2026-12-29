package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"rsc.io/qr"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
	"github.com/pedramrj/dunvex/internal/util"
)

type handler func(w http.ResponseWriter, r *http.Request)

func (s *Server) apiMux() http.Handler {
	mux := http.NewServeMux()
	R, A, O := store.RoleReseller, store.RoleAdmin, store.RoleOwner
	h := func(pattern, role string, fn handler) { mux.Handle(pattern, s.need(role, fn)) }

	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /login/passkey/begin", s.beginPasskeyLogin)
	mux.HandleFunc("POST /login/passkey/finish", s.finishPasskeyLogin)
	mux.HandleFunc("GET /setup-state", s.setupState)
	mux.HandleFunc("POST /setup", s.firstSetup)
	h("POST /logout", R, s.logout)
	h("GET /me", R, s.me)
	h("PUT /account", R, s.updateAccount)
	h("PUT /account/prefs", R, s.updatePrefs) // the admin's language, calendar and time zone (world.go)
	h("POST /account/2fa/setup", R, s.totpSetup)
	h("POST /account/2fa/enable", R, s.totpEnable)
	h("POST /account/2fa/disable", R, s.totpDisable)
	h("GET /account/passkeys", R, s.listPasskeys)
	h("POST /account/passkeys/begin", R, s.beginPasskeyRegistration)
	h("POST /account/passkeys/finish", R, s.finishPasskeyRegistration)
	h("DELETE /account/passkeys/{id}", R, s.deletePasskey)
	h("GET /account/sessions", R, s.listSessions)
	h("DELETE /account/sessions/{id}", R, s.endSession)
	h("POST /account/sessions/others", R, s.endOtherSessions)
	h("GET /account/keys", R, s.listKeys)
	h("POST /account/keys", R, s.createKey)
	h("DELETE /account/keys/{id}", R, s.deleteKey)
	h("POST /account/step-up", R, s.stepUp)

	h("GET /overview", R, s.overview)
	h("GET /status", R, s.status)
	h("GET /diagnostics", R, s.diagnostics) // for a report to the makers of Dunvex (report.go)
	h("GET /analytics", A, s.analytics)
	h("GET /analytics/drill", A, s.analyticsDrill)
	h("GET /analytics/live", A, s.analyticsLive)
	h("GET /analytics/series", R, s.analyticsSeries) // docs/ANALYTICS.md: resellers get their users' traffic
	h("GET /analytics/top", R, s.analyticsTop)
	h("GET /analytics/retention", O, s.seriesRetention)
	h("PUT /analytics/retention", O, s.seriesRetention)
	h("GET /live", R, s.liveStream)
	h("GET /events", A, s.events)
	h("GET /network/geo", A, s.geo)
	h("GET /network/clients", A, s.clients)
	h("GET /network/users", R, s.usersMap)
	h("GET /network/operators", R, s.operatorsView)
	h("GET /network/replay", A, s.replayList)
	h("GET /network/replay/{t}", A, s.replayAt)

	h("GET /nodes", A, s.listNodes)
	h("POST /nodes", O, s.createNode)
	h("POST /nodes/joins", O, s.createJoin)        // a one-line install that adds the server by itself
	h("GET /nodes/joins/{id}", O, s.joinState)     // waiting, joined or expired
	h("DELETE /nodes/joins/{id}", O, s.cancelJoin) // take the code back
	h("PUT /nodes/{id}", O, s.updateNode)
	h("PUT /server/name", O, s.renameServer) // this server's own name, as a node has one
	h("DELETE /nodes/{id}", O, s.deleteNode)
	h("POST /nodes/{id}/sync", A, s.syncNodeNow)
	h("PUT /nodes/{id}/names", O, s.putNodeNames)
	h("POST /nodes/{id}/point", O, s.pointNodeName)
	h("POST /nodes/{id}/update", O, s.updateNodeVersion)
	h("PUT /nodes/{id}/network", O, s.putNodeNetwork) // a bridge relay's network watch held or let go (shutdown.go)
	h("POST /nodes/update", O, s.updateAllNodes)

	h("GET /users", R, s.listUsers)
	h("GET /users/tags", R, s.userTags)
	h("POST /users", R, s.createUsers)
	h("POST /users/bulk", R, s.bulkUsers)
	h("GET /users/{id}", R, s.getUser)
	h("PUT /users/{id}", R, s.updateUser)
	h("DELETE /users/{id}", R, s.deleteUser)
	h("POST /users/{id}/reset", R, s.resetUser)
	h("POST /users/{id}/regenerate", R, s.regenerateUser)
	h("GET /users/{id}/usage", R, s.userUsage)
	h("GET /users/{id}/configs", R, s.userConfigs)
	h("POST /users/{id}/renew", R, s.renewUser)

	h("GET /billing", A, s.billingSummary)
	h("PUT /billing/settings", O, s.putBillingSettings)
	h("GET /billing/plans", R, s.listPlans)
	h("POST /billing/plans", A, s.savePlan)
	h("PUT /billing/plans/{id}", A, s.savePlan)
	h("DELETE /billing/plans/{id}", A, s.deletePlan)
	h("GET /billing/orders", R, s.listOrders)
	h("GET /billing/orders/totals", R, s.orderTotals)
	h("GET /billing/orders/export", R, s.exportOrders)
	h("POST /billing/orders", A, s.recordSale)
	h("POST /billing/orders/{id}/approve", A, s.approveOrder)
	h("POST /billing/orders/{id}/reject", A, s.rejectOrder)
	h("POST /billing/orders/{id}/cancel", A, s.cancelOrder)
	h("GET /billing/orders/{id}/receipt", A, s.orderReceipt)
	h("GET /billing/wallets", O, s.listWallets)
	h("GET /billing/wallets/{id}", O, s.walletHistory)
	h("POST /billing/wallets/{id}", O, s.adjustWallet)
	h("GET /wallet", R, s.myWallet)
	h("GET /wallet/history", R, s.myWalletHistory)
	h("POST /wallet/topup", R, s.topUp)

	h("GET /presets", A, func(w http.ResponseWriter, r *http.Request) {
		// ?lang= gives the English texts in another language where they have one
		lang := i18n.Normalize(r.URL.Query().Get("lang"))
		all := protocol.All()
		if lang == "" || lang == "fa" || lang == "en" {
			writeJSON(w, 200, all)
			return
		}
		out := make([]protocol.Preset, len(all))
		for i, p := range all {
			out[i] = p.In(lang)
		}
		writeJSON(w, 200, out)
	})
	h("GET /presets/ready", A, s.presetsReady)
	h("GET /inbounds", A, s.listInbounds)
	h("GET /inbounds/{id}/names", A, s.inboundNames)
	h("PUT /inbounds/{id}/entries", A, s.putInboundEntries)
	h("GET /entries", A, s.getEntries)
	h("PUT /entries", A, s.putEntries)
	h("POST /inbounds", A, s.createInbound)
	h("GET /privacy", A, s.getPrivacy) // the privacy questions that wait for the owner (privacy.go)
	h("POST /privacy", A, s.answerPrivacy)
	h("PUT /inbounds/{id}", A, s.updateInbound)
	h("DELETE /inbounds/{id}", A, s.deleteInbound)
	h("POST /tools/sni", A, s.testSNI)
	h("GET /tools/qr", R, s.qrCode)

	h("GET /admins", O, s.listAdmins)
	h("POST /admins", O, s.createAdmin)
	h("PUT /admins/{id}", O, s.updateAdminH)
	h("DELETE /admins/{id}", O, s.deleteAdminH)

	h("GET /settings", O, s.getSettings)
	h("PUT /settings", O, s.putSettings)
	h("POST /settings/cert", O, s.obtainCert)
	h("GET /domains", O, s.getDomains)
	h("PUT /domains", O, s.putDomains)
	h("POST /domains/check", O, s.checkDomains)
	h("GET /domains/cert", O, s.getCert)
	h("POST /domains/cert", O, s.postCert)
	h("PUT /domains/cloudflare", O, s.putCloudflare)
	h("POST /domains/point", O, s.pointDomain)
	h("POST /settings/telegram/test", O, s.telegramTest)
	h("GET /trial", O, s.getTrial)
	h("PUT /trial", O, s.putTrial)
	h("GET /broadcasts", R, s.getBroadcasts)
	h("POST /broadcasts", R, s.postBroadcast)
	h("POST /broadcasts/count", R, s.countBroadcast)
	h("POST /broadcasts/{id}/cancel", R, s.cancelBroadcast)
	h("POST /broadcasts/app/{id}/cancel", R, s.cancelNotice) // the Dunvex app's notifications (notify.go)
	h("GET /notify/settings", O, s.getNotifySettings)
	h("PUT /notify/settings", O, s.putNotifySettings)
	h("GET /support", R, s.getSupport)
	h("GET /support/unread", R, s.supportUnread)
	h("GET /support/settings", O, s.getSupportSettings)
	h("PUT /support/settings", O, s.putSupportSettings)
	h("GET /support/threads/{id}", R, s.getSupportThread)
	h("PUT /support/threads/{id}", R, s.putSupportThread)
	h("DELETE /support/threads/{id}", R, s.deleteSupportThread)
	h("POST /support/threads/{id}/seen", R, s.seenSupport)
	h("POST /support/threads/{id}/reply", R, s.replySupport)
	h("POST /support/threads/{id}/typing", R, s.typingSupport)
	h("GET /support/photos/{name}", R, s.supportPhoto)

	h("GET /routing", O, s.getRouting)
	h("POST /routing/guard/update", O, s.updateGuard)
	h("GET /notice/preview", R, s.noticePreview)
	h("PUT /routing", O, s.putRouting)
	h("POST /routing/warp", O, s.registerWarp)
	h("DELETE /routing/warp", O, s.removeWarp)
	h("POST /routing/warp/license", O, s.warpLicense)
	h("POST /routing/warp/check", O, s.checkWarp)
	h("GET /webhooks", O, s.listHooks)
	h("POST /webhooks", O, s.createHook)
	h("PUT /webhooks/{id}", O, s.updateHook)
	h("DELETE /webhooks/{id}", O, s.deleteHook)
	h("POST /webhooks/{id}/test", O, s.testHook)
	h("GET /webhooks/{id}/deliveries", O, s.hookDeliveries)
	h("GET /metrics", A, s.metrics)
	h("GET /health", A, s.getHealth)
	h("POST /health/check", A, s.postHealthCheck)
	// the signals from the served countries (iran.go); /iran is their older name
	for _, base := range []string{"/signals", "/iran"} {
		h("GET "+base, A, s.getIran)
		h("PUT "+base, O, s.putIran)
		h("POST "+base+"/check", A, s.postIranCheck)
		h("POST "+base+"/wear/{id}/reset", O, s.resetWear)
	}
	h("GET /regions", A, s.getRegions)
	h("PUT /regions", O, s.putRegions)
	h("GET /cdn", O, s.getCDN)
	h("PUT /cdn", O, s.putCDN)
	h("POST /cdn/check", O, s.checkCDN)
	h("POST /cdn/cloudflare", O, s.setupCloudflare)

	h("GET /cores", A, s.cores)
	h("POST /cores/{name}/install", O, s.installCore)
	h("POST /cores/apply", A, s.applyCores)
	h("GET /cores/{name}/logs", A, s.coreLogs)
	h("GET /cores/{name}/config", O, s.coreConfig)

	h("GET /audit", O, s.getAudit)
	h("GET /backup", O, s.backup)
	// every restore replaces the whole database (admins and API keys included): a signed-in person only
	hs := func(pattern, role string, fn handler) { mux.Handle(pattern, s.needSession(role, fn)) }
	hs("GET /restore", O, s.mayRestore)
	hs("POST /restore", O, s.restore)
	h("GET /backups", O, s.getBackups)
	h("POST /backups", O, s.makeBackup)
	h("PUT /backups/settings", O, s.putBackupSettings)
	h("POST /backups/check-bucket", O, s.checkBucket)
	h("GET /backups/{name}", O, s.downloadBackup)
	h("DELETE /backups/{name}", O, s.deleteBackup)
	hs("POST /backups/{name}/restore", O, s.restoreStored)
	h("GET /backups/pitr", O, s.getPITR)
	hs("POST /backups/pitr/restore", O, s.restorePITR)
	h("POST /backups/pitr/backup", O, s.backupPITR)
	// users from another panel, their old links kept working (migrateapi.go)
	h("GET /migrate", O, s.getMigrations)
	h("POST /migrate/read", O, s.readMigration)
	hs("POST /migrate/import", O, s.importMigration)
	h("DELETE /migrate/{id}", O, s.deleteMigration)
	h("GET /update", O, s.checkUpdate)
	h("GET /versions", A, s.getVersions)
	h("POST /versions/update", O, s.updateEverything)
	h("POST /update", O, s.selfUpdate)
	return mux
}

// ---------------------------------------------------------------- auth

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.tooManyFailures(ip) {
		fail(w, http.StatusTooManyRequests, "too many attempts, try again in a few minutes")
		return
	}
	var in struct{ Username, Password, Code string }
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if s.SetupPending() {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "finish the first-run setup: open the setup link from the install (dunvex info shows it)", "needSetup": true})
		return
	}
	a, err := s.St.AdminByName(strings.TrimSpace(in.Username))
	if err != nil || !a.Enabled || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(in.Password)) != nil {
		s.recordFailure(ip)
		s.logFailure(ip, strings.TrimSpace(in.Username), "wrong password")
		time.Sleep(600 * time.Millisecond)
		fail(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	if a.TOTPSecret != "" {
		if strings.TrimSpace(in.Code) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "enter the 6-digit code from your authenticator app", "need2fa": true})
			return
		}
		if !s.totpOK(a, a.TOTPSecret, in.Code) {
			s.recordFailure(ip)
			s.logFailure(ip, a.Username, "wrong two-step code")
			time.Sleep(600 * time.Millisecond)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "the code is not right", "need2fa": true})
			return
		}
	}
	s.issueSession(w, r, a)
	s.St.Log("auth", "admin %s signed in from %s", a.Username, ip)
	writeJSON(w, 200, a)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if sid := sessionOf(r); sid != "" {
		s.St.DeleteSession(sid)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: s.PanelPath(), MaxAge: -1, HttpOnly: true})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	set := billing.LoadSettings(s.St)
	// what the panel needs to write amounts: the shop's own currency, the
	// ones it sells in, the ones the owner added and an older panel's label
	out := map[string]any{"admin": a, "version": s.Version, "money": map[string]any{
		"base": set.CurrencyCode, "currencies": set.Currencies, "custom": set.CustomCurrencies, "label": set.Currency}}
	if a.Role == store.RoleReseller {
		out["quota"] = s.quota(a, 0)
	}
	if a.Role == store.RoleOwner || a.Role == store.RoleAdmin {
		out["names"] = s.ownNames() // the others see a server's name only inside a link
	}
	writeJSON(w, 200, out)
}

func (s *Server) updateAccount(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	var in struct{ Username, CurrentPassword, NewPassword string }
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(in.CurrentPassword)) != nil {
		fail(w, 400, "current password is wrong")
		return
	}
	name := strings.TrimSpace(in.Username)
	if name == "" {
		name = a.Username
	}
	hash := a.PasswordHash
	if in.NewPassword != "" {
		if len(in.NewPassword) < 8 {
			fail(w, 400, "the new password needs at least 8 characters")
			return
		}
		hash, _ = HashPassword(in.NewPassword)
	}
	if err := s.St.UpdateAdmin(a.ID, name, hash); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Username, a.PasswordHash = name, hash
	s.issueSession(w, r, a)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- overview

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	a := adminOf(r)
	if a.Role == store.RoleReseller {
		s.resellerOverview(w, r, a)
		return
	}
	users, _ := s.St.Users()
	online := s.Mgr.OnlineUsers(60)
	counts := map[string]int{}
	for _, u := range users {
		counts[u.Status(now.Unix())]++
	}
	devices := 0
	for _, n := range s.Mgr.DeviceCounts() {
		devices += n
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Unix()
	tu, td := s.St.TotalSince(dayStart)
	mu, md := s.St.TotalSince(monthStart)
	series, _ := s.St.UsageSeries(0, now.Add(-time.Duration(rangeDays(r))*24*time.Hour).Unix())
	top, _ := s.St.TopUsers(now.Add(-30*24*time.Hour).Unix(), 8)
	var lifetime int64
	for _, u := range users {
		lifetime += u.LifetimeUsed
	}
	inbounds, _ := s.St.Inbounds()
	ierr, cerr := s.Mgr.Errors()
	enabledIn := 0
	for _, in := range inbounds {
		if in.Enabled {
			enabledIn++
		}
	}
	lines := []map[string]any{}
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		if p == nil {
			continue
		}
		r := s.Mgr.InboundRate(in.ID)
		lines = append(lines, map[string]any{"id": in.ID, "preset": in.Preset, "name": p.Name, "group": p.Group,
			"remark": in.Remark, "port": in.Port, "enabled": in.Enabled, "error": ierr[in.ID],
			"up": in.Up, "down": in.Down, "rateUp": r.Up, "rateDown": r.Down})
	}
	writeJSON(w, 200, map[string]any{
		"lines":       lines,
		"users":       len(users),
		"online":      len(online),
		"devices":     devices,
		"statuses":    counts,
		"today":       map[string]int64{"up": tu, "down": td},
		"month":       map[string]int64{"up": mu, "down": md},
		"lifetime":    lifetime,
		"series":      series,
		"top":         top,
		"live":        s.Mgr.Live(),
		"system":      s.Sys.Get(),
		"history":     s.Sys.History(),
		"cores":       s.Mgr.CoreStatuses(),
		"coreErrors":  cerr,
		"inboundErrs": len(ierr),
		"inbounds":    len(inbounds),
		"inboundsOn":  enabledIn,
		"version":     s.Version,
		"serverName":  s.serverName(),  // the owner's name for this server ("": its host name)
		"serverCC":    s.ccOf(0),       // its country, from where its address is
		"clock":       s.Clock.State(), // its clock: where its time comes from, how far off it is
	})
}

// ---------------------------------------------------------------- users

type userView struct {
	*store.User
	Status   string         `json:"status"`
	Online   bool           `json:"online"`
	Used     int64          `json:"used"`
	SubURL   string         `json:"subUrl"`
	SpeedUp  int64          `json:"speedUp"`
	SpeedDn  int64          `json:"speedDown"`
	DaysLeft *int           `json:"daysLeft"`
	Devices  int            `json:"devices"`
	Owner    string         `json:"owner,omitempty"`
	Loc      *userLoc       `json:"loc,omitempty"` // where the user is now (the list only)
	Country  userRegionInfo `json:"country"`       // the country the user is counted in, and why (regions.go)
}

func (s *Server) view(r *http.Request, u *store.User, online map[int64]bool) userView {
	now := time.Now().Unix()
	v := userView{User: u, Status: u.Status(now), Online: online[u.ID], Used: u.Used(), SubURL: s.SubURL(r, u)}
	v.Devices = len(s.Mgr.Devices(u.Name))
	v.Country = s.regionInfo(nil, u) // from the user's own devices, never the admin's request
	rate := s.Mgr.UserRate(u.ID)
	v.SpeedUp, v.SpeedDn = rate.Up, rate.Down
	if u.ExpireAt > 0 {
		d := int((u.ExpireAt - now + 86399) / 86400)
		if d < 0 {
			d = 0
		}
		v.DaysLeft = &d
	} else if u.DurationDays > 0 {
		d := u.DurationDays
		v.DaysLeft = &d
	}
	return v
}

// userTags lists the tags of the users an admin sees, the most used first.
func (s *Server) userTags(w http.ResponseWriter, r *http.Request) {
	users, err := s.scopedUsers(adminOf(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, store.CountTags(users))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.scopedUsers(adminOf(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	online := s.Mgr.OnlineUsers(60)
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	status := r.URL.Query().Get("status")
	tags := r.URL.Query()["tag"] // every one of them
	owners := map[int64]string{}
	if adminOf(r).Role != store.RoleReseller {
		admins, _ := s.St.Admins()
		for _, a := range admins {
			if a.Role == store.RoleReseller {
				owners[a.ID] = a.Username
			}
		}
	}
	out := []userView{}
	locs := s.userLocs()
	for i := len(users) - 1; i >= 0; i-- {
		v := s.view(r, users[i], online)
		v.Owner = owners[users[i].OwnerID]
		v.Loc = locs[users[i].Name]
		if q != "" && !strings.Contains(strings.ToLower(v.Name+" "+v.Note), q) {
			continue
		}
		if status == "online" && !v.Online {
			continue
		}
		if status != "" && status != "online" && v.Status != status {
			continue
		}
		missing := false
		for _, t := range tags {
			missing = missing || !users[i].HasTag(t)
		}
		if missing {
			continue
		}
		out = append(out, v)
	}
	writeJSON(w, 200, out)
}

type userInput struct {
	Name         *string   `json:"name"`
	Count        int       `json:"count"`
	DataLimit    *int64    `json:"dataLimit"`
	ExpireAt     *int64    `json:"expireAt"`
	DurationDays *int      `json:"durationDays"`
	StartOnFirst *bool     `json:"startOnFirstUse"`
	ResetPeriod  *string   `json:"resetPeriod"`
	InboundIDs   *[]int64  `json:"inboundIds"`
	Note         *string   `json:"note"`
	Lang         *string   `json:"lang"` // the language of their page, pack and bot ("" = the panel's default)
	TZ           *string   `json:"tz"`   // their IANA time zone ("" = the panel's default)
	Tags         *[]string `json:"tags"`
	Region       *string   `json:"region"` // the user's country ("" = found by itself)
	Enabled      *bool     `json:"enabled"`
	UsedReset    bool      `json:"resetUsage"`
	IPLimit      *int      `json:"ipLimit"`
	Resume       bool      `json:"resume"` // end a device-limit pause now
	PlanID       int64     `json:"planId"` // new users from a plan (resellers' wallets pay for it)
}

func (in *userInput) apply(u *store.User) error {
	if in.Tags != nil {
		u.Tags = store.NormalizeTags(*in.Tags)
	}
	if in.Region != nil {
		c := regions.Clean(*in.Region)
		if c != "" && !regions.Valid(c) {
			return fmt.Errorf("there is no profile for the country %s", c)
		}
		u.Region = c
	}
	if in.Name != nil {
		n := util.SanitizeName(*in.Name)
		if n == "" {
			return fmt.Errorf("name may only contain letters, digits, - _ .")
		}
		u.Name = n
	}
	if in.DataLimit != nil {
		if *in.DataLimit < 0 {
			return fmt.Errorf("data limit cannot be negative")
		}
		u.DataLimit = *in.DataLimit
	}
	if in.ResetPeriod != nil {
		switch *in.ResetPeriod {
		case "none", "daily", "weekly", "monthly":
			u.ResetPeriod = *in.ResetPeriod
		default:
			return fmt.Errorf("unknown reset period")
		}
	}
	if in.InboundIDs != nil {
		u.InboundIDs = *in.InboundIDs
	}
	if in.Note != nil {
		u.Note = *in.Note
	}
	if in.Lang != nil {
		l := i18n.Normalize(*in.Lang)
		if l == "" && *in.Lang != "" {
			return fmt.Errorf("unknown language")
		}
		u.Lang = l
	}
	if in.TZ != nil {
		if !i18n.ValidZone(*in.TZ) {
			return fmt.Errorf("unknown time zone")
		}
		u.TZ = *in.TZ
	}
	if in.Enabled != nil {
		u.Enabled = *in.Enabled
	}
	// expiry: either an absolute date, or N days (now or on first use)
	if in.DurationDays != nil {
		days := *in.DurationDays
		if days < 0 {
			return fmt.Errorf("days cannot be negative")
		}
		switch {
		case days == 0:
			u.DurationDays, u.ExpireAt = 0, 0
		case in.StartOnFirst != nil && *in.StartOnFirst && u.FirstUseAt == 0:
			u.DurationDays, u.ExpireAt = days, 0
		default:
			u.DurationDays = days
			u.ExpireAt = time.Now().Unix() + int64(days)*86400
		}
	}
	if in.ExpireAt != nil {
		u.ExpireAt = *in.ExpireAt
		if u.ExpireAt > 0 {
			u.DurationDays = 0
		}
	}
	if in.UsedReset {
		u.UsedUp, u.UsedDown, u.LastResetAt, u.ResetUsage = 0, 0, time.Now().Unix(), true
	}
	if in.UsedReset || in.DataLimit != nil || in.DurationDays != nil || in.ExpireAt != nil {
		u.Notified = "" // plan changed: warn again when it runs low
	}
	if in.IPLimit != nil {
		if *in.IPLimit < 0 || *in.IPLimit > 100 {
			return fmt.Errorf("device limit must be between 0 and 100")
		}
		u.IPLimit = *in.IPLimit
	}
	if in.Resume {
		u.PausedUntil = 0
	}
	return nil
}

// NewUser returns a fresh user with new credentials (not yet saved).
func (s *Server) NewUser(name string) *store.User { return s.newUser(name) }

func (s *Server) newUser(name string) *store.User {
	u := &store.User{Name: name, Enabled: true, ResetPeriod: "none", WGIndex: s.St.NextWGIndex()}
	u.GiveKeys()
	return u
}

func (s *Server) createUsers(w http.ResponseWriter, r *http.Request) {
	var in userInput
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	base := ""
	if in.Name != nil {
		base = util.SanitizeName(*in.Name)
	}
	count := in.Count
	if count < 1 {
		count = 1
	}
	if count > 500 {
		fail(w, 400, "at most 500 users at once")
		return
	}
	if base == "" {
		base = "user" + util.RandomLower(4)
	}
	a := adminOf(r)
	if a.Role == store.RoleReseller {
		in.InboundIDs = nil // resellers hand out every protocol
	}
	var limit int64
	if in.DataLimit != nil {
		limit = *in.DataLimit
	}
	p, err := s.planFor(a, in.PlanID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if p != nil {
		limit = p.DataLimit
	}
	if err := s.checkQuota(a, count, limit, 0); err != nil {
		fail(w, 400, err.Error())
		return
	}
	var unitCost int64 // what each user cost the reseller's wallet
	if p != nil && a.Role == store.RoleReseller && billing.LoadSettings(s.St).Wallet {
		cost, err := s.bill().WalletBuy(a, p, count, nil)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		unitCost = cost / int64(count)
	}
	refund := func(missing int) {
		if unitCost > 0 && missing > 0 {
			s.St.WalletMove(a.ID, unitCost*int64(missing), 0, fmt.Sprintf("refund: %d user(s) not created", missing))
		}
	}
	online := map[int64]bool{}
	var created []userView
	for i := 1; i <= count; i++ {
		name := base
		if count > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		u := s.newUser(name)
		u.OwnerID = a.ID
		in2 := in
		in2.Name = nil
		if err := in2.apply(u); err != nil {
			refund(count - i + 1)
			fail(w, 400, err.Error())
			return
		}
		if p != nil {
			// the plan's protocols, as bought: a plan limited to some protocols never
			// gives a reseller's customer the others
			billing.ApplyPlan(u, p, time.Now().Unix(), false)
		}
		if err := s.St.CreateUser(u); err != nil {
			refund(count - i + 1)
			fail(w, 400, err.Error())
			return
		}
		created = append(created, s.view(r, u, online))
	}
	s.St.Log("user", "%s created %d user(s) (%s)", a.Username, count, base)
	s.Mgr.RequestApply()
	writeJSON(w, 200, created)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	writeJSON(w, 200, struct {
		userView
		DeviceList []deviceView `json:"deviceList"`
	}{s.view(r, u, s.Mgr.OnlineUsers(60)), s.deviceViews(u)})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	var in userInput
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	a := adminOf(r)
	if a.Role == store.RoleReseller {
		in.InboundIDs = nil
	}
	before := *u
	before.InboundIDs = append([]int64(nil), u.InboundIDs...)
	if err := in.apply(u); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := s.walletGuard(a, &before, u, false); err != nil {
		fail(w, 402, err.Error())
		return
	}
	if err := s.checkQuota(a, 1, u.DataLimit, u.ID); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := s.St.UpdateUser(u); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.Mgr.RequestApply()
	writeJSON(w, 200, s.view(r, u, s.Mgr.OnlineUsers(60)))
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	s.St.DeleteUser(u.ID)
	s.St.Log("user", "user %s deleted", u.Name)
	s.Mgr.RequestApply()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) resetUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	if err := s.walletGuard(adminOf(r), u, u, true); err != nil {
		fail(w, 402, err.Error())
		return
	}
	u.UsedUp, u.UsedDown, u.LastResetAt, u.PausedUntil, u.Notified, u.ResetUsage = 0, 0, time.Now().Unix(), 0, "", true
	s.St.UpdateUser(u)
	s.Mgr.RequestApply()
	writeJSON(w, 200, s.view(r, u, s.Mgr.OnlineUsers(60)))
}

func (s *Server) regenerateUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	if err := s.St.NewKeys(u); errors.Is(err, store.ErrNotFound) {
		fail(w, 404, "user not found")
		return
	} else if err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.St.Log("user", "credentials of %s regenerated", u.Name)
	s.Mgr.RequestApply()
	writeJSON(w, 200, s.view(r, u, s.Mgr.OnlineUsers(60)))
}

func (s *Server) bulkUsers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"`
		Days   int     `json:"days"`
		Bytes  int64   `json:"bytes"`
		Tag    string  `json:"tag"` // for "tag" and "untag"
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if (in.Action == "tag" || in.Action == "untag") && store.NormalizeTag(in.Tag) == "" {
		fail(w, 400, "write the tag")
		return
	}
	// deleting several users at once is sensitive: a signed-in person confirms the password first
	if in.Action == "delete" && len(in.IDs) > 1 && sessionOf(r) != "" && !s.stepUpFresh(sessionOf(r)) {
		needStepUp(w)
		return
	}
	n := 0
	a := adminOf(r)
	if (in.Action == "reset" || in.Action == "extend") && s.walletPays(a) {
		fail(w, 402, errWalletChange.Error()) // the same rule as the editor and the reset button
		return
	}
	for _, id := range in.IDs {
		u, err := s.St.UserByID(id)
		if err != nil || !owns(a, u) {
			continue
		}
		switch in.Action {
		case "enable":
			u.Enabled = true
		case "disable":
			u.Enabled = false
		case "reset":
			u.UsedUp, u.UsedDown, u.LastResetAt, u.PausedUntil, u.Notified, u.ResetUsage = 0, 0, time.Now().Unix(), 0, "", true
		case "extend":
			if in.Days > 0 {
				base := time.Now().Unix()
				if u.ExpireAt > base {
					base = u.ExpireAt
				}
				if u.ExpireAt == 0 && u.DurationDays > 0 && u.FirstUseAt == 0 {
					u.DurationDays += in.Days
				} else {
					u.ExpireAt = base + int64(in.Days)*86400
				}
			}
			if in.Bytes > 0 && u.DataLimit > 0 {
				if err := s.checkQuota(a, 1, u.DataLimit+in.Bytes, u.ID); err != nil {
					fail(w, 400, err.Error())
					return
				}
				u.DataLimit += in.Bytes
			}
			u.Notified = ""
		case "tag":
			if !u.AddTag(in.Tag) {
				continue // already there, or the user has as many tags as it may
			}
		case "untag":
			if !u.RemoveTag(in.Tag) {
				continue
			}
		case "delete":
			s.St.DeleteUser(u.ID)
			n++
			continue
		default:
			fail(w, 400, "unknown action")
			return
		}
		s.St.UpdateUser(u)
		n++
	}
	if in.Action == "tag" || in.Action == "untag" {
		// labels only: nothing for the cores to change
		s.St.Log("user", "%s: bulk %s %q on %d user(s)", a.Username, in.Action, store.NormalizeTag(in.Tag), n)
		writeJSON(w, 200, map[string]int{"affected": n})
		return
	}
	s.St.Log("user", "%s: bulk %s on %d user(s)", a.Username, in.Action, n)
	s.Mgr.RequestApply()
	writeJSON(w, 200, map[string]int{"affected": n})
}

func (s *Server) userUsage(w http.ResponseWriter, r *http.Request) {
	if s.userFor(w, r) == nil {
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 400 {
		days = 30
	}
	pts, err := s.St.UsageSeries(pathID(r), time.Now().Add(-time.Duration(days)*24*time.Hour).Unix())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, pts)
}

// ConfigEntry is one ready-to-import config of a user.
type ConfigEntry struct {
	InboundID int64  `json:"inboundId"`
	Preset    string `json:"preset"`
	Name      string `json:"name"`
	Link      string `json:"link"`
	// a config that is a whole file (AmneziaWG .conf) rather than a link:
	// its file name, and its QR inline so the private key stays out of URLs
	File string `json:"file,omitempty"`
	QR   string `json:"qr,omitempty"`
	// the relay this config goes through (0: straight to its server)
	RelayID int64 `json:"relayId,omitempty"`
	// through the CDN: "cdn" (the proxied name) or the clean address
	Via string `json:"via,omitempty"`
	// what an app without this link type needs typed in (an open DNS tunnel)
	Note string `json:"note,omitempty"`
	// who else than the server it leads to can read what passes: "relay", the
	// server inside the country that ends an emergency config; protocol.ReadByAll
	// or protocol.ReadByPoser; "" nobody, or a CDN on the way (the panel says so)
	Content string `json:"content,omitempty"`
	// users do not get it (protocol.PlainHeld): only the owner and the admins see it
	Held bool `json:"held,omitempty"`
}

// confName is a .conf file name that is also a valid interface name in the
// apps (at most 15 letters, digits or -_.=+), unique per inbound.
// confNameVia names the .conf of an inbound reached through relay rid.
func confNameVia(title string, id, rid int64) string {
	return confNameSuffix(title, fmt.Sprintf("-%dr%d", id, rid))
}

func confName(title string, id int64) string { return confNameSuffix(title, fmt.Sprintf("-%d", id)) }

func confNameSuffix(title, suffix string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	base := b.String()
	if base == "" {
		base = "dunvex"
	}
	if len(base)+len(suffix) > 15 {
		base = base[:15-len(suffix)]
	}
	return base + suffix + ".conf"
}

func (s *Server) configsFor(u *store.User) []ConfigEntry { return s.linesFor(u, false) }

// linesFor are the lines users get, or with held those that stay with the
// owner (protocol.Held).
func (s *Server) linesFor(u *store.User, held bool) []ConfigEntry {
	inbounds, _ := s.St.Inbounds()
	local, nodes := s.Env(), s.nodeMap()
	title := s.St.GetSetting("sub_title", "Dunvex")
	flags := s.configFlags()
	cl := s.cdnLinks(local)
	out := []ConfigEntry{}
	restricted := s.restricted(u)
	for _, in := range inbounds {
		if !in.Enabled || !u.AllowsIn(in) || protocol.Held(in) != held {
			continue
		}
		p := protocol.Get(in.Preset)
		if p == nil || skipFor(restricted, p) {
			continue
		}
		if in.NodeID != 0 && nodes[in.NodeID] == nil {
			continue // its server was removed
		}
		env := s.frontEnv(in, s.envFor(in, local, nodes), inbounds)
		if protocol.IsOpenVPN(p) {
			env.HostIP = s.straightIP(env.Host, in.NodeID)
		}
		relays := relaysFor(in, p, nodes)
		fl := flags[in.NodeID] // the flag of the server its traffic leaves from, through a relay or the CDN too
		straight := false      // the file straight to the server is given (one per route: its name is the inbound's)
		if !onlyViaRelay(relays) && cl.direct(in, p) && !namesOnly(in, nodes) && usesName(in, keyDirect) {
			name := fl + remarkFor(in, p, u, title, nodes)
			if l := protocol.Link(p, in, u, directEnv(in, env), name); l != "" {
				c := ConfigEntry{InboundID: in.ID, Preset: in.Preset, Name: name, Link: l, Note: protocol.Details(p, in, u, directEnv(in, env))}
				if c.File = configFile(p, l, title, in.ID, 0); c.File != "" {
					c.QR, straight = fileQR(c.File, l), true
				}
				out = append(out, c)
				out = append(out, sshExtras(c, p, in, u, directEnv(in, env))...)
			}
		}
		var vs []cdnVariant
		if !onlyViaRelay(relays) {
			vs = nameVariants(in, p, title, env, nodes) // at the node's other names
		}
		for _, v := range append(cl.variants(in, p, title, env), vs...) {
			if !usesName(in, v.key) {
				continue // the protocol gives no config through this name
			}
			name := fl + v.name
			l := protocol.Link(p, v.in, u, v.env, name)
			if l == "" {
				continue
			}
			c := ConfigEntry{InboundID: in.ID, Preset: in.Preset, Name: name, Link: l, Via: v.via, Note: protocol.Details(p, v.in, u, v.env)}
			if c.File = configFile(p, l, title, in.ID, 0); c.File != "" {
				// an .ovpn of a server given only at its names goes to the first of them;
				// a .conf only ever to the address itself
				if straight || !protocol.IsOpenVPN(p) || (v.via != "name" && v.via != "domain") {
					continue
				}
				c.QR, straight = fileQR(c.File, l), true
			}
			out = append(out, c)
			out = append(out, sshExtras(c, p, v.in, u, v.env)...)
		}
		for _, r := range relays {
			for i, rc := range relayCopies(in, p, title, r) {
				name := fl + rc.name
				l := protocol.Link(p, rc.in, u, env, name)
				if l == "" {
					continue
				}
				c := ConfigEntry{InboundID: in.ID, Preset: in.Preset, Name: name, Link: l, RelayID: r.ID, Note: protocol.Details(p, rc.in, u, env)}
				if c.File = configFile(p, l, title, in.ID, r.ID); c.File != "" {
					// one file per relay: a .conf at its address, an .ovpn at the first
					// address it is given (a relay given only by its names has no other)
					if i > 0 || (!protocol.IsOpenVPN(p) && rc.in.Str("address") != r.Address) {
						continue
					}
					c.QR = fileQR(c.File, l)
				}
				out = append(out, c)
				out = append(out, sshExtras(c, p, rc.in, u, env)...)
			}
		}
	}
	if !held {
		out = s.entryConfigs(u, out) // entries.go
	}
	for i, c := range out {
		if p := protocol.Get(c.Preset); p != nil && (p.Content == protocol.ReadByAll || p.Content == protocol.ReadByPoser) {
			out[i].Content = p.Content
		}
		out[i].Held = held
	}
	return out
}

// sshExtras is what an SSH config has besides its ssh:// link (the Hiddify
// app's, and the details other SSH apps take typed in): SlipNet's own
// profile, as one more entry. It stays out of the subscriptions like every
// slipnet:// link.
func sshExtras(c ConfigEntry, p *protocol.Preset, in *store.Inbound, u *store.User, env protocol.Env) []ConfigEntry {
	if !protocol.IsSSH(p) {
		return nil
	}
	return []ConfigEntry{{InboundID: c.InboundID, Preset: c.Preset, Name: c.Name + " · SlipNet", RelayID: c.RelayID,
		Link: protocol.SSHSlipNetLink(in, u, env, c.Name), Content: protocol.ReadByPoser}} // SlipNet checks no host key
}

func (s *Server) userConfigs(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	list := s.orderedConfigs(nil, u)
	if a := adminOf(r); a.Role == store.RoleOwner || a.Role == store.RoleAdmin {
		list = append(list, s.linesFor(u, true)...) // who runs the lines; resellers and support send people their links
	}
	writeJSON(w, 200, map[string]any{"subUrl": s.SubURL(r, u), "configs": list})
}

// ---------------------------------------------------------------- inbounds

type inboundView struct {
	*store.Inbound
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Error  string `json:"error"`
	Shared bool   `json:"shared,omitempty"` // a CDN protocol sharing its port by path
}

func (s *Server) listInbounds(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.Inbounds()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	ierr, _ := s.Mgr.Errors()
	nodes := s.nodeMap()
	out := []inboundView{}
	for _, in := range list {
		v := inboundView{Inbound: in, Error: ierr[in.ID]}
		pp := 0
		if in.NodeID == 0 {
			pp = s.panelPort()
		}
		v.Shared = protocol.Fronted(list, in, pp)
		if in.NodeID != 0 {
			v.Error = s.nodeError(in, nodes)
		}
		if p := protocol.Get(in.Preset); p != nil {
			v.Name, v.Engine = p.Name, p.Engine
		}
		out = append(out, v)
	}
	writeJSON(w, 200, out)
}

func (s *Server) panelPort() int {
	pp, _ := strconv.Atoi(s.St.GetSetting("panel_port", "0"))
	return pp
}

// inboundsOn lists the inbounds of one server (0 = this one).
func (s *Server) inboundsOn(nodeID int64) []*store.Inbound {
	all, _ := s.St.Inbounds()
	out := all[:0:0]
	for _, in := range all {
		if in.NodeID == nodeID {
			out = append(out, in)
		}
	}
	return out
}

// portTaken explains why an inbound of preset p (Reality server name sni) cannot
// use port on server nodeID, or returns "". This server's panel port is shared
// with Reality and UDP; on another server the Dunvex agent's port is reserved.
func (s *Server) portTaken(nodeID int64, port int, except int64, p *protocol.Preset, sni string) string {
	if nodeID == 0 {
		// another panel's old links listen here (TCP); a UDP protocol may share
		// the number, and a protocol that held the port before keeps it
		if p == nil || strings.Contains(protocol.Networks(p), "tcp") && !protocol.HoldsNoPort(p) {
			held := false
			if except != 0 {
				if in, err := s.St.InboundByID(except); err == nil && in.Port == port {
					held = true
				}
			}
			if why := s.oldLinkPortUse(port); why != "" && !held {
				return why
			}
		}
		return protocol.PortConflict(s.inboundsOn(0), s.panelPort(), port, except, p, sni)
	}
	if n, err := s.St.NodeByID(nodeID); err == nil && port == n.AgentPort {
		return fmt.Sprintf("port %d is used by the Dunvex agent on %s", port, n.Name)
	}
	return protocol.PortConflict(s.inboundsOn(nodeID), 0, port, except, p, sni)
}

// portBusy reports a port held by another program on this server. Ports Dunvex
// itself holds (the panel's, or one of its inbounds') are not busy for this purpose.
func (s *Server) portBusy(nodeID int64, port int, p *protocol.Preset) bool {
	if nodeID != 0 || port == s.panelPort() {
		return false // another server's ports are checked there, when it applies
	}
	if protocol.UsesPort(s.inboundsOn(0), port) {
		return false
	}
	if protocol.HoldsNoPort(p) {
		return false // xICMP reads pings: the number only appears in links
	}
	if protocol.DNSRouted(p) {
		// a DNS tunnel takes only UDP, and port 53 only on the address facing the
		// internet (systemd-resolved holds 127.0.0.53:53, which is no clash)
		host := s.Env().Listen
		if host == "" && port == 53 {
			host = util.OutboundIP()
		}
		return !util.FreeUDPOn(host, port)
	}
	return !util.FreePort(port)
}

// pickPort chooses a port for a new inbound: the preset's default when it is
// free (or can share the panel's port), then for a CDN protocol the other
// ports Cloudflare proxies, otherwise a random free one.
func (s *Server) pickPort(nodeID int64, p *protocol.Preset, sni string) int {
	for _, port := range append([]int{p.DefaultPort}, cdnPorts(p)...) {
		if s.portTaken(nodeID, port, 0, p, sni) == "" && !s.portBusy(nodeID, port, p) {
			return port
		}
	}
	for i := 0; i < 200; i++ {
		port := 20000 + int(util.RandomBytes(2)[0])*150 + int(util.RandomBytes(1)[0])
		if s.portTaken(nodeID, port, 0, p, sni) == "" && (nodeID != 0 || util.FreePort(port)) {
			return port
		}
	}
	return p.DefaultPort
}

// checkServer validates the server an inbound is put on.
func (s *Server) checkServer(nodeID int64, p *protocol.Preset) string {
	if protocol.IsOpenVPN(p) {
		if msg := s.ovpnBlocked(nodeID); msg != "" {
			return msg
		}
	}
	if protocol.IsMasque(p) {
		if msg := s.masqueBlocked(nodeID); msg != "" {
			return msg
		}
	}
	if nodeID == 0 {
		return ""
	}
	n, err := s.St.NodeByID(nodeID)
	if err != nil {
		return "that server does not exist"
	}
	if n.IsRelay() {
		return n.Name + " is a relay: it forwards to another server and runs no protocols of its own"
	}
	if p.NeedsDomain && n.Domain == "" {
		return p.Name + " needs a domain: give " + n.Name + " its domain on the Servers page first (it then gets a Let's Encrypt certificate)"
	}
	return ""
}

// domainOf is the domain of the server an inbound runs on.
func (s *Server) domainOf(nodeID int64) string {
	if nodeID == 0 {
		return s.St.GetSetting("domain", "")
	}
	if n, err := s.St.NodeByID(nodeID); err == nil {
		return n.Domain
	}
	return ""
}

// inboundRequest is a protocol to add.
type inboundRequest struct {
	Preset string         `json:"preset"`
	Port   int            `json:"port"`
	Remark string         `json:"remark"`
	Params map[string]any `json:"params"`
	NodeID int64          `json:"nodeId"`
	prefer int            // a copy: its original's port, taken where it is free
}

// presetsReady tells the Protocols page what this server has for the protocols
// that depend on it, so it can show which ones a tick adds as they are: the
// CDN ones need the server's own domain first.
func (s *Server) presetsReady(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"domain": strings.TrimSpace(s.St.GetSetting("domain", "")) != ""})
}

func (s *Server) createInbound(w http.ResponseWriter, r *http.Request) {
	var in inboundRequest
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	ib, code, msg := s.addInbound(in)
	if msg != "" {
		fail(w, code, msg)
		return
	}
	s.autoSeal() // a new installation: a CDN line gets one the CDN cannot read beside it (privacy.go)
	s.KickNodes()
	if err := s.Mgr.Apply(); err != nil {
		writeJSON(w, 200, map[string]any{"inbound": ib, "warning": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"inbound": ib})
}

// addInbound checks and stores a new protocol; the caller applies it. On a
// failure it returns the status and why.
func (s *Server) addInbound(in inboundRequest) (*store.Inbound, int, string) {
	p := protocol.Get(in.Preset)
	if p == nil {
		return nil, 400, "unknown protocol"
	}
	if msg := s.checkServer(in.NodeID, p); msg != "" {
		return nil, 400, msg
	}
	if msg := s.onePerServer(p, in.NodeID); msg != "" {
		return nil, 400, msg
	}
	if msg := s.installFor(p, in.NodeID); msg != "" {
		return nil, 502, msg
	}
	if in.NodeID == 0 && p.NeedsDomain && strings.TrimSpace(s.St.GetSetting("domain", "")) == "" {
		return nil, 400, p.Name + " needs a domain. Set your domain in Settings first."
	}
	// read before the defaults fill it in: did the owner choose the hostname?
	given := in.Params["sni"] != nil && strings.TrimSpace(fmt.Sprint(in.Params["sni"])) != ""
	params := protocol.Defaults(p, in.Params, s.domainOf(in.NodeID))
	if _, said := params[protocol.PlainHeld]; protocol.IsPlain(p) && !said {
		params[protocol.PlainHeld] = true // nobody has it yet: users get it only when the owner says so
	}
	if err := protocol.CheckParams(p, params); err != nil {
		return nil, 400, err.Error()
	}
	ib := &store.Inbound{Preset: p.ID, Remark: strings.TrimSpace(in.Remark), Enabled: true, NodeID: in.NodeID, Params: params}
	if protocol.IsGecko(p, ib) {
		if msg := s.geckoBlocked(in.NodeID, p); msg != "" {
			return nil, 400, msg
		}
	}
	port := in.Port
	if protocol.IsTrustTunnel(p) {
		if port == 0 && in.NodeID == 0 && s.panelPort() == 443 {
			// it looks most like a site on 443, next to the panel (by its hostname)
			ib.Port = 443
			s.ttHostFor(ib, given)
			if s.portTaken(0, 443, 0, p, protocol.SharedSNI(ib)) == "" && s.sharedPortCheck(ib, p) == "" {
				port = 443
			}
		}
		ib.Port = port
		s.ttHostFor(ib, given)
	}
	sni := protocol.RouteName(ib) // its SNI, or a DNS tunnel's domain
	if port == 0 && in.prefer != 0 && s.portTaken(in.NodeID, in.prefer, 0, p, sni) == "" && !s.portBusy(in.NodeID, in.prefer, p) {
		port = in.prefer
	}
	if port == 0 {
		port = s.pickPort(in.NodeID, p, sni)
	}
	if msg := s.portTaken(in.NodeID, port, 0, p, sni); msg != "" {
		return nil, 400, msg
	}
	ib.Port = port
	if msg := s.sharedPortCheck(ib, p); msg != "" {
		return nil, 400, msg
	}
	if in.Port != 0 && s.portBusy(in.NodeID, port, p) {
		return nil, 400, fmt.Sprintf("port %d is used by another program on this server", port)
	}
	ib.Port = port
	if err := s.St.CreateInbound(ib); err != nil {
		return nil, 500, err.Error()
	}
	s.St.Log("inbound", "%s added on port %d", p.Name, port)
	return ib, 200, ""
}

// onePerServer says why p cannot be added on server nodeID: protocols that
// serve every user on their port, or read all of a kind of traffic, come once
// per server ("" = it can be added).
func (s *Server) onePerServer(p *protocol.Preset, nodeID int64) string {
	for _, x := range s.inboundsOn(nodeID) {
		same := x.Preset == p.ID
		switch {
		case p.Engine == "mtg" && same:
			return "this server already has a Telegram proxy; one per server"
		case p.Engine == "trusttunnel" && same:
			return "this server already has a TrustTunnel; one per server, because it serves every user on its port"
		case protocol.IsXICMP(p) && same:
			return "this server already has an xICMP; one per server, because it reads every ping the server gets"
		case p.Engine == "slipstream" && same:
			return "this server already has a Slipstream; one per server. Add dnstt for another tunnel domain"
		case p.Engine == "vaydns" && same:
			return "this server already has a VayDNS; one per server. Add dnstt for another tunnel domain"
		case p.Engine == "mita":
			if q := protocol.Get(x.Preset); protocol.IsMieru(q) {
				return "this server already has a Mieru (" + q.Name + "); one per server, because it serves every user on its port"
			}
		case protocol.IsSSH(p) && same:
			return "this server already has an SSH; one per server, because it serves every user on its port"
		case p.Engine == "awg" && same:
			return "this server already has an AmneziaWG; one per server (it serves every user)"
		}
	}
	return ""
}

// installFor downloads the program p runs on, on this server, with the first
// protocol of its kind (older installs do not have them). Another server gets
// its programs when it applies. It returns why a download failed ("" = ready).
func (s *Server) installFor(p *protocol.Preset, nodeID int64) string {
	if nodeID != 0 {
		return ""
	}
	var err error
	what := ""
	switch p.Engine {
	case "mtg":
		if !s.Mgr.MTG.Installed() {
			what = "mtg (the Telegram proxy)"
			_, err = coremgr.InstallMTG(s.Mgr.MTG.BinDir)
		}
	case "trusttunnel":
		if !s.Mgr.TT.Installed() {
			what = "the TrustTunnel endpoint"
			_, err = coremgr.InstallTrustTunnel(s.Mgr.TT.BinDir)
		}
	case "slipstream":
		if !s.Mgr.Slip.Installed() {
			what = "the Slipstream server"
			_, err = coremgr.InstallSlipstream(s.Mgr.Slip.BinDir)
		}
	case "vaydns":
		if !s.Mgr.Vay.Installed() {
			what = "the VayDNS server"
			_, err = coremgr.InstallVaydns(s.Mgr.Vay.BinDir)
		}
	case "mita":
		if !s.Mgr.Mita.Installed() {
			what = "mita (the Mieru server)"
			_, err = coremgr.InstallMita(s.Mgr.Mita.BinDir)
		}
	case "awg":
		if !s.Mgr.AWG.Installed() {
			what = "amneziawg-go"
			_, err = coremgr.InstallAWG(s.Mgr.AWG.BinDir)
		}
	}
	if err != nil {
		return "could not download " + what + ": " + err.Error()
	}
	return ""
}

func (s *Server) updateInbound(w http.ResponseWriter, r *http.Request) {
	ib, err := s.St.InboundByID(pathID(r))
	if err != nil {
		fail(w, 404, "inbound not found")
		return
	}
	var in struct {
		Port    *int           `json:"port"`
		Remark  *string        `json:"remark"`
		Enabled *bool          `json:"enabled"`
		Params  map[string]any `json:"params"`
		NodeID  *int64         `json:"nodeId"`
		Servers *[]int64       `json:"servers"` // the other servers it runs on (copies.go)
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	oldPort, oldSNI, oldNode := ib.Port, protocol.RouteName(ib), ib.NodeID
	wasGecko := protocol.IsGecko(protocol.Get(ib.Preset), ib)
	if in.Port != nil {
		ib.Port = *in.Port
	}
	if in.NodeID != nil && *in.NodeID != ib.NodeID {
		if s.copiesOf(ib.ID)[*in.NodeID] != nil {
			fail(w, 400, "this protocol already runs on that server, as its copy: untick that server under its names first")
			return
		}
		if msg := s.checkServer(*in.NodeID, protocol.Get(ib.Preset)); msg != "" {
			fail(w, 400, msg)
			return
		}
		ib.NodeID = *in.NodeID
	}
	if in.Remark != nil {
		ib.Remark = strings.TrimSpace(*in.Remark)
	}
	if in.Enabled != nil {
		ib.Enabled = *in.Enabled
	}
	if in.Params != nil {
		protocol.MarkOvpnFiles(ib)
		for k, v := range in.Params {
			ib.Params[k] = v
		}
		if p := protocol.Get(ib.Preset); p != nil {
			if pk, ok := in.Params["privateKey"]; ok && pk == "" {
				delete(ib.Params, "privateKey") // empty = regenerate
			}
			ib.Params = protocol.Defaults(p, ib.Params, s.domainOf(ib.NodeID))
			if err := protocol.CheckParams(p, ib.Params); err != nil {
				fail(w, 400, err.Error())
				return
			}
		}
	}
	if p := protocol.Get(ib.Preset); protocol.IsGecko(p, ib) && (!wasGecko || ib.NodeID != oldNode) {
		// Gecko turned on, or moved: its server and its copies' must run it
		servers := []int64{ib.NodeID}
		if !wasGecko {
			for id := range s.copiesOf(ib.ID) {
				servers = append(servers, id)
			}
		}
		for _, id := range servers {
			if msg := s.geckoBlocked(id, p); msg != "" {
				fail(w, 400, s.nameOf(id)+": "+msg)
				return
			}
		}
	}
	if sni := protocol.RouteName(ib); ib.Port != oldPort || ib.NodeID != oldNode || (sni != oldSNI && (protocol.DNSRouted(protocol.Get(ib.Preset)) || protocol.PathRouted(protocol.Get(ib.Preset)) || ib.NodeID == 0 && ib.Port == s.panelPort())) {
		if msg := s.portTaken(ib.NodeID, ib.Port, ib.ID, protocol.Get(ib.Preset), sni); msg != "" {
			fail(w, 400, msg)
			return
		}
		if (ib.Port != oldPort || ib.NodeID != oldNode) && s.portBusy(ib.NodeID, ib.Port, protocol.Get(ib.Preset)) {
			fail(w, 400, fmt.Sprintf("port %d is used by another program on this server", ib.Port))
			return
		}
	}
	if msg := s.sharedPortCheck(ib, protocol.Get(ib.Preset)); msg != "" {
		fail(w, 400, msg)
		return
	}
	if err := s.St.UpdateInbound(ib); err != nil {
		fail(w, 500, err.Error())
		return
	}
	var warn []string
	if in.Servers != nil {
		warn = s.setCopies(ib, *in.Servers)
	}
	s.syncCopies(ib)
	s.KickNodes()
	s.Mgr.ClearPortErrors()
	if err := s.Mgr.Apply(); err != nil {
		warn = append(warn, err.Error())
	}
	if len(warn) > 0 {
		writeJSON(w, 200, map[string]any{"inbound": ib, "warning": strings.Join(warn, "\n")})
		return
	}
	writeJSON(w, 200, map[string]any{"inbound": ib})
}

func (s *Server) deleteInbound(w http.ResponseWriter, r *http.Request) {
	ib, err := s.St.InboundByID(pathID(r))
	if err != nil {
		fail(w, 404, "inbound not found")
		return
	}
	s.dropCopies(ib) // the same protocol on other servers goes with it
	s.St.DeleteInbound(ib.ID)
	s.St.Log("inbound", "inbound on port %d removed", ib.Port)
	s.KickNodes()
	s.Mgr.Apply()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- settings

var editableSettings = []string{"host", "domain", "sub_title", "sub_update_hours", "support_url", "sub_base_url",
	"block_torrent", "panel_port", "panel_path", "sub_path", "cert_mode", "cert_file", "key_file", "acme_email",
	"sub_info_entry", subFlagsSetting, "announce", "panel_tls", "ip_pause_minutes", "sub_accent", healthHoursSetting,
	"tg_token", "tg_admins", "tg_lang", "tg_daily_hour", "tg_backup", "tg_user_bot", "tg_api", ispOrderSetting, emergencySetting,
	store.SettingPanelLang, store.SettingUserLang, store.SettingDefaultTZ, clockSetting}

func init() { editableSettings = append(editableSettings, trickSettings...) } // the anti-censorship ones (tricks.go)

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	all := s.St.AllSettings()
	out := map[string]string{}
	for _, k := range editableSettings {
		out[k] = all[k]
	}
	defaults := map[string]string{"sub_title": "Dunvex", "sub_update_hours": subUpdateHours, "block_torrent": "true",
		"cert_mode": "self", "panel_path": s.PanelPath(), "sub_path": s.SubPath(), "sub_info_entry": "true", subFlagsSetting: "true",
		"ip_pause_minutes": "10", healthHoursSetting: healthDefaultHours, "tg_lang": "fa",
		"tg_daily_hour": "9", "tg_backup": "true", "tg_user_bot": "true", emergencySetting: "true", clockSetting: "true"}
	for k, v := range trickDefaults {
		defaults[k] = v
	}
	for k, v := range defaults {
		if out[k] == "" {
			out[k] = v
		}
	}
	env := s.Env()
	info := map[string]any{"publicIp": s.Sys.PublicIP(), "effectiveHost": env.Host, "selfSigned": env.SelfSigned}
	if env.CertFile != "" {
		if t, err := tlsmgr.Expiry(env.CertFile); err == nil {
			info["certExpiry"] = t.Unix()
		}
	}
	if t := out["tg_token"]; len(t) > 10 {
		out["tg_token"] = t[:6] + strings.Repeat("•", 8) + t[len(t)-4:] // never sent back in full
	}
	if s.Bot != nil {
		info["telegram"] = s.Bot.Status()
	}
	info["tricks"] = s.trickInfo()
	writeJSON(w, 200, map[string]any{"settings": out, "info": info})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	allowed := map[string]bool{}
	for _, k := range editableSettings {
		allowed[k] = true
	}
	// the anti-censorship settings are checked together, as they will be used
	tricksChanged, err := s.checkTricks(in)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	needRestart, domainChanged := false, false
	// every value is checked first and written together at the end: a request
	// with one bad value changes nothing
	changes := map[string]string{}
	for k, v := range in {
		if !allowed[k] {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "tg_token":
			if strings.Contains(v, "•") {
				continue // the masked value came back unchanged
			}
		case "sub_accent":
			if v != "" && !accentRe.MatchString(v) {
				fail(w, 400, "accent colour must look like #397bff")
				return
			}
		case healthHoursSetting:
			if n, err := strconv.Atoi(v); err != nil || !healthHourChoices[n] {
				fail(w, 400, "the config check runs every 1, 2, 3, 6, 12 or 24 hours, or 0 for only when asked")
				return
			}
		case "ip_pause_minutes", "tg_daily_hour":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || (k == "tg_daily_hour" && n > 23) || n > 1440 {
				fail(w, 400, "invalid number for "+k)
				return
			}
		case "sub_update_hours":
			if v == "" {
				v = subUpdateHours // an emptied field
			}
			if v == s.St.GetSetting(k, "") {
				continue // v1.46.0 stored any text here
			}
			if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 8760 {
				fail(w, 400, "the hours between two updates of a subscription are a whole number up to 8760")
				return
			}
		case "panel_port":
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				fail(w, 400, "invalid panel port")
				return
			}
			if v != s.St.GetSetting("panel_port", "") {
				list := s.inboundsOn(0)
				if msg := protocol.PanelPortConflict(list, p); msg != "" {
					fail(w, 400, msg)
					return
				}
				if !protocol.UsesPort(list, p) && !util.FreePort(p) {
					fail(w, 400, fmt.Sprintf("port %d is used by another program on this server", p))
					return
				}
			}
			needRestart = needRestart || v != s.St.GetSetting("panel_port", "")
		case subFlagsSetting:
			if v != "false" {
				v = "true"
			}
		case "panel_tls":
			if v != "true" {
				v = "false"
			}
			needRestart = needRestart || v != s.St.GetSetting("panel_tls", "false")
		case clockSetting:
			if v != "false" {
				v = "true"
			}
		case store.SettingPanelLang, store.SettingUserLang, "tg_lang":
			l := i18n.Normalize(v)
			if l == "" && v != "" {
				fail(w, 400, "unknown language")
				return
			}
			if k == "tg_lang" && l == "" {
				l = "fa"
			}
			v = l
		case store.SettingDefaultTZ:
			if !i18n.ValidZone(v) {
				fail(w, 400, "unknown time zone")
				return
			}
		case "panel_path", "sub_path":
			v = normPath(v)
			if len(v) < 3 {
				fail(w, 400, "path is too short")
				return
			}
		case "domain":
			// the main domain of the Domains page (the list follows it below)
			v = domains.Normalize(v)
			domainChanged = domainChanged || v != s.St.GetSetting("domain", "")
		case "cert_file", "key_file":
			if v != "" && !util.FileExists(v) {
				fail(w, 400, "file not found: "+v)
				return
			}
		}
		changes[k] = v
	}
	// the two paths as they will be, not as they were
	panelPath, subPath := s.PanelPath(), s.SubPath()
	if v, ok := changes["panel_path"]; ok {
		panelPath = v
	}
	if v, ok := changes["sub_path"]; ok {
		subPath = v
	}
	if normPath(panelPath) == normPath(subPath) {
		fail(w, 400, "panel path and subscription path must differ")
		return
	}
	if err := s.St.SetSettings(changes); err != nil {
		fail(w, 500, "the settings could not be saved: "+err.Error())
		return
	}
	if domainChanged {
		l := domains.Load(s.St) // it takes the new main domain over
		var stored domains.List
		json.Unmarshal([]byte(s.St.GetSetting(domains.Setting, "")), &stored)
		domains.Save(s.St, l)
		s.followMain(stored.Mirror.Domain, l.MainName())
		s.kickCert()
	}
	if tricksChanged {
		s.afterTricks() // this server's ECH keys, when they are new
		forgetBrutal()  // look for TCP Brutal again (the owner may just have installed it)
		forgetCDNECH()
	}
	s.St.Log("settings", "settings updated")
	s.Mgr.RequestApply()
	if tricksChanged && engine.HealthUser(s.St) != nil {
		s.CheckConfigs() // links changed: see at once whether every config still works
	}
	if s.Bot != nil {
		s.Bot.Reload()
	}
	if needRestart && s.Restart != nil {
		go func() { time.Sleep(time.Second); s.Restart() }()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "restarting": needRestart})
}

// ---------------------------------------------------------------- cores

func (s *Server) cores(w http.ResponseWriter, r *http.Request) {
	_, cerr := s.Mgr.Errors()
	writeJSON(w, 200, map[string]any{
		"cores":  s.Mgr.CoreStatuses(),
		"errors": cerr,
		"stats":  map[string]bool{"sing-box": s.Mgr.SingBox.HasTag("with_v2ray_api"), "xray": true},
	})
}

// coreInstallers put this release's version of a core into a folder.
var coreInstallers = map[string]func(binDir string) (string, error){
	"xray": coremgr.InstallXray, "sing-box": coremgr.InstallSingBox, "mtg": coremgr.InstallMTG, "amneziawg": coremgr.InstallAWG,
	"mita": coremgr.InstallMita, "trusttunnel": coremgr.InstallTrustTunnel, "slipstream-server": coremgr.InstallSlipstream, "vaydns-server": coremgr.InstallVaydns,
}

// installCore updates a core, or installs it. What runs goes on with its own file
// until the new one is there: a download takes minutes on a slow line, and one that
// fails changes nothing. Where the core is the right one already, nobody is cut off.
func (s *Server) installCore(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	install := coreInstallers[name]
	if install == nil {
		fail(w, 404, "unknown core")
		return
	}
	program := name
	if name == "amneziawg" {
		program = "amneziawg-go"
	}
	file := s.Mgr.CoreFile(program)
	ran := s.Mgr.RunningCores()
	before := coremgr.Sum(file)
	ver, err := install(s.Mgr.Xray.BinDir)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if coremgr.Sum(file) != before {
		if why := s.Mgr.Renewed([]string{program}, ran)[program]; why != nil {
			s.St.Log("core", "%s %s did not run here, so the previous one came back: %s", name, ver, why)
			fail(w, 500, fmt.Sprintf("%s %s does not run on this server, so the previous one is back: %v", name, ver, why))
			return
		}
		s.St.Log("core", "%s updated to %s", name, ver)
	}
	writeJSON(w, 200, map[string]string{"version": ver})
}

func (s *Server) applyCores(w http.ResponseWriter, r *http.Request) {
	s.Mgr.ClearPortErrors()
	for _, c := range s.Mgr.Cores() {
		c.Restart()
	}
	if err := s.Mgr.Apply(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) core(name string) interface{ Logs() []string } {
	switch name {
	case "amneziawg":
		return s.Mgr.AWG
	case "dnstt":
		return engine.DnsttLogger
	case "ssh":
		return engine.SSHLogger
	case "dunvex-core":
		return engine.DunvexCoreLogger
	}
	return s.Mgr.CoreByName(name)
}

func (s *Server) coreLogs(w http.ResponseWriter, r *http.Request) {
	lines := s.core(r.PathValue("name")).Logs()
	if lines == nil {
		lines = []string{} // a core that never ran has no lines: an empty list, not null
	}
	writeJSON(w, 200, lines)
}

func (s *Server) coreConfig(w http.ResponseWriter, r *http.Request) {
	x, sb, _, _, err := s.Mgr.Configs()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.PathValue("name") {
	case "sing-box":
		w.Write(orEmpty(sb))
	case "mtg":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.MTGConfig())
	case "amneziawg":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.AWGConfig())
	case "mita":
		w.Write(s.Mgr.MitaConfig())
	case "trusttunnel":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.TTConfig())
	case "slipstream-server":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.SlipConfig())
	case "vaydns-server":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.VayConfig())
	case "ssh":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(s.Mgr.SSHConfig())
	default:
		w.Write(orEmpty(x))
	}
}

func orEmpty(b []byte) []byte {
	if b == nil {
		return []byte("{}")
	}
	return b
}

// ---------------------------------------------------------------- tools

func (s *Server) testSNI(w http.ResponseWriter, r *http.Request) {
	var in struct{ Domains []string }
	readJSON(r, &in)
	if len(in.Domains) == 0 {
		in.Domains = []string{"www.speedtest.net", "www.yahoo.com", "dl.google.com", "www.lovelive-anime.jp", "addons.mozilla.org",
			"discord.com", "www.samsung.com", "www.nvidia.com", "www.amd.com", "www.oracle.com", "www.tesla.com", "www.mozilla.org"}
	}
	if len(in.Domains) > 30 {
		in.Domains = in.Domains[:30]
	}
	res := make([]tlsmgr.SNIResult, len(in.Domains))
	done := make(chan struct{})
	for i, d := range in.Domains {
		go func(i int, d string) {
			res[i] = tlsmgr.TestSNI(strings.TrimSpace(d))
			done <- struct{}{}
		}(i, d)
	}
	for range in.Domains {
		<-done
	}
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].OK != res[j].OK {
			return res[i].OK
		}
		return res[i].LatencyMs < res[j].LatencyMs
	})
	writeJSON(w, 200, res)
}

func (s *Server) qrCode(w http.ResponseWriter, r *http.Request) {
	text := r.URL.Query().Get("text")
	if text == "" || len(text) > 2900 {
		fail(w, 400, "bad text")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write([]byte(QRSVG(text)))
}

// QRSVG renders text as a compact SVG QR code.
func QRSVG(text string) string {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return `<svg xmlns="http://www.w3.org/2000/svg"/>`
	}
	n := code.Size
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-2 -2 %d %d" shape-rendering="crispEdges"><rect x="-2" y="-2" width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n+4, n+4, n+4, n+4)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if !code.Black(x, y) {
				continue
			}
			run := 1 // one rectangle per run of dark modules keeps big codes (a .conf) small
			for x+run < n && code.Black(x+run, y) {
				run++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x, y, run, run)
			x += run - 1
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	ensureDir(s.BackupDir())
	name := "dunvex-" + time.Now().Format("20060102-150405") + ".dump"
	p := filepath.Join(s.BackupDir(), name)
	if err := s.St.Backup(p); err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer os.Remove(p)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, p)
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	latest, err := coremgr.LatestDunvex()
	resp := map[string]any{"current": s.Version, "latest": latest, "xray": coremgr.CoreVersion("xray"), "singbox": coremgr.CoreVersion("sing-box")}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, 200, resp)
}

func (s *Server) selfUpdate(w http.ResponseWriter, r *http.Request) {
	// a backup first, kept here: an update that goes wrong can be rolled back
	if run := s.backups().Make(backup.ReasonUpdate, false); run.Error != "" {
		fail(w, 500, "no update: the backup before it failed: "+run.Error)
		return
	}
	tag, err := coremgr.UpdateSelf()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.St.Log("update", "Dunvex updated to %s", tag)
	writeJSON(w, 200, map[string]string{"version": tag})
	if s.Restart != nil {
		go func() { time.Sleep(time.Second); s.Restart() }()
	}
}
