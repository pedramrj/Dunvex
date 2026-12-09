package server

// Extra facts for the user's own page: dates in the Persian calendar with
// Persian digits, the last week of use, when the data runs out at that pace,
// and the devices this user is connected from right now (their city, network
// and server; the address is shortened). Only this user's own data is shown.

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

var faMonths = []string{"فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند"}

// jalali converts a Gregorian date to the Persian (Solar Hijri) calendar.
func jalali(t time.Time) (jy, jm, jd int) {
	gy, gm, gd := t.Year(), int(t.Month()), t.Day()
	gdm := []int{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}
	gy2 := gy
	if gm > 2 {
		gy2 = gy + 1
	}
	days := 355666 + 365*gy + (gy2+3)/4 - (gy2+99)/100 + (gy2+399)/400 + gd + gdm[gm-1]
	jy = -1595 + 33*(days/12053)
	days %= 12053
	jy += 4 * (days / 1461)
	days %= 1461
	if days > 365 {
		jy += (days - 1) / 365
		days = (days - 1) % 365
	}
	if days < 186 {
		jm, jd = 1+days/31, 1+days%31
	} else {
		jm, jd = 7+(days-186)/30, 1+(days-186)%30
	}
	return
}

// faDigits writes ASCII digits as Persian ones and the decimal point as the
// Persian decimal sign.
func faDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune('۰' + (r - '0'))
		case r == '.':
			b.WriteRune('٫')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// faDate is "۲۸ آذر ۱۴۰۵".
func faDate(t time.Time) string {
	y, m, d := jalali(t)
	return faDigits(fmt.Sprint(d)) + " " + faMonths[m-1] + " " + faDigits(fmt.Sprint(y))
}

// faBytes is "۲۶٫۴ گیگ": one decimal below 100, none above.
func faBytes(b int64) string {
	units := []string{"بایت", "کیلوبایت", "مگابایت", "گیگ", "ترابایت"}
	v := float64(b)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := fmt.Sprintf("%.1f", v)
	if v >= 100 || i == 0 {
		s = fmt.Sprintf("%.0f", v)
	}
	s = strings.TrimSuffix(s, ".0")
	return faDigits(s) + " " + units[i]
}

// dayBar is one day of the last week.
type dayBar struct {
	Label  string // weekday initial
	Height int    // percent of the busiest day
	Text   string // amount, for the title
}

// pageUsage is the last week of use and what it predicts.
type pageUsage struct {
	Week     []dayBar
	Avg      string // per day, empty when nothing was used
	RunsOut  string // "about 9 days", empty when it does not apply
	EndsSoon bool   // the data runs out before the time does
}

func (s *Server) pageUsage(u *store.User, now time.Time, l pageLang) pageUsage {
	var out pageUsage
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	pts, _ := s.St.UsageSeries(u.ID, start.Unix())
	days := make([]int64, 7)
	for _, p := range pts {
		i := int((p.Hour - start.Unix()) / 86400) // Hour is unix seconds
		if i >= 0 && i < 7 {
			days[i] += p.Up + p.Down
		}
	}
	var max, sum int64
	for _, d := range days {
		sum += d
		if d > max {
			max = d
		}
	}
	initials := l.weekdays() // Sunday first, as time.Weekday counts
	for i, d := range days {
		h := 0
		if max > 0 {
			h = int(math.Round(float64(d) * 100 / float64(max)))
		}
		if d > 0 && h < 4 {
			h = 4
		}
		out.Week = append(out.Week, dayBar{initials[start.AddDate(0, 0, i).Weekday()], h, l.bytes(d)})
	}
	if sum == 0 {
		return out
	}
	avg := sum / 7
	out.Avg = l.bytes(avg)
	if u.DataLimit > 0 && avg > 0 {
		left := u.DataLimit - u.Used()
		if left <= 0 {
			return out
		}
		d := int(math.Ceil(float64(left) / float64(avg)))
		out.RunsOut = l.num(d) + " " + l.t("days")
		if u.ExpireAt > 0 && now.Unix()+int64(d)*86400 < u.ExpireAt {
			out.EndsSoon = true
		}
	}
	return out
}

// pageDevice is one place this user is connected from, for their own page.
type pageDevice struct {
	City    string `json:"city"` // "Tehran"
	CC      string `json:"cc"`   // for the country's name, written by the page
	Org     string `json:"org"`
	ASN     uint32 `json:"asn"`
	Net     string `json:"net"`     // the network by its everyday name
	Servers string `json:"servers"` // "Frankfurt · Tehran relay"
	Addr    string `json:"addr"`    // shortened: 5.120.×.×
	Ago     string `json:"ago"`     // "۲ دقیقه پیش"
	Online  bool   `json:"online"`  // seen in the last 90 seconds
}

func faAgo(sec int64) string {
	switch {
	case sec < 60:
		return "همین حالا"
	case sec < 3600:
		return faDigits(fmt.Sprint(sec/60)) + " دقیقه پیش"
	default:
		return faDigits(fmt.Sprint(sec/3600)) + " ساعت پیش"
	}
}

func pageDevices(views []deviceView, now time.Time, l pageLang) []pageDevice {
	out := []pageDevice{}
	for _, d := range views {
		p := pageDevice{Addr: maskIP(d.IP), Ago: l.ago(now.Unix() - d.LastSeen), Servers: strings.Join(d.Servers, " · "), Online: d.Online}
		if d.Place != nil {
			p.City, p.CC = l.cityName(d.Place.City), d.Place.CC // "" on the Persian page when the city has no Persian name: the page names the country
		}
		if d.Net != nil {
			p.Org, p.ASN, p.Net = d.Net.Org, d.Net.ASN, operatorName(d.Net.ASN, d.Net.Org, l)
		}
		out = append(out, p)
	}
	return out // in the order of views (sortedViews), which the map's devices point into
}

// pageFacts adds the figures in the page's language and the extra sections.
func (s *Server) pageFacts(data map[string]any, u *store.User, now time.Time, l pageLang) {
	s.pageFigures(data, u, l)
	data["Usage"] = s.pageUsage(u, now, l)
	views := sortedViews(s.deviceViews(u))
	data["Devices"] = pageDevices(views, now, l)
	data["views"] = views
	data["DevLimitTx"] = ""
	if u.IPLimit > 0 {
		data["DevLimitTx"] = l.num(u.IPLimit)
	}
	n := len(s.Mgr.Devices(u.Name))
	data["DevCountTx"] = l.num(n)
	data["DevCountLabel"] = devCountLabel(n, u.IPLimit, l)
	// one cell per device the plan allows, lit for those connected (up to eight cells)
	data["DevCells"] = []bool{}
	if u.IPLimit > 0 && u.IPLimit <= 8 {
		cells := make([]bool, u.IPLimit)
		for i := range cells {
			cells[i] = i < n
		}
		data["DevCells"] = cells
	}
}

// devCountLabel is "۲ از ۳ دستگاه" / "2 of 3 devices", or the count alone without a limit.
func devCountLabel(n, limit int, l pageLang) string {
	if limit > 0 {
		return l.num(n) + " " + l.t("of") + " " + l.num(limit) + " " + l.t("devUnit")
	}
	if l.isEn() && n == 1 {
		return "1 device"
	}
	return l.num(n) + " " + l.t("devUnit")
}

// pageFigures are the plate's figures in the page's language.
func (s *Server) pageFigures(data map[string]any, u *store.User, l pageLang) {
	data["UsedTx"] = l.bytes(u.Used())
	data["LimitTx"] = l.t("unlimited")
	data["LeftTx"] = l.t("unlimited")
	data["LeftPct"] = 100
	if u.DataLimit > 0 {
		data["LimitTx"] = l.bytes(u.DataLimit)
		left := u.DataLimit - u.Used()
		if left < 0 {
			left = 0
		}
		data["LeftTx"] = l.bytes(left)
		data["LeftPct"] = int(math.Round(float64(left) * 100 / float64(u.DataLimit)))
	}
	data["ExpireTx"] = ""
	if u.ExpireAt > 0 {
		data["ExpireTx"] = l.date(time.Unix(u.ExpireAt, 0))
	}
	data["DaysTx"] = ""
	if d, ok := data["Days"].(string); ok {
		data["DaysTx"] = l.num(d)
	}
	data["LeftNum"], data["LeftUnit"] = splitFigure(data["LeftTx"].(string))
}

// splitFigure parts "۹٫۴ گیگ" into the number and its unit, so the unit can
// sit small beside it; a word ("نامحدود") stays whole.
func splitFigure(s string) (num, unit string) {
	i := strings.LastIndex(s, " ")
	if i < 0 || !strings.ContainsAny(s[:i], "0123456789۰۱۲۳۴۵۶۷۸۹") {
		return s, ""
	}
	return s[:i], s[i+1:]
}
