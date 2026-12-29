package server

// The user's page in the visitor's language. The visitor picks one with the
// switch at the top (?lang=zh, ?lang=fa…); the choice is kept in a cookie for
// a year, and on the user's account, so the page, the emergency pack and the
// bot speak it next time. Without a choice the page follows the user's own
// language, then the panel's language for users (user_lang), then the
// browser's, then English.

import (
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/store"
)

// pageLang is a language of i18n.All ("" is Persian, the zero value) and
// the time zone dates are written in (withZone sets it; nil: as given).
type pageLang struct {
	c   string
	loc *time.Location
}

const pageLangCookie = "dvx_page_lang"

func (s *Server) pageLangFor(w http.ResponseWriter, r *http.Request) pageLang {
	return s.pageLangUser(w, r, nil)
}

// pageLangUser is pageLangFor for a page of u: a language picked there is
// kept on u's account too.
func (s *Server) pageLangUser(w http.ResponseWriter, r *http.Request, u *store.User) pageLang {
	if q := i18n.Normalize(r.URL.Query().Get("lang")); q != "" {
		http.SetCookie(w, &http.Cookie{Name: pageLangCookie, Value: q, Path: s.SubPath(), MaxAge: 365 * 86400,
			HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil})
		if u != nil && u.Lang != q {
			s.St.SetUserLang(u.ID, q)
			u.Lang = q
		}
		return s.withZone(pageLang{c: q}, u)
	}
	if c, err := r.Cookie(pageLangCookie); err == nil {
		if v := i18n.Normalize(c.Value); v != "" {
			return s.withZone(pageLang{c: v}, u)
		}
	}
	return s.withZone(pageLang{c: s.userLang(u, r.Header.Get("Accept-Language"))}, u)
}

// userLang is the language u is written to when u has not picked one here:
// u's own, the panel's for users, the one asked for (a browser's
// Accept-Language, or Telegram's language code), else English.
func (s *Server) userLang(u *store.User, asked string) string {
	if u != nil {
		if l := i18n.Normalize(u.Lang); l != "" {
			return l
		}
	}
	if l := i18n.Normalize(s.St.GetSetting(store.SettingUserLang, "")); l != "" {
		return l
	}
	if l := i18n.FromAccept(asked); l != "" {
		return l
	}
	return i18n.Source
}

// withZone sets the time zone l writes dates in: u's own, else the panel's
// for users, else UTC (what an empty default_tz means).
func (s *Server) withZone(l pageLang, u *store.User) pageLang {
	z := ""
	if u != nil {
		z = u.TZ
	}
	if z == "" {
		z = s.St.GetSetting(store.SettingDefaultTZ, "")
	}
	l.loc = i18n.Location(z)
	return l
}

// zone is the IANA name of the page's time zone ("Asia/Tehran", "UTC"),
// for the browser to write the page's times in the same one.
func (l pageLang) zone() string {
	if l.loc == nil {
		return ""
	}
	return l.loc.String()
}

// intl is the page's locale for the browser's own date formats: the
// language, its calendar and its digits ("fa-IR-u-ca-persian-nu-arabext").
func (l pageLang) intl() string {
	i := l.info()
	return i.Tag + "-u-ca-" + i.Calendar("") + "-nu-" + i.Numerals
}

func (l pageLang) code() string {
	if l.c == "" {
		return "fa"
	}
	return l.c
}

// info is the language's entry in the registry.
func (l pageLang) info() i18n.Lang { return i18n.MustGet(l.code()) }

func (l pageLang) fa() bool   { return l.code() == "fa" }
func (l pageLang) isEn() bool { return l.code() == "en" }

func (l pageLang) dir() string { return l.info().Dir() }

// at is t in the page's time zone.
func (l pageLang) at(t time.Time) time.Time {
	if l.loc != nil {
		return t.In(l.loc)
	}
	return t
}

// num writes a number in the page's digits.
func (l pageLang) num(v any) string {
	s := fmt.Sprint(v)
	if l.fa() {
		return faDigits(s)
	}
	return l.info().Num(s)
}

// bytes is "26.4 GB" or "۲۶٫۴ گیگ": one decimal below 100, none above.
func (l pageLang) bytes(b int64) string {
	if l.fa() {
		return faBytes(b)
	}
	return l.info().Bytes(b)
}

// date is "3 Feb 2027", the Persian calendar date, or the date as the
// language writes it.
func (l pageLang) date(t time.Time) string {
	t = l.at(t)
	switch l.code() {
	case "fa":
		return faDate(t)
	case "en":
		return t.Format("2 Jan 2006")
	}
	return l.info().Date(t, "")
}

func (l pageLang) ago(sec int64) string {
	if l.fa() {
		return faAgo(sec)
	}
	return l.info().Ago(sec)
}

// weekdays are the initials under the week's bars, Sunday first.
func (l pageLang) weekdays() []string { return l.info().Weekdays() }

// list joins names as a sentence does: "A, B and C", «الف، ب و ج».
func (l pageLang) list(names []string, or bool) string { return l.info().List(names, or) }

// moreText holds the user-facing sentences in the languages beyond Persian
// and English, one map per language (texts_<code>.go), each sentence under
// its table and key: "page.step2", "shop.buyTitle", "pack.title"…
var moreText = map[string]map[string]string{}

// addTexts adds sentences in a language to moreText (texts_<code>.go and
// pack_<code>.go each add theirs).
func addTexts(code string, m map[string]string) {
	if moreText[code] == nil {
		moreText[code] = map[string]string{}
	}
	for k, v := range m {
		moreText[code][k] = v
	}
}

// from is key's sentence from a {Persian, English} table in l, else in
// English.
func (l pageLang) from(table string, base map[string][2]string, key string) string {
	switch l.code() {
	case "fa":
		return base[key][0]
	case "en":
		return base[key][1]
	}
	if v, ok := moreText[l.code()][table+"."+key]; ok {
		return v
	}
	return base[key][1]
}

// pick is a sentence written here in Persian and English, or its
// translation under table.key.
func (l pageLang) pick(table, key, fa, en string) string {
	switch l.code() {
	case "fa":
		return fa
	case "en":
		return en
	}
	if v, ok := moreText[l.code()][table+"."+key]; ok {
		return v
	}
	return en
}

// pageText holds every sentence of the page as {Persian, English}. A sentence
// with a value inside is split into an "A" part before it and a "B" part after.
var pageText = map[string][2]string{
	"remaining":    {"باقی‌مانده", "remaining"},
	"days":         {"روز", "days"},
	"of":           {"از", "of"},
	"used":         {"مصرف شده", "used"},
	"until":        {"تا", "until"},
	"devAtOnce":    {"دستگاه هم‌زمان", "devices at once"},
	"pausedUntil":  {"متوقف تا", "Paused until"},
	"pending":      {"شروع از اولین اتصال", "Starts on first connection"},
	"online":       {"آنلاین", "Online"},
	"active":       {"فعال", "Active"},
	"unlimited":    {"نامحدود", "Unlimited"},
	"renewNow":     {"با دکمهٔ «تمدید» همین حالا تمدیدش کنید.", "Renew it now with the Renew button."},
	"renewSupport": {"برای تمدید با پشتیبانی تماس بگیرید.", "Contact support to renew."},
	"pausedA":      {"از تعداد مجاز دستگاه هم‌زمان بیشتر وصل شده بودید؛ اتصال تا ساعت", "You were connected from more devices than allowed, so the connection is paused until"},
	"pausedB":      {"متوقف است و بعد خودکار برمی‌گردد.", "and then comes back by itself."},
	"renewTitle":   {"تمدید یا خرید حجم", "Renew or buy data"},
	"renewSub":     {"پلن‌ها و پرداخت در فروشگاه", "Plans and payment in the store"},
	"renew":        {"تمدید", "Renew"},
	"connect":      {"اتصال", "Connect"},
	"step1A":       {"برنامهٔ", "Install"},
	"step1B":       {"را نصب کنید", ""},
	"step2":        {"اشتراک را اضافه کنید", "Add your subscription"},
	"addTo":        {"افزودن به", "Add to"},
	"step3":        {"در برنامه «اتصال» را بزنید", "Tap Connect in the app"},
	"otherApp":     {"برنامهٔ دیگری دارید؟", "Using another app?"},
	"allApps":      {"همهٔ برنامه‌ها", "Every app"},
	"replay":       {"دوباره نشان بده", "Show it again"},
	"system":       {"سیستم دستگاه", "Your device's system"},

	// the apps, each with a subscription address of its own (apps.go)
	"apps":       {"برنامه‌ها", "Apps"},
	"appsSub":    {"هر برنامه لینک مخصوص خودش را می‌گیرد و در آن فقط پروتکل‌هایی هست که باز می‌کند؛ پس هیچ خط مرده‌ای در برنامه نمی‌بینید.", "Each app gets a link of its own holding only the protocols it opens, so no dead line shows up in it."},
	"kindY":      {"پشتیبانی می‌شود", "supported"},
	"kindN":      {"پشتیبانی نمی‌شود", "not supported"},
	"kindQ":      {"تأیید نشده", "not confirmed"},
	"fromVer":    {"از نسخهٔ", "from"},
	"coverAll":   {"همهٔ پروتکل‌های شما را باز می‌کند", "Opens all your protocols"},
	"coverNone":  {"هیچ‌کدام از پروتکل‌های شما را باز نمی‌کند", "Opens none of your protocols"},
	"coverSome":  {"{n} از {m} پروتکل شما را باز می‌کند", "Opens {n} of your {m} protocols"},
	"suggested":  {"پیشنهادی", "Suggested"},
	"paid":       {"پولی", "Paid"},
	"getFree":    {"رایگان، از {s}", "Free, from {s}"},
	"getPaid":    {"پولی، از {s}", "Paid, from {s}"},
	"appSite":    {"سایت برنامه", "Website"},
	"appSiteIn":  {"سایت برنامه", "the app's site"},
	"copyOwn":    {"کپی لینک این برنامه", "Copy its link"},
	"pasteOwn":   {"این برنامه افزودن با یک لمس ندارد: لینک را در آن به‌عنوان اشتراک (Subscription) اضافه کنید.", "This app has no one-tap add: paste the link in it as a subscription."},
	"addAs":      {"یا افزودن به‌صورت", "Or add as"},
	"allKinds":   {"همهٔ پروتکل‌ها در این برنامه", "Every protocol in this app"},
	"readsT":     {"باز می‌کند", "Opens"},
	"notT":       {"باز نمی‌کند", "Doesn't open"},
	"unsureT":    {"تأیید نشده", "Not confirmed"},
	"unsureHint": {"پروتکلی که برای این برنامه تأیید نشده در لینک مخصوصش نیست؛ لینک دستی پایین صفحه همه را دارد.", "A protocol not confirmed for this app is left out of its link; the manual link below holds every one."},
	"sep":        {"، ", ", "},
	"ownT":       {"پروتکل‌هایی با برنامهٔ مخصوص", "Protocols with an app of their own"},
	"ownSub":     {"این پروتکل‌ها برنامهٔ خودشان را می‌خواهند؛ اگر یکی از برنامه‌های بالا هم بازشان کند، روی کارتش آمده است.", "These take an app of their own; where one of the apps above opens one too, its card says so."},
	"ownFor":     {"برای", "For"},
	"ownShow":    {"نمایش خط", "Show its line"},
	"ownNone":    {"برای این سیستم نسخه‌ای ندارد.", "Not available on this system."},
	"ownOpenTg":  {"باز کردن در تلگرام", "Open in Telegram"},
	"ownAddTT":   {"افزودن به TrustTunnel", "Add to TrustTunnel"},
	"ownFile":    {"دانلود فایل \u2068{f}\u2069", "Download the {f} file"},
	"own_mtproto": {"پراکسی تلگرام فقط داخل خود تلگرام کار می‌کند؛ با یک لمس به تلگرام اضافه می‌شود.",
		"The Telegram proxy works only inside Telegram; one tap adds it there."},
	"own_tt": {"TrustTunnel برنامهٔ خودش را دارد (Shadowrocket هم بازش می‌کند)؛ با یک لمس به آن اضافه می‌شود.",
		"TrustTunnel has an app of its own (Shadowrocket opens it too); one tap adds it."},
	"own_awg": {"AmneziaWG در برنامهٔ AmneziaWG یا AmneziaVPN باز می‌شود: فایل را دانلود کنید و در برنامه وارد کنید.",
		"AmneziaWG opens in the AmneziaWG or AmneziaVPN app: download the file and import it there."},
	"own_ovpn": {"OpenVPN در OpenVPN Connect باز می‌شود: فایل را دانلود و در برنامه وارد کنید؛ نام کاربری و رمز روی کارت همان خط است.",
		"OpenVPN opens in OpenVPN Connect: download the file and import it; the username and password are on its line's card."},
	"own_dnstunnel": {"تونل DNS در برنامهٔ SlipNet (اندروید) باز می‌شود: لینکش را از کارت همان خط وارد کنید.",
		"The DNS tunnel opens in the SlipNet app (Android): import its link from its line's card."},
	"anyT":         {"لینک دستی، برای هر برنامه", "Manual link, for any app"},
	"anySub":       {"در هر برنامه‌ای که لینک اشتراک می‌گیرد کار می‌کند و همهٔ پروتکل‌ها را دارد؛ هر برنامه شکلی را می‌گیرد که می‌خواند.", "Works in any app that takes a subscription link and holds every protocol; each app gets the form it reads."},
	"subLink":      {"لینک اشتراک", "Subscription link"},
	"copy":         {"کپی", "Copy"},
	"showQR":       {"نمایش QR", "Show QR"},
	"week":         {"مصرف ۷ روز گذشته", "Last 7 days"},
	"perDayA":      {"روزی", ""},
	"perDayB":      {"", "a day"},
	"runsA":        {"با همین روند، حجم شما حدود", "At this pace your data runs out in about"},
	"runsB":        {"دیگر تمام می‌شود", ""},
	"runsSoon":     {"، زودتر از پایان زمان اشتراک", ", before your time ends"},
	"devices":      {"دستگاه‌های وصل", "Connected devices"},
	"unknownPlace": {"مکان نامشخص", "Unknown place"},
	"server":       {"سرور", "server"},
	"devHint":      {"فقط دستگاه‌های خود شما در ۵ دقیقهٔ گذشته. اگر دستگاهی را نمی‌شناسید، به پشتیبانی بگویید.", "Only your own devices in the last 5 minutes. If you don't recognise one, tell support."},
	"configs":      {"کانفیگ‌ها", "Configs"},
	"download":     {"دانلود", "Download"},
	"amneziaHint":  {"در برنامهٔ AmneziaVPN یا AmneziaWG فایل را وارد کنید یا کد QR را اسکن کنید.", "Import the file in AmneziaVPN or AmneziaWG, or scan the QR code."},
	"ovpnHint":     {"فایل را در OpenVPN Connect (یا OpenVPN GUI و Tunnelblick) وارد کنید؛ وقتی نام کاربری و رمز خواست، این‌ها را بزنید:", "Import the file in OpenVPN Connect (or OpenVPN GUI, Tunnelblick); when it asks for a username and password, type these:"},
	"ovpnAgain":    {"اگر این فایل را قبلاً گرفته‌اید، یک بار دیگر دانلودش کنید: فایل تازه IPv6 و DNS را هم داخل VPN نگه می‌دارد.", "If you downloaded this file before, download it once more: the new one keeps IPv6 and DNS inside the VPN too."},
	"sshHint":      {"در برنامهٔ Hiddify این لینک را وارد کنید (یا لینک اشتراک را). در NetMod، HTTP Injector و برنامه‌های دیگر SSH این مشخصات را دستی وارد کنید:", "Import this link in the Hiddify app (or the subscription link). In NetMod, HTTP Injector and other SSH apps, type these details in by hand:"},
	"masqueHint":   {"این لینک را در v2rayNG نسخهٔ ۲٫۴ یا جدیدتر وارد کنید یا کد QR را اسکن کنید. در v2rayN نسخهٔ ۸٫۰ یا جدیدتر یک سرور MASQUE بسازید و این مشخصات را دستی وارد کنید (اگر جدیدترین نسخهٔ برنامه در گیت‌هاب قدیمی‌تر است، جدیدترین پیش‌انتشار آن را بگیرید):", "Import this link in v2rayNG 2.4 or newer, or scan the QR code. In v2rayN 8.0 or newer, add a MASQUE server and type these details in by hand (where an app's newest release on GitHub is older, take its newest pre-release):"},
	"openReads":    {"این خط رمزنگاری ندارد: هر کسی سر راه می‌تواند محتوایش را بخواند.", "This line is not encrypted: everyone on the way can read what passes on it."},
	"appReads":     {"برنامه این خط بررسی نمی‌کند که سرور همان سرور درست است: کسی که خود را جای آن بزند می‌تواند محتوایش را بخواند.", "The app of this line does not check that the server is the right one: someone who poses as it can read what passes."},
	"relayReads":   {"سرور داخل کشور می‌تواند محتوای این خط را بخواند.", "The server inside the country can read what passes on this line."},
	"relaySealed":  {"خط 🔒 کنار آن تا سرور خارج رمز می‌ماند. اگر برنامه شما آن را باز می‌کند، از همان استفاده کنید.", "The one marked 🔒 stays encrypted up to the server abroad. Use that one if your app opens it."},
	"slipHint":     {"در برنامهٔ SlipNet لینک را وارد کنید (Import) یا کد QR را اسکن کنید.", "Import the link in SlipNet or scan the QR code."},
	"slipByHand":   {" در DNSTT.XYZ هم می‌توانید این مشخصات را دستی وارد کنید:", " You can also type these details into DNSTT.XYZ by hand:"},
	"botTitle":     {"هشدار حجم و تاریخ در تلگرام", "Data and date alerts in Telegram"},
	"openBot":      {"باز کردن ربات", "Open the bot"},
	"emTitle":      {"بستهٔ اضطراری برای قطعی اینترنت", "Emergency pack for an internet shutdown"},
	"emBody":       {"یک فایل که بدون اینترنت باز می‌شود: مسیرهایی که در قطعی شانس بیشتری دارند (تونل‌های DNS و پینگ، رله و CDN)، دو خط خوب این هفته، کارهایی که باید همین حالا روی هر دستگاه انجام دهید و راه گرفتن Psiphon و Tor. همین حالا بگیرید و در Files یا Downloads نگه دارید.", "One file that opens without internet: the routes most likely to last in a shutdown (DNS and ping tunnels, relays and the CDN), this week's two best lines, what to do on each device right now, and how to get Psiphon and Tor. Get it now and keep it in Files or Downloads."},
	"emGet":        {"دانلود بستهٔ اضطراری", "Download the emergency pack"},
	"emKey":        {"این فایل کلید اشتراک شماست: آن را برای کسی نفرستید. هر بار بستهٔ تازه گرفتید، قبلی را پاک کنید.", "This file is the key to your subscription: do not send it to anyone. Each time you get a new one, delete the old one."},
	"support":      {"پشتیبانی", "Support"},
	"contact":      {"تماس", "Contact"},
	"limited":      {"حجم اشتراک تمام شده", "Your data has run out"},
	"expired":      {"مدت اشتراک تمام شده", "Your subscription has expired"},
	"disabled":     {"حساب غیرفعال است", "The account is disabled"},
	"supTitle":     {"گفتگو با پشتیبانی", "Talk to support"},
	"supEmpty":     {"سؤال یا مشکلی دارید؟ همین‌جا بنویسید؛ جواب هم همین‌جا می‌آید.", "A question or a problem? Write here; the answer comes back here too."},
	"supPlace":     {"پیامتان را بنویسید…", "Write your message…"},
	"supSend":      {"ارسال", "Send"},
	"supYou":       {"شما", "You"},
	"supStaff":     {"پشتیبانی", "Support"},
	"supSeen":      {"دیده شد", "Seen"},
	"supSent":      {"فرستاده شد", "Sent"},
	"supRate":      {"پیام‌های زیادی فرستادید؛ کمی بعد دوباره بنویسید.", "Too many messages; write again a little later."},
	"supLong":      {"پیام طولانی است؛ کوتاه‌ترش کنید.", "The message is too long; make it shorter."},
	"supFail":      {"پیام فرستاده نشد؛ اتصال را بررسی کنید و دوباره بفرستید.", "The message was not sent; check the connection and send it again."},
	"myRoutes":     {"مسیرهای من", "My routes"},
	"upd":          {"به‌روز", "Updated"},
	"stale":        {"پاسخی از سرور نیامد؛ آخرین داده", "No answer from the server; last data"},
	"mapEmptyT":    {"هنوز از هیچ دستگاهی وصل نشده‌اید", "No device is connected yet"},
	"mapEmptyB":    {"سرورهای شما روی نقشه‌اند. بعد از اتصال، مسیرتان همین‌جا روشن می‌شود.", "Your servers are on the map. Once you connect, your route lights up right here."},
	"toGuide":      {"راهنمای اتصال", "How to connect"},
	"lgServers":    {"سرور", "Server"},
	"lgRelay":      {"رله", "Relay"},
	"lgPlaces":     {"مکان شما", "Your place"},
	"usage":        {"مصرف", "Usage"},
	"r24":          {"۲۴ ساعت", "24 hours"},
	"r7":           {"۷ روز", "7 days"},
	"r30":          {"۳۰ روز", "30 days"},
	"avgDay":       {"میانگین روزانه", "A day on average"},
	"timeEnds":     {"پایان زمان", "Time ends"},
	"dataEnds":     {"پایان حجم با این روند", "Data ends at this pace"},
	"dataLasts":    {"حجم تا پایان زمان کافی است", "The data lasts to the end"},
	"noUsage":      {"هنوز مصرفی ثبت نشده است.", "No use recorded yet."},
	"conns":        {"اتصال‌های من", "My connections"},
	"connsNone":    {"الان هیچ دستگاهی وصل نیست.", "No device is connected right now."},
	"lines":        {"خطوط اتصال", "Lines"},
	"linesSub":     {"هر خط یک مسیر به یکی از سرورهاست. با انتخاب هر خط، سرورش روی نقشه روشن می‌شود.", "Each line is one route to one of the servers. Pick a line to light its server on the map."},
	"all":          {"همه", "All"},
	"direct":       {"مستقیم", "Direct"},
	"viaRelay":     {"از راه رلهٔ", "Through relay"},
	"viaCDN":       {"از راه CDN", "Through the CDN"},
	"pathRelay":    {"رله", "Relay"},
	"pathCDN":      {"CDN", "CDN"},
	"rankGood":     {"پیشنهاد برای شبکهٔ شما", "Recommended on your network"},
	"rankWeak":     {"روی شبکهٔ شما ضعیف بوده", "Weak on your network lately"},
	"details":      {"QR و جزئیات", "QR and details"},
	"detailsOnly":  {"جزئیات", "Details"}, // a line with no QR code (an .ovpn file)
	"qrFail":       {"کد QR بارگذاری نشد؛ دوباره باز کنید.", "The QR code did not load; open it again."},
	"hide":         {"بستن", "Close"},
	"findLine":     {"جستجوی خط", "Find a line"},
	"shownOf":      {"از", "of"},
	"noLine":       {"خطی با این انتخاب نیست.", "No line matches."},
	"showAll":      {"نمایش همهٔ %d خط", "Show all %d lines"},
	"fam_reality":  {"Reality", "Reality"},
	"fam_cdn":      {"CDN", "CDN"},
	"fam_udp":      {"UDP", "UDP"},
	"fam_classic":  {"کلاسیک", "Classic"},
	"country":      {"کشور", "Country"},
	"plan":         {"پلن", "Plan"},
	"since":        {"عضو از", "Member since"},
	"timeLabel":    {"زمان", "Time"},
	"dataLabel":    {"حجم", "Data"},
	"noTimeLimit":  {"بدون محدودیت زمانی", "No time limit"},
	"copied":       {"کپی شد", "Copied"},
	"orders":       {"تمدید و سفارش‌ها", "Renewals and orders"},
	"myPlate":      {"اشتراک من", "My subscription"},
	"rangeLabel":   {"بازهٔ نمودار", "Chart range"},
	"filters":      {"فیلتر خطوط", "Filter lines"},
	"ending":       {"رو به پایان", "Ending soon"},
	"yourNet":      {"شبکهٔ شما", "your network"},
	"onNet":        {"روی", "on"},
	"inCountry":    {"در کشور شما", "in your country"},
	"inPlace":      {"در {country}", "in {country}"},
	"whyGood":      {"{where}، این هفته برای {n} کاربر خوب کار کرده است", "Worked well for {n} users {where} this week"},
	"whyGood1":     {"{where}، این هفته خوب کار کرده است", "Worked well {where} this week"},
	"whyWeak":      {"{where}، این هفته کند بوده است", "Slow {where} this week"},
	"devUnit":      {"دستگاه", "devices"},
	"getApp":       {"دریافت برنامه", "Get the app"},
	"usageHourly":  {"مصرف هر ساعت ثبت می‌شود؛ ستون‌ها ساعتی پس از اولین اتصال اینجا می‌آیند.", "Use is recorded every hour; the bars appear here within an hour of the first connection."},
	"membership":   {"اشتراک و تمدید", "Membership and renewal"},
	"noUseRange":   {"در این بازه مصرفی نبوده است.", "No use in this range."},
	"rwToday":      {"امروز", "Today"},
	"rwShort":      {"با این روند، حجم {date} تمام می‌شود", "At this pace the data runs out on {date}"},
	"fcast":        {"پیش‌بینی", "forecast"},
	"paceLbl":      {"روند روزانه", "Daily pace"},
	"dataOut":      {"پایان حجم", "Data runs out"},
	"renewEnding":  {"تمدید پیش از پایان", "Renew before it ends"},
	// the welcome, once on each device (and again from the ? at the top)
	"welOpen":      {"راهنمای خوش‌آمد", "Welcome guide"},
	"welA":         {"خوش آمدید،", "Welcome,"},
	"welSub":       {"این صفحهٔ اشتراک شماست؛ هرچه برای وصل شدن و نگه داشتن اشتراک لازم دارید همین‌جاست.", "This is your subscription page: everything you need to connect and look after your subscription is here."},
	"welWhatT":     {"این صفحه چه نشان می‌دهد", "What this page shows"},
	"welWhat":      {"حجم و روزهای باقی‌مانده، دستگاه‌های وصل، مسیرتان روی نقشه، مصرف روزانه و خطوط اتصال؛ همه زنده به‌روز می‌شوند.", "Data and days left, the devices connected, your route on the map, daily use and your connection lines, all kept up to date live."},
	"welLinkT":     {"لینک اشتراک شما", "Your subscription link"},
	"welLink":      {"این لینک فقط مال شماست؛ آن را به کسی ندهید. بخش «اتصال» آن را با یک لمس به برنامه اضافه می‌کند.", "This link is yours alone: don't share it. The Connect section adds it to an app in one tap."},
	"welToConnect": {"رفتن به بخش اتصال", "Go to Connect"},
	"welHomeT":     {"این صفحه را روی صفحهٔ اصلی بگذارید", "Put this page on your home screen"},
	"welHomeSub":   {"تا هر وقت خواستید با یک لمس حجم و زمانتان را ببینید.", "So your data and time are one tap away, any time."},
	"welIos1":      {"این صفحه را در Safari باز کنید و دکمهٔ «اشتراک‌گذاری» (مربع با پیکان رو به بالا) را بزنید.", "Open this page in Safari and tap Share (the square with an arrow)."},
	"welIos2":      {"در فهرست، «Add to Home Screen» (افزودن به صفحهٔ اصلی) را بزنید.", "In the list, tap Add to Home Screen."},
	"welIos3":      {"«Add» را بزنید؛ آیکون این صفحه روی صفحهٔ اصلی می‌آید.", "Tap Add: the page's icon appears on your home screen."},
	"welAnd1":      {"این صفحه را در Chrome باز کنید و منوی ⋮ بالای صفحه را بزنید.", "Open this page in Chrome and tap the ⋮ menu at the top."},
	"welAnd2":      {"«Add to Home screen» (افزودن به صفحهٔ اصلی) را بزنید.", "Tap Add to Home screen."},
	"welAnd3":      {"«Add» را بزنید؛ آیکون این صفحه روی صفحهٔ اصلی می‌آید.", "Tap Add: the page's icon appears on your home screen."},
	"welDesk1":     {"در Chrome یا Edge: از منوی ⋮ گزینهٔ «Install page as app» یا «Create shortcut» را بزنید.", "In Chrome or Edge: in the ⋮ menu, choose Install page as app (or Create shortcut)."},
	"welDesk2":     {"در Safari روی مک: منوی File و بعد «Add to Dock».", "In Safari on a Mac: File › Add to Dock."},
	"welDesk3":     {"در هر مرورگر دیگری: صفحه را نشانه‌گذاری کنید (\u2068Ctrl+D\u2069 یا \u2068⌘D\u2069).", "In any other browser: bookmark it (Ctrl+D or ⌘D)."},
	"welManT":      {"مدیریت اتصال", "Managing your connection"},
	"welMan1":      {"در بخش «اتصال» سیستم دستگاه را انتخاب کنید، برنامهٔ پیشنهادی را نصب کنید و اشتراک را با یک لمس اضافه کنید.", "In Connect, pick your system, install the suggested app and add the subscription with one tap."},
	"welMan2":      {"اگر خطی کند یا قطع شد، اشتراک را در برنامه به‌روز کنید (Update) و خط دیگری را امتحان کنید؛ خطوطی که «پیشنهاد برای شبکهٔ شما» دارند معمولاً بهترند.", "If a line is slow or cut off, update the subscription in the app and try another line; lines marked Recommended on your network usually do best."},
	"welMan3":      {"حجم، روزها و دستگاه‌های هم‌زمان روی کارت اشتراک است؛ پیش از تمام شدنشان تمدید کنید.", "Your data, days and devices at once are on the subscription card; renew before they run out."},
	"welSupT":      {"پشتیبانی", "Support"},
	"welSupWeb":    {"سؤال یا مشکلی داشتید، پایین همین صفحه برای پشتیبانی بنویسید؛ جواب هم همان‌جا می‌آید.", "Questions or problems? Write to support at the bottom of this page; the answer comes back there."},
	"welSupLink":   {"برای تماس با پشتیبانی از دکمهٔ زیر استفاده کنید.", "Reach support with the button below."},
	"welSupBot":    {"ربات تلگرام هم پیش از تمام شدن حجم یا زمان خبرتان می‌کند.", "The Telegram bot also lets you know before your data or time runs out."},
	"welSupNone":   {"برای پشتیبانی با کسی تماس بگیرید که این اشتراک را به شما داده است.", "For support, contact whoever gave you this subscription."},
	"welToSup":     {"رفتن به پشتیبانی", "Go to support"},
	"welAgain":     {"این راهنما را هر وقت خواستید از دکمهٔ ؟ بالای صفحه دوباره باز کنید.", "Open this guide again any time with the ? at the top."},
	"welGo":        {"متوجه شدم، شروع کنیم", "Got it, let's start"},
	"langMenu":     {"زبان", "Language"},
}

// langLink is one language in the page's language menu.
type langLink struct {
	Code, Name, Dir, Href string
	On                    bool
}

// langLinks are this page's address in every language, keeping its query
// (?renew=, ?plan=), the page's own first.
func (l pageLang) langLinks(r *http.Request) []langLink {
	out := make([]langLink, 0, len(i18n.All))
	for _, x := range i18n.All {
		q := r.URL.Query()
		q.Del("e")
		q.Del("m")
		q.Set("lang", x.Code)
		out = append(out, langLink{Code: x.Code, Name: x.Name, Dir: x.Dir(), Href: "?" + q.Encode(), On: x.Code == l.code()})
	}
	return out
}

// texts is the page's sentences in its language.
func (l pageLang) texts() map[string]string {
	out := make(map[string]string, len(pageText))
	for k := range pageText {
		out[k] = l.onPage("page", pageText, k)
	}
	return out
}

// onPage is from for a page's own table of sentences (rendered as HTML only).
// A sentence a right-to-left language still lacks shows in English isolated
// left to right (U+2066…U+2069), so its punctuation and numbers keep their
// order on the right-to-left page. Never for text that leaves the page (a
// config's name, a header, a bot message).
func (l pageLang) onPage(table string, base map[string][2]string, key string) string {
	v := l.from(table, base, key)
	if c := l.code(); v != "" && c != "fa" && l.info().RTL {
		if _, ok := moreText[c][table+"."+key]; !ok {
			return "⁦" + v + "⁩"
		}
	}
	return v
}

func (l pageLang) t(key string) string { return l.from("page", pageText, key) }

// mapPoint is a place on the page's small map, rounded to a tenth of a degree
// (the city, which the device list already names). No address is sent.
type mapPoint struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Name string  `json:"name"`
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
