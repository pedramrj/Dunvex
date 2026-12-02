package server

// The shop and its order pages in Persian (the default) or English, chosen
// like the subscription page: ?lang=en or ?lang=fa, kept in a cookie.

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/store"
)

var shopText = map[string][2]string{
	"renewTitle":    {"تمدید اشتراک", "Renew your subscription"},
	"renewLead":     {"پلنی را برای %s انتخاب کنید؛ روزها به زمان باقی‌مانده اضافه می‌شود و حجم مانده از بین نمی‌رود.", "Pick a plan for %s: its days are added to the time left, and the data left is kept."},
	"lead":          {"پلن خود را انتخاب کنید؛ بعد از پرداخت، لینک اشتراک همین‌جا آماده است.", "Pick a plan; once it is paid, your subscription link is ready right here."},
	"data":          {"حجم", "Data"},
	"days":          {"مدت", "Duration"},
	"devices":       {"دستگاه هم‌زمان", "Devices at once"},
	"startFirst":    {"شروع با اولین اتصال", "Starts at the first connection"},
	"renewWith":     {"تمدید با این پلن", "Renew with this plan"},
	"buy":           {"خرید", "Buy"},
	"noPlans":       {"فعلاً پلنی برای فروش نیست.", "No plans are on sale right now."},
	"renewPlan":     {"تمدید %s", "Renew: %s"},
	"buyPlan":       {"خرید %s", "Buy %s"},
	"payMethod":     {"روش پرداخت", "How to pay"},
	"noMethods":     {"روش پرداختی فعال نیست.", "No payment method is available."},
	"contact":       {"شماره تماس یا آیدی تلگرام (برای پیگیری، اختیاری)", "Phone number or Telegram username (to follow up, optional)"},
	"continue":      {"ادامه و پرداخت", "Continue to payment"},
	"backPlans":     {"بازگشت به پلن‌ها", "Back to the plans"},
	"order":         {"سفارش", "Order"},
	"status":        {"وضعیت", "Status"},
	"amount":        {"مبلغ", "Amount"},
	"payment":       {"پرداخت", "Payment"},
	"note":          {"توضیح", "Note"},
	"cardTitle":     {"کارت‌به‌کارت", "Card transfer"},
	"cardLead":      {"مبلغ %s %s را به یکی از کارت‌های زیر واریز کنید و رسید را بفرستید.", "Transfer %s %s to one of these cards and send the receipt."},
	"copy":          {"کپی", "Copy"},
	"receiptPhoto":  {"عکس رسید (JPG، PNG یا WebP، تا ۵ مگابایت)", "Photo of the receipt (JPG, PNG or WebP, up to 5 MB)"},
	"receiptRef":    {"یا شمارهٔ پیگیری / چهار رقم آخر کارت", "Or the tracking number / last four digits of the card"},
	"sendReceipt":   {"ارسال رسید", "Send the receipt"},
	"gotReceipt":    {"رسید شما رسید.", "We have your receipt."},
	"afterApproval": {"بعد از تأیید، همین صفحه به‌روز می‌شود", "Once it is approved, this page updates"},
	"tgToo":         {" و در تلگرام هم خبرتان می‌کنیم", " and we tell you in Telegram too"},
	"onlineTitle":   {"پرداخت آنلاین", "Pay online"},
	"onlineLead":    {"با درگاه زرین‌پال پرداخت کنید؛ بعد از پرداخت به همین صفحه برمی‌گردید.", "Pay through ZarinPal; you come back to this page afterwards."},
	"payAmount":     {"پرداخت", "Pay"},
	"usdtTitle":     {"USDT روی شبکهٔ ترون (TRC20)", "USDT on Tron (TRC20)"},
	"usdtLead":      {"دقیقاً همین مقدار را بفرستید؛ سه رقم آخر سفارش شما را مشخص می‌کند. تا دو ساعت منتظر می‌مانیم و پرداخت خودکار تأیید می‌شود.", "Send exactly this amount: its last three digits tell us it is your order. We wait up to two hours and confirm the payment by ourselves."},
	"usdtAmount":    {"مقدار", "Amount"},
	"usdtAddress":   {"آدرس (فقط TRC20)", "Address (TRC20 only)"},
	"paidTitle":     {"پرداخت تأیید شد.", "Payment confirmed."},
	"renewed":       {"اشتراک تمدید شد.", "Your subscription is renewed."},
	"ready":         {"اشتراک شما آماده است؛ لینک را در برنامه وارد کنید.", "Your subscription is ready: add the link to your app."},
	"subLink":       {"لینک اشتراک", "Subscription link"},
	"mySub":         {"صفحهٔ اشتراک من", "My subscription page"},
	"walletDone":    {"کیف پول شارژ شد.", "The wallet is topped up."},
	"backPanel":     {"به پنل برگردید.", "Go back to the panel."},
	"newOrder":      {"سفارش تازه", "New order"},
	"keepPage":      {"این صفحه را نگه دارید؛ با آن وضعیت سفارش را می‌بینید.", "Keep this page: it shows how your order stands."},
	"closed":        {"فروشگاه فعلاً بسته است.", "The shop is closed for now."},
	"question":      {"سؤال دارید؟", "Any questions?"},
	"support":       {"پشتیبانی", "Support"},
	"summary":       {"خلاصهٔ سفارش", "Order summary"},
	"forSub":        {"برای", "For"},
	"stepPay":       {"پرداخت", "Payment"},
	"stepCheck":     {"تأیید", "Approval"},
	"stepDone":      {"انجام شد", "Done"},
	"copied":        {"کپی شد", "Copied"},
	"choosePhoto":   {"انتخاب عکس", "Choose a photo"},
	"noPhoto":       {"هنوز عکسی انتخاب نشده", "No photo chosen yet"},
	"otherLang":     {"EN", "فا"},
	"otherName":     {"English", "فارسی"},
	"unlimited":     {"نامحدود", "Unlimited"},
	"noTimeLimit":   {"بدون محدودیت زمانی", "No time limit"},
	"nDays":         {"%s روز", "%s days"},
	"what_topup":    {"شارژ کیف پول نماینده", "Reseller wallet top-up"},
	"what_renew":    {"تمدید با پلن %s", "Renewal with %s"},
	"what_renewFor": {" برای %s", " for %s"},
	"what_new":      {"خرید پلن %s", "%s plan"},
	// messages after a redirect
	"e_noSub":    {"این اشتراک پیدا نشد.", "This subscription was not found."},
	"e_orders":   {"سفارش‌های زیادی ثبت شد؛ کمی بعد دوباره امتحان کنید.", "Too many orders; try again a little later."},
	"e_receipts": {"رسیدهای زیادی فرستاده شد؛ کمی بعد دوباره امتحان کنید.", "Too many receipts; try again a little later."},
	"e_big":      {"فایل بزرگ‌تر از ۵ مگابایت است.", "The file is larger than 5 MB."},
	"e_type":     {"رسید باید عکس JPG، PNG یا WebP باشد.", "The receipt must be a JPG, PNG or WebP picture."},
	"e_receipt":  {"رسید ثبت نشد: ", "The receipt was not saved: "},
	"m_receipt":  {"رسید ثبت شد.", "Receipt received."},
	"e_tries":    {"تلاش‌های زیادی شد؛ کمی بعد دوباره امتحان کنید.", "Too many tries; try again a little later."},
	"e_gateway":  {"درگاه در دسترس نیست: ", "The payment gateway is not available: "},
	"e_notPaid":  {"پرداخت انجام نشد: ", "The payment did not go through: "},
}

// shop is one of the shop's sentences in the page's language.
func (l pageLang) shop(key string) string {
	if l.en {
		return shopText[key][1]
	}
	return shopText[key][0]
}

func (l pageLang) shopTexts() map[string]string {
	out := make(map[string]string, len(shopText))
	for k := range shopText {
		out[k] = l.shop(k)
	}
	return out
}

// money writes an amount: "150,000", or "۱۵۰٬۰۰۰" in Persian.
func (l pageLang) money(v int64) string {
	if l.en {
		return Money(v)
	}
	return faMoney(v)
}

// otherLangHref is this page's address in the other language, keeping its query (?renew=, ?plan=).
func (l pageLang) otherLangHref(r *http.Request) string {
	q := r.URL.Query()
	q.Del("e")
	q.Del("m")
	if l.en {
		q.Set("lang", "fa")
	} else {
		q.Set("lang", "en")
	}
	return "?" + q.Encode()
}

var methodText = map[string][2]methodView{
	store.PayCard: {
		{store.PayCard, "کارت‌به‌کارت", "واریز به کارت و ارسال رسید؛ بعد از تأیید فعال می‌شود."},
		{store.PayCard, "Card transfer", "Transfer to a card and send the receipt; it starts once approved."}},
	store.PayZarinpal: {
		{store.PayZarinpal, "پرداخت آنلاین (زرین‌پال)", "همهٔ کارت‌های بانکی؛ خودکار فعال می‌شود."},
		{store.PayZarinpal, "Pay online (ZarinPal)", "Any Iranian bank card; it starts by itself."}},
	store.PayUSDT: {
		{store.PayUSDT, "تتر (USDT روی ترون)", "انتقال از کیف پول یا صرافی؛ خودکار تأیید می‌شود."},
		{store.PayUSDT, "Tether (USDT on Tron)", "Send from a wallet or an exchange; it is confirmed by itself."}},
	store.PayWallet: {{store.PayWallet, "کیف پول نماینده", ""}, {store.PayWallet, "Reseller wallet", ""}},
	store.PayManual: {{store.PayManual, "ثبت دستی", ""}, {store.PayManual, "Recorded by hand", ""}},
}

func (l pageLang) method(m string) methodView {
	v := methodText[m]
	if l.en {
		return v[1]
	}
	return v[0]
}

var statusText = map[string][3]string{ // Persian, English, the chip's class
	store.OrderPending:   {"در انتظار پرداخت", "Waiting for payment", "warn"},
	store.OrderReview:    {"در انتظار تأیید رسید", "Receipt waiting for approval", "vio"},
	store.OrderPaid:      {"پرداخت‌شده", "Paid", "ok"},
	store.OrderRejected:  {"رسید تأیید نشد", "Receipt not approved", "bad"},
	store.OrderCancelled: {"لغو شد", "Cancelled", "bad"},
	store.OrderExpired:   {"منقضی شد", "Expired", "bad"},
}

func (l pageLang) orderStatus(status string) (text, class string) {
	v := statusText[status]
	if l.en {
		return v[1], v[2]
	}
	return v[0], v[2]
}

func (l pageLang) plan(p *store.Plan) planView {
	v := planView{ID: p.ID, Name: p.Name, Note: p.Note, Price: l.money(p.Price), Data: l.shop("unlimited"), Days: l.shop("noTimeLimit"),
		Start: p.StartOnFirst && p.Days > 0}
	if p.DataLimit > 0 {
		v.Data = l.num(billing.DataText(p.DataLimit, !l.en))
	}
	if p.Days > 0 {
		v.Days = fmt.Sprintf(l.shop("nDays"), l.num(strconv.Itoa(p.Days)))
	}
	if p.IPLimit > 0 {
		v.Devices = l.num(strconv.Itoa(p.IPLimit))
	}
	return v
}

// isolate keeps a name's own direction inside a sentence in the other script.
func isolate(s string) string { return "\u2068" + s + "\u2069" }
