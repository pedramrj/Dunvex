package regions

// zones are the time zones of the countries: what happens at night happens at
// their night when the owner chose no time zone. A country with several has
// that of its capital.
var zones = map[string]string{
	"IR": "Asia/Tehran",
	"CN": "Asia/Shanghai",
	"RU": "Europe/Moscow",
	"TM": "Asia/Ashgabat",
	"MM": "Asia/Yangon",
	"PK": "Asia/Karachi",
	"TR": "Europe/Istanbul",
	"AE": "Asia/Dubai",
	"SA": "Asia/Riyadh",
	"QA": "Asia/Qatar",
	"OM": "Asia/Muscat",
	"EG": "Africa/Cairo",
	"BY": "Europe/Minsk",
	"VN": "Asia/Ho_Chi_Minh",
	"UZ": "Asia/Tashkent",
	"KZ": "Asia/Almaty",
	"VE": "America/Caracas",
	"CU": "America/Havana",
	"ET": "Africa/Addis_Ababa",
}

// Zone is the time zone of a country ("": there is no profile for it).
func Zone(code string) string { return zones[Clean(code)] }
