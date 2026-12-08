package server

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The shop is public, under the subscription path (…/sub/shop/), so the
// panel's path stays secret. Buyers pick a plan, a payment method, and land
// on their order's page, which shows what to pay and, once paid, the
// subscription link.

// ShopPath is the shop's prefix, e.g. "/sub/shop/".
func (s *Server) ShopPath() string { return s.SubPath() + "shop/" }

// ShopURL is the shop's full address (r may be nil).
func (s *Server) ShopURL(r *http.Request) string { return s.PublicBase(r) + s.ShopPath() }

// Bill is the billing service (made on first use when nobody set one).
func (s *Server) bill() *billing.Service {
	s.billOnce.Do(func() {
		if s.Bill == nil {
			s.Bill = &billing.Service{St: s.St, NewUser: s.newUser, ReceiptDir: s.ReceiptDir(),
				Apply: func() {
					if s.Mgr != nil {
						s.Mgr.RequestApply()
					}
				}}
		}
	})
	return s.Bill
}

// ReceiptDir holds the receipts buyers upload.
func (s *Server) ReceiptDir() string { return filepath.Join(s.Home, "receipts") }

// allow is a small per-key rate limit: at most n events per window.
func (s *Server) allow(key string, n int, window time.Duration) bool {
	s.limMu.Lock()
	defer s.limMu.Unlock()
	if s.hits == nil {
		s.hits = map[string][]time.Time{}
	}
	cut := time.Now().Add(-window)
	var keep []time.Time
	for _, t := range s.hits[key] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= n {
		s.hits[key] = keep
		return false
	}
	s.hits[key] = append(keep, time.Now())
	return true
}

type planView struct {
	ID                            int64
	Name, Note, Price, Data, Days string
	Devices                       string
	Start                         bool
}

type methodView struct{ ID, Name, Note string }

type orderView struct {
	Code, Token, Kind, What, Amount, MethodName string
	Status, StatusText, StatusClass, Note       string
	Cards                                       []billing.Card
	CryptoAmount, Address                       string
	CryptoTitle, AddressLabel                   string       // the coin and its network
	PayLink                                     template.URL // a TON wallet's link that fills the transfer in
	AddressQR, SubQR                            template.HTML
	SubURL                                      string
	ShowCards, ShowZarinpal, ShowUSDT, TG       bool
}

type shopPage struct {
	L, Dir                                          string // the page's language
	Langs                                           []langLink
	T                                               map[string]string
	lang                                            pageLang
	Lead, Heading, CardLead                         string // sentences with names and amounts in them
	Title, Currency, Support, FontBase, Brand, Base string
	Cur                                             string    // the currency the page sells in
	Curs                                            []curLink // the switch between currencies, when there are several
	Version                                         string    // the running build, at the foot of the page
	Accent                                          template.CSS
	Mode                                            string // plans | buy | order | closed
	Renew, RenewToken                               string
	Plans                                           []planView
	Plan                                            planView
	Methods                                         []methodView
	Order                                           *orderView
	Err, Msg                                        string
	Poll                                            bool
}

// Money writes 150000 as "150,000".
func Money(v int64) string {
	s := strconv.FormatInt(v, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// faMoney writes 150000 as "۱۵۰٬۰۰۰" for the Persian shop pages.
func faMoney(v int64) string { return faDigits(strings.ReplaceAll(Money(v), ",", "٬")) }

func (s *Server) shopBase(set billing.Settings, l pageLang) shopPage {
	title := set.Title
	if title == "" {
		title = s.St.GetSetting("sub_title", "Dunvex")
	}
	return shopPage{L: l.code(), Dir: l.dir(), T: l.shopTexts(), lang: l, Title: title, Currency: set.Currency, Support: set.Support, FontBase: s.SubPath() + "_font/",
		Brand: s.SubPath() + "_brand/", Base: s.ShopPath(), Accent: template.CSS(accentOr(s.St.GetSetting("sub_accent", ""))),
		Version: util.VersionLabel(s.Version)}
}

func (s *Server) renderShop(w http.ResponseWriter, code int, p shopPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := shopTmpl.Execute(w, p); err != nil {
		fmt.Fprint(w, err.Error())
	}
}

// serveShop answers everything under the shop's path.
func (s *Server) serveShop(w http.ResponseWriter, r *http.Request, rest string) {
	set := billing.LoadSettings(s.St)
	l := s.pageLangFor(w, r)
	page := s.shopBase(set, l)
	page.Langs = l.langLinks(r)
	page.Cur = strings.ToUpper(strings.TrimSpace(r.FormValue("cur")))
	if !slices.Contains(set.Currencies, page.Cur) {
		page.Cur = set.CurrencyCode
	}
	page.Currency = billing.Label(set.Cur(page.Cur), l.code())
	if len(set.Currencies) > 1 {
		page.Curs = curLinks(r, set, page.Cur, l)
	}
	switch {
	case rest == "" || rest == "buy" || rest == "order":
		if !set.Shop {
			page.Mode = "closed"
			s.renderShop(w, http.StatusNotFound, page)
			return
		}
		switch rest {
		case "":
			s.shopPlans(w, r, set, page)
		case "buy":
			s.shopBuy(w, r, set, page)
		default:
			s.shopOrder(w, r, set, page)
		}
	case strings.HasPrefix(rest, "o/"):
		token, action, _ := strings.Cut(strings.TrimPrefix(rest, "o/"), "/")
		o, err := s.St.OrderByToken(token)
		if err != nil {
			decoy(w)
			return
		}
		switch action {
		case "":
			s.orderPage(w, r, set, page, o)
		case "status":
			writeJSON(w, 200, map[string]string{"status": o.Status})
		case "receipt":
			s.shopReceipt(w, r, o)
		case "pay":
			s.shopZarinpal(w, r, o)
		case "zp":
			s.shopZarinpalBack(w, r, o)
		default:
			decoy(w)
		}
	default:
		decoy(w)
	}
}

// renewTarget is the user a ?renew= token names (nil when none or unknown).
func (s *Server) renewTarget(r *http.Request) *store.User {
	t := r.FormValue("renew")
	if t == "" {
		return nil
	}
	u, err := s.St.UserByToken(t)
	if err != nil {
		return nil
	}
	return u
}

func (s *Server) shopPlans(w http.ResponseWriter, r *http.Request, set billing.Settings, page shopPage) {
	page.Mode = "plans"
	l := page.lang
	page.Heading, page.Lead = page.Title, l.shop("lead")
	if u := s.renewTarget(r); u != nil {
		page.Renew, page.RenewToken = u.Name, u.SubToken
		page.Heading, page.Lead = l.shop("renewTitle"), fmt.Sprintf(l.shop("renewLead"), isolate(u.Name))
	} else if r.FormValue("renew") != "" {
		page.Err = l.shop("e_noSub")
	}
	plans, _ := s.St.Plans(true)
	for _, p := range plans {
		price, ok := set.Price(p, page.Cur)
		if !ok {
			continue
		}
		page.Plans = append(page.Plans, l.plan(p, price, set.Cur(page.Cur)))
	}
	s.renderShop(w, 200, page)
}

func (s *Server) shopBuy(w http.ResponseWriter, r *http.Request, set billing.Settings, page shopPage) {
	id, _ := strconv.ParseInt(r.FormValue("plan"), 10, 64)
	p, err := s.St.PlanByID(id)
	if err != nil || !p.Enabled {
		http.Redirect(w, r, s.ShopPath(), http.StatusSeeOther)
		return
	}
	l := page.lang
	price, ok := set.Price(p, page.Cur)
	if !ok {
		http.Redirect(w, r, s.ShopPath(), http.StatusSeeOther)
		return
	}
	page.Mode, page.Plan = "buy", l.plan(p, price, set.Cur(page.Cur))
	page.Heading = fmt.Sprintf(l.shop("buyPlan"), p.Name)
	if u := s.renewTarget(r); u != nil {
		page.Renew, page.RenewToken = u.Name, u.SubToken
		page.Heading = fmt.Sprintf(l.shop("renewPlan"), p.Name)
	}
	for _, m := range set.MethodsFor(page.Cur) {
		page.Methods = append(page.Methods, l.method(m))
	}
	if e := r.FormValue("e"); e != "" {
		page.Err = e
	}
	s.renderShop(w, 200, page)
}

func (s *Server) shopOrder(w http.ResponseWriter, r *http.Request, set billing.Settings, page shopPage) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, s.ShopPath(), http.StatusSeeOther)
		return
	}
	back := func(msg string) {
		q := url.Values{"plan": {r.FormValue("plan")}, "e": {msg}, "cur": {page.Cur}}
		if t := r.FormValue("renew"); t != "" {
			q.Set("renew", t)
		}
		http.Redirect(w, r, s.ShopPath()+"buy?"+q.Encode(), http.StatusSeeOther)
	}
	if !s.allow("order:"+clientIP(r), 12, time.Hour) {
		back(page.lang.shop("e_orders"))
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("plan"), 10, 64)
	req := billing.Request{Kind: store.OrderNew, PlanID: id, Method: r.FormValue("method"), Contact: r.FormValue("contact"), Currency: page.Cur}
	if t := r.FormValue("renew"); t != "" {
		u := s.renewTarget(r)
		if u == nil {
			back(page.lang.shop("e_noSub"))
			return
		}
		req.Kind, req.UserID = store.OrderRenew, u.ID
	}
	o, err := s.bill().Create(req)
	if err != nil {
		back(err.Error())
		return
	}
	http.Redirect(w, r, s.ShopPath()+"o/"+o.Token, http.StatusSeeOther)
}

func (s *Server) orderPage(w http.ResponseWriter, r *http.Request, set billing.Settings, page shopPage, o *store.Order) {
	page.Mode = "order"
	l := page.lang
	text, class := l.orderStatus(o.Status)
	oc := set.Cur(o.Currency)
	page.Cur, page.Curs, page.Currency = oc.Code, nil, billing.Label(oc, l.code())
	v := &orderView{Code: o.Code, Token: o.Token, Kind: o.Kind, Amount: l.amount(o.Amount, oc), MethodName: l.method(o.Method).Name,
		Status: o.Status, StatusText: text, StatusClass: class, TG: o.TGChat != 0}
	switch o.Kind {
	case store.OrderTopUp:
		v.What = l.shop("what_topup")
	case store.OrderRenew:
		v.What = fmt.Sprintf(l.shop("what_renew"), o.PlanName)
		if u, err := s.St.UserByID(o.UserID); err == nil {
			v.What += fmt.Sprintf(l.shop("what_renewFor"), isolate(u.Name))
		}
	default:
		v.What = fmt.Sprintf(l.shop("what_new"), o.PlanName)
	}
	page.CardLead = fmt.Sprintf(l.shop("cardLead"), v.Amount, page.Currency)
	if o.Status == store.OrderRejected {
		v.Note = strings.TrimSpace(strings.Split(o.Note, " (")[0])
	}
	open := o.Status == store.OrderPending || o.Status == store.OrderRejected
	switch o.Method {
	case store.PayCard:
		v.ShowCards, v.Cards = open, set.CardsFor(oc.Code)
	case store.PayZarinpal:
		v.ShowZarinpal = o.Status == store.OrderPending
	case store.PayUSDT:
		v.ShowUSDT = o.Status == store.OrderPending
		v.CryptoAmount, v.Address, v.AddressQR = o.CryptoAmount, set.USDTAddress, template.HTML(QRSVG(set.USDTAddress))
		v.CryptoTitle, v.AddressLabel = l.shop("usdtTitle"), l.shop("usdtAddress")
	case store.PayTON, store.PayUSDTTON:
		v.ShowUSDT = o.Status == store.OrderPending
		link := billing.TONPayLink(set.TONAddress, o.Method, o.CryptoAmount, o.Code)
		v.CryptoAmount, v.Address, v.AddressQR, v.PayLink = o.CryptoAmount, set.TONAddress, template.HTML(QRSVG(link)), template.URL(link)
		v.CryptoTitle, v.AddressLabel = l.shop("tonTitle"), l.shop("tonAddress")
		if o.Method == store.PayUSDTTON {
			v.CryptoTitle = l.shop("usdtTonTitle")
		}
	}
	if o.Status == store.OrderPaid && o.Kind != store.OrderTopUp {
		if u, err := s.St.UserByID(o.UserID); err == nil {
			v.SubURL = s.SubURL(r, u)
			v.SubQR = template.HTML(QRSVG(v.SubURL))
		}
	}
	page.Order = v
	page.Poll = o.Status == store.OrderReview || (o.Status == store.OrderPending && billing.Crypto(o.Method))
	page.Err, page.Msg = r.FormValue("e"), r.FormValue("m")
	s.renderShop(w, 200, page)
}

func (s *Server) shopReceipt(w http.ResponseWriter, r *http.Request, o *store.Order) {
	l := s.pageLangFor(w, r)
	back := func(key, msg string) {
		http.Redirect(w, r, s.ShopPath()+"o/"+o.Token+"?"+url.Values{key: {msg}}.Encode(), http.StatusSeeOther)
	}
	if r.Method != http.MethodPost {
		back("e", "")
		return
	}
	if !s.allow("receipt:"+clientIP(r), 20, time.Hour) {
		back("e", l.shop("e_receipts"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	if err := r.ParseMultipartForm(6 << 20); err != nil {
		back("e", l.shop("e_big"))
		return
	}
	name := ""
	if f, _, err := r.FormFile("receipt"); err == nil {
		defer f.Close()
		name, err = s.saveReceipt(o, f, l)
		if err != nil {
			back("e", err.Error())
			return
		}
	}
	if err := s.bill().SubmitReceipt(o, name, r.FormValue("note")); err != nil {
		if name != "" {
			os.Remove(filepath.Join(s.ReceiptDir(), name))
		}
		back("e", l.shop("e_receipt")+err.Error())
		return
	}
	back("m", l.shop("m_receipt"))
}

// saveReceipt keeps an uploaded image (checked by its content) and returns its name.
func (s *Server) saveReceipt(o *store.Order, f io.Reader, l pageLang) (string, error) {
	data, err := io.ReadAll(io.LimitReader(f, 5<<20+1))
	if err != nil {
		return "", err
	}
	name, err := s.bill().SaveReceipt(o, data)
	switch err {
	case billing.ErrReceiptTooBig:
		return "", errors.New(l.shop("e_big"))
	case billing.ErrReceiptType:
		return "", errors.New(l.shop("e_type"))
	}
	return name, err
}

func (s *Server) shopZarinpal(w http.ResponseWriter, r *http.Request, o *store.Order) {
	page := s.ShopPath() + "o/" + o.Token
	l := s.pageLangFor(w, r)
	if !s.allow("pay:"+clientIP(r), 30, time.Hour) {
		http.Redirect(w, r, page+"?e="+url.QueryEscape(l.shop("e_tries")), http.StatusSeeOther)
		return
	}
	to, err := s.bill().ZarinpalStart(o, s.ShopURL(r)+"o/"+o.Token+"/zp")
	if err != nil {
		http.Redirect(w, r, page+"?e="+url.QueryEscape(l.shop("e_gateway")+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) shopZarinpalBack(w http.ResponseWriter, r *http.Request, o *store.Order) {
	page := s.ShopPath() + "o/" + o.Token
	l := s.pageLangFor(w, r)
	if err := s.bill().ZarinpalReturn(o, r.FormValue("Authority"), r.FormValue("Status")); err != nil {
		http.Redirect(w, r, page+"?e="+url.QueryEscape(l.shop("e_notPaid")+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, page, http.StatusSeeOther)
}

var shopTmpl = template.Must(template.New("shop").Funcs(template.FuncMap{
	"safeURL": func(s string) template.URL { return template.URL(s) },
	"arabic":  i18n.ArabicScript,
	// 16-digit card numbers read in fours; IBANs and the rest stay as given
	"group": func(s string) string {
		if len(s) != 16 || strings.Trim(s, "0123456789") != "" {
			return s
		}
		return s[:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:]
	},
}).Parse(shopHTML))

//go:embed shop.html
var shopHTML string
