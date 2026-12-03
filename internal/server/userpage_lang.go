package server

// The user's page in Persian (the default) or English. The visitor picks the
// language with the switch at the top (?lang=en or ?lang=fa); the choice is
// kept in a cookie for a year so the page opens in it next time.

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type pageLang struct{ en bool }

const pageLangCookie = "dvx_page_lang"

func (s *Server) pageLangFor(w http.ResponseWriter, r *http.Request) pageLang {
	if q := r.URL.Query().Get("lang"); q == "en" || q == "fa" {
		http.SetCookie(w, &http.Cookie{Name: pageLangCookie, Value: q, Path: s.SubPath(), MaxAge: 365 * 86400,
			HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil})
		return pageLang{en: q == "en"}
	}
	if c, err := r.Cookie(pageLangCookie); err == nil {
		return pageLang{en: c.Value == "en"}
	}
	return pageLang{}
}

func (l pageLang) code() string {
	if l.en {
		return "en"
	}
	return "fa"
}

func (l pageLang) dir() string {
	if l.en {
		return "ltr"
	}
	return "rtl"
}

// num writes a number in the page's digits.
func (l pageLang) num(v any) string {
	s := fmt.Sprint(v)
	if l.en {
		return s
	}
	return faDigits(s)
}

// bytes is "26.4 GB" or "۲۶٫۴ گیگ": one decimal below 100, none above.
func (l pageLang) bytes(b int64) string {
	if !l.en {
		return faBytes(b)
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v, i := float64(b), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := fmt.Sprintf("%.1f", v)
	if v >= 100 || i == 0 {
		s = fmt.Sprintf("%.0f", v)
	}
	return strings.TrimSuffix(s, ".0") + " " + units[i]
}

// date is "3 Feb 2027" or the Persian calendar date.
func (l pageLang) date(t time.Time) string {
	if !l.en {
		return faDate(t)
	}
	return t.Format("2 Jan 2006")
}

func (l pageLang) ago(sec int64) string {
	if !l.en {
		return faAgo(sec)
	}
	switch {
	case sec < 60:
		return "just now"
	case sec < 3600:
		return fmt.Sprint(sec/60) + " min ago"
	default:
		return fmt.Sprint(sec/3600) + " h ago"
	}
}

// weekdays are the initials under the week's bars, Sunday first.
func (l pageLang) weekdays() []string {
	if l.en {
		return []string{"S", "M", "T", "W", "T", "F", "S"}
	}
	return []string{"ی", "د", "س", "چ", "پ", "ج", "ش"}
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
	"storePhone":   {"از فروشگاه برنامه‌های گوشی", "From your phone's app store"},
	"storeIos":     {"رایگان، از App Store", "Free, from the App Store"},
	"storeAndroid": {"رایگان، از Google Play یا سایت برنامه", "Free, from Google Play or the app's site"},
	"storeDesk":    {"از سایت برنامه، برای ویندوز و مک", "From the app's site, for Windows and Mac"},
	"step2":        {"اشتراک را اضافه کنید", "Add your subscription"},
	"addTo":        {"افزودن به", "Add to"},
	"step3":        {"در برنامه «اتصال» را بزنید", "Tap Connect in the app"},
	"otherApp":     {"برنامهٔ دیگری دارید؟", "Using another app?"},
	"replay":       {"دوباره نشان بده", "Show it again"},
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
	"sshHint":      {"در برنامهٔ Hiddify این لینک را وارد کنید (یا لینک اشتراک را). در NetMod، HTTP Injector و برنامه‌های دیگر SSH این مشخصات را دستی وارد کنید:", "Import this link in the Hiddify app (or the subscription link). In NetMod, HTTP Injector and other SSH apps, type these details in by hand:"},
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
	"inIran":       {"در ایران", "in Iran"},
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
	"otherLang":    {"EN", "فا"},
	"otherHref":    {"?lang=en", "?lang=fa"},
	"otherName":    {"English", "فارسی"},
}

// texts is the page's sentences in its language.
func (l pageLang) texts() map[string]string {
	out := make(map[string]string, len(pageText))
	i := 0
	if l.en {
		i = 1
	}
	for k, v := range pageText {
		out[k] = v[i]
	}
	return out
}

func (l pageLang) t(key string) string {
	if l.en {
		return pageText[key][1]
	}
	return pageText[key][0]
}

// mapPoint is a place on the page's small map, rounded to a tenth of a degree
// (the city, which the device list already names). No address is sent.
type mapPoint struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Name string  `json:"name"`
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
