package server

// The user page's word on each entry config (entries.go): what it goes
// through and which apps open it.

func init() {
	for k, v := range entryPageText {
		pageText[k] = v
	}
}

var entryPageText = map[string][2]string{
	"entry_psiphon": {
		"اول به Psiphon وصل می‌شود و از آنجا به سرور می‌رسد. فقط در برنامهٔ Hiddify (نسخهٔ ۴٫۰٫۵ به بعد) باز می‌شود: لینک اشتراک را در Hiddify وارد کنید.",
		"Connects to Psiphon first and reaches the server through it. Opens in the Hiddify app only (4.0.5 or later): import the subscription link in Hiddify.",
	},
	"entry_warp": {
		"اول به WARP کلادفلر وصل می‌شود و از آنجا به سرور می‌رسد. با لینک اشتراک در Hiddify، برنامه‌های Clash Meta (FlClash، Clash Verge Rev، Clash Party)، برنامه‌های sing-box و v2rayNG و v2rayN (اشتراک JSON) باز می‌شود.",
		"Connects to Cloudflare WARP first and reaches the server through it. Opens with the subscription link in Hiddify, the Clash Meta apps (FlClash, Clash Verge Rev, Clash Party), the sing-box apps, and v2rayNG and v2rayN (JSON subscription).",
	},
	"entry_masque": {
		"اول به WARP روی MASQUE (HTTP/3 روی پورت ۴۴۳) وصل می‌شود و از آنجا به سرور می‌رسد. با لینک اشتراک در Hiddify (نسخهٔ ۵ به بعد) و برنامه‌های Clash Meta با هستهٔ mihomo ۱٫۱۹٫۲۰ به بعد باز می‌شود.",
		"Connects to WARP over MASQUE (HTTP/3 on port 443) first and reaches the server through it. Opens with the subscription link in Hiddify 5 or later and in Clash Meta apps on mihomo 1.19.20 or later.",
	},
	"entry_tor": {
		"از شبکهٔ Tor به سرور می‌رسد: کند است، برای وقتی که چیز دیگری باز نمی‌شود. فقط در Hiddify (نسخهٔ ۴٫۰٫۵ به بعد)، با لینک اشتراک.",
		"Reaches the server through the Tor network: slow, for when nothing else opens. Hiddify only (4.0.5 or later), with the subscription link.",
	},
	"entry_local": {
		"از برنامهٔ ضدفیلتری رد می‌شود که روی همین دستگاه روشن است (مثل Psiphon، Oblivion یا Orbot): اول آن برنامه را روشن کنید. با لینک اشتراک در Hiddify، برنامه‌های Clash Meta و sing-box و v2rayNG و v2rayN (اشتراک JSON) باز می‌شود.",
		"Goes through an anti-censorship app running on this device (such as Psiphon, Oblivion or Orbot): turn that app on first. Opens with the subscription link in Hiddify, the Clash Meta and sing-box apps, and v2rayNG and v2rayN (JSON subscription).",
	},
	"entry_custom": {
		"اول از یک پراکسی دیگر رد می‌شود و از آنجا به سرور می‌رسد. با لینک اشتراک در Hiddify و v2rayNG و v2rayN (اشتراک JSON) باز می‌شود؛ اگر آن پراکسی SOCKS یا HTTP باشد، در برنامه‌های Clash Meta و sing-box هم.",
		"Goes through another proxy first and reaches the server from there. Opens with the subscription link in Hiddify and in v2rayNG and v2rayN (JSON subscription); when that proxy is SOCKS or HTTP, also in the Clash Meta and sing-box apps.",
	},
	"entry_tunnel": {
		"از تونل کلادفلر به سرور می‌رسد: برنامه فقط به کلادفلر وصل می‌شود. یک کانفیگ معمولی است و در همهٔ برنامه‌ها باز می‌شود؛ اگر روزی وصل نشد، اشتراک را به‌روز کنید (نام تونل موقت گاهی عوض می‌شود).",
		"Reaches the server through a Cloudflare Tunnel: the app connects only to Cloudflare. A plain config that opens in every app; if one day it stops connecting, update the subscription (a quick tunnel's name changes now and then).",
	},
	"entry_worker": {
		"از یک Worker کلادفلر به سرور می‌رسد: برنامه فقط به کلادفلر وصل می‌شود. یک کانفیگ معمولی است و در همهٔ برنامه‌ها باز می‌شود.",
		"Reaches the server through a Cloudflare Worker: the app connects only to Cloudflare. A plain config that opens in every app.",
	},
}
