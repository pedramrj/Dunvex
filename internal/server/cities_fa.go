package server

import "strings"

// The offline city data (DB-IP City Lite) names places in English, often with
// the transliteration's marks ("Tehrān", "Eşfahān"). The Persian page names
// the cities its visitors and servers are likely to be in by their Persian
// names; any other city is left out and the page names its country instead.

// foldCity is a city name without marks, in lower case, words split by spaces.
func foldCity(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case strings.ContainsRune("āáàâäãåą", r):
			b.WriteByte('a')
		case strings.ContainsRune("ēéèêëę", r):
			b.WriteByte('e')
		case strings.ContainsRune("īíìîïı", r):
			b.WriteByte('i')
		case strings.ContainsRune("ōóòôöõø", r):
			b.WriteByte('o')
		case strings.ContainsRune("ūúùûü", r):
			b.WriteByte('u')
		case strings.ContainsRune("çčć", r):
			b.WriteByte('c')
		case strings.ContainsRune("şșšśṣ", r):
			b.WriteByte('s')
		case strings.ContainsRune("ţțṭ", r):
			b.WriteByte('t')
		case strings.ContainsRune("žźżẕ", r):
			b.WriteByte('z')
		case strings.ContainsRune("ḩḥẖ", r):
			b.WriteByte('h')
		case strings.ContainsRune("ḵḱ", r):
			b.WriteByte('k')
		case r == 'ñ':
			b.WriteByte('n')
		case r == 'ğ':
			b.WriteByte('g')
		case r == 'ł':
			b.WriteByte('l')
		case r == 'ý':
			b.WriteByte('y')
		case r == 'ḍ':
			b.WriteByte('d')
		case r == 'ß':
			b.WriteString("ss")
		case strings.ContainsRune("'‘’ʼʿʾ`", r):
		case r == '-' || r == '_' || r == '.':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// cityName is a city as the page names it: in English as the data has it,
// in Persian when known, else "" (the page then names the country).
func (l pageLang) cityName(city string) string {
	if !l.fa() || city == "" {
		return city
	}
	return citiesFa[foldCity(city)]
}

var citiesFa = map[string]string{
	// Iran
	"tehran": "تهران", "mashhad": "مشهد", "isfahan": "اصفهان", "esfahan": "اصفهان", "karaj": "کرج", "shiraz": "شیراز",
	"tabriz": "تبریز", "qom": "قم", "ahvaz": "اهواز", "ahwaz": "اهواز", "kermanshah": "کرمانشاه", "urmia": "ارومیه",
	"orumiyeh": "ارومیه", "urmiyeh": "ارومیه", "rasht": "رشت", "zahedan": "زاهدان", "hamadan": "همدان", "kerman": "کرمان",
	"yazd": "یزد", "ardabil": "اردبیل", "bandar abbas": "بندرعباس", "arak": "اراک", "eslamshahr": "اسلامشهر",
	"zanjan": "زنجان", "sanandaj": "سنندج", "qazvin": "قزوین", "khorramabad": "خرم‌آباد", "gorgan": "گرگان", "sari": "ساری",
	"shahriar": "شهریار", "shahriyar": "شهریار", "qods": "قدس", "kashan": "کاشان", "malard": "ملارد", "dezful": "دزفول",
	"neyshabur": "نیشابور", "nishapur": "نیشابور", "babol": "بابل", "khomeyni shahr": "خمینی‌شهر", "sabzevar": "سبزوار",
	"amol": "آمل", "pakdasht": "پاکدشت", "najafabad": "نجف‌آباد", "borujerd": "بروجرد", "abadan": "آبادان",
	"bojnurd": "بجنورد", "bojnord": "بجنورد", "varamin": "ورامین", "ilam": "ایلام", "bushehr": "بوشهر", "birjand": "بیرجند",
	"saveh": "ساوه", "shahr e kord": "شهرکرد", "shahrekord": "شهرکرد", "semnan": "سمنان", "yasuj": "یاسوج",
	"qarchak": "قرچک", "bandar e anzali": "بندرانزلی", "bandar anzali": "بندرانزلی", "maragheh": "مراغه",
	"marvdasht": "مرودشت", "khoy": "خوی", "mahabad": "مهاباد", "saqqez": "سقز", "miandoab": "میاندوآب", "kish": "کیش",
	"chabahar": "چابهار", "bam": "بم", "sirjan": "سیرجان", "rafsanjan": "رفسنجان", "jiroft": "جیرفت", "zabol": "زابل",
	"torbat e heydarieh": "تربت حیدریه", "torbat e heydariyeh": "تربت حیدریه", "quchan": "قوچان", "shahrud": "شاهرود",
	"shahroud": "شاهرود", "damghan": "دامغان", "gonbad e kavus": "گنبد کاووس", "qaem shahr": "قائم‌شهر",
	"qaemshahr": "قائم‌شهر", "behshahr": "بهشهر", "lahijan": "لاهیجان", "langarud": "لنگرود", "astara": "آستارا",
	"ramsar": "رامسر", "tonekabon": "تنکابن", "chalus": "چالوس", "nowshahr": "نوشهر", "damavand": "دماوند", "rey": "ری",
	"pardis": "پردیس", "hashtgerd": "هشتگرد", "nazarabad": "نظرآباد", "fardis": "فردیس", "andimeshk": "اندیمشک",
	"shushtar": "شوشتر", "bandar e mahshahr": "ماهشهر", "mahshahr": "ماهشهر", "behbahan": "بهبهان", "izeh": "ایذه",
	"masjed soleyman": "مسجدسلیمان", "khorramshahr": "خرمشهر", "bandar lengeh": "بندرلنگه", "bandar e lengeh": "بندرلنگه",
	"qeshm": "قشم", "kazerun": "کازرون", "jahrom": "جهرم", "fasa": "فسا", "lar": "لار", "darab": "داراب", "marand": "مرند",
	"ahar": "اهر", "bonab": "بناب", "salmas": "سلماس", "piranshahr": "پیرانشهر", "bukan": "بوکان", "naqadeh": "نقده",
	"miyaneh": "میانه", "mianeh": "میانه", "khalkhal": "خلخال", "parsabad": "پارس‌آباد", "meshgin shahr": "مشکین‌شهر",
	"meshkin shahr": "مشکین‌شهر", "abhar": "ابهر", "takestan": "تاکستان", "malayer": "ملایر", "nahavand": "نهاوند",
	"tuyserkan": "تویسرکان", "aligudarz": "الیگودرز", "dorud": "دورود", "kuhdasht": "کوهدشت",
	"eslamabad e gharb": "اسلام‌آباد غرب", "kangavar": "کنگاور", "javanrud": "جوانرود", "paveh": "پاوه",
	"marivan": "مریوان", "baneh": "بانه", "qorveh": "قروه", "bijar": "بیجار", "golpayegan": "گلپایگان", "khomeyn": "خمین",
	"khomein": "خمین", "mahallat": "محلات", "tafresh": "تفرش", "delijan": "دلیجان", "natanz": "نطنز", "ardakan": "اردکان",
	"meybod": "میبد", "mehriz": "مهریز", "bafq": "بافق", "tabas": "طبس", "ferdows": "فردوس", "gonabad": "گناباد",
	"kashmar": "کاشمر", "torbat e jam": "تربت جام", "sarakhs": "سرخس", "chenaran": "چناران", "shirvan": "شیروان",
	"esfarayen": "اسفراین", "iranshahr": "ایرانشهر", "khash": "خاش", "saravan": "سراوان", "minab": "میناب",
	"shahin shahr": "شاهین‌شهر", "baharestan": "بهارستان", "golestan": "گلستان", "nasimshahr": "نسیم‌شهر",
	// where servers and relays usually are
	"frankfurt": "فرانکفورت", "frankfurt am main": "فرانکفورت", "helsinki": "هلسینکی", "falkenstein": "فالکن‌اشتاین",
	"nuremberg": "نورنبرگ", "nurnberg": "نورنبرگ", "nuernberg": "نورنبرگ", "amsterdam": "آمستردام", "london": "لندن",
	"paris": "پاریس", "istanbul": "استانبول", "dubai": "دبی", "ashburn": "اشبرن", "new york": "نیویورک",
	"los angeles": "لس‌آنجلس", "singapore": "سنگاپور", "tokyo": "توکیو", "moscow": "مسکو", "stockholm": "استکهلم",
	"warsaw": "ورشو", "vienna": "وین", "zurich": "زوریخ", "milan": "میلان", "madrid": "مادرید", "toronto": "تورنتو",
	"berlin": "برلین", "munich": "مونیخ", "hamburg": "هامبورگ", "dusseldorf": "دوسلدورف", "tbilisi": "تفلیس",
	"yerevan": "ایروان", "baku": "باکو", "ankara": "آنکارا", "izmir": "ازمیر", "antalya": "آنتالیا", "bursa": "بورسا",
	"doha": "دوحه", "muscat": "مسقط", "kuwait city": "کویت", "riyadh": "ریاض", "jeddah": "جده", "abu dhabi": "ابوظبی",
	"manama": "منامه", "baghdad": "بغداد", "erbil": "اربیل", "sulaymaniyah": "سلیمانیه", "najaf": "نجف",
	"karbala": "کربلا", "basra": "بصره", "kabul": "کابل", "herat": "هرات", "mazar i sharif": "مزارشریف",
	"dushanbe": "دوشنبه", "tashkent": "تاشکند", "almaty": "آلماتی", "bishkek": "بیشکک", "ashgabat": "عشق‌آباد",
	"sydney": "سیدنی", "chicago": "شیکاگو", "dallas": "دالاس", "miami": "میامی", "seattle": "سیاتل",
	"san francisco": "سان‌فرانسیسکو", "san jose": "سن‌خوزه", "atlanta": "آتلانتا", "montreal": "مونترال",
	"vancouver": "ونکوور", "brussels": "بروکسل", "copenhagen": "کپنهاگ", "oslo": "اسلو", "prague": "پراگ",
	"budapest": "بوداپست", "bucharest": "بخارست", "sofia": "صوفیه", "athens": "آتن", "rome": "رم", "lisbon": "لیسبون",
	"dublin": "دوبلین", "manchester": "منچستر", "gravelines": "گراولین", "roubaix": "روبه", "strasbourg": "استراسبورگ",
	"kyiv": "کی‌یف", "kiev": "کی‌یف", "saint petersburg": "سن‌پترزبورگ", "riga": "ریگا", "tallinn": "تالین",
	"vilnius": "ویلنیوس", "belgrade": "بلگراد", "hong kong": "هنگ‌کنگ", "seoul": "سئول", "mumbai": "بمبئی",
	"new delhi": "دهلی نو", "delhi": "دهلی", "bangalore": "بنگلور", "jakarta": "جاکارتا", "kuala lumpur": "کوالالامپور",
	"bangkok": "بانکوک", "sao paulo": "سائوپائولو", "johannesburg": "ژوهانسبورگ", "cairo": "قاهره", "nairobi": "نایروبی",
	"limassol": "لیماسول", "nicosia": "نیکوزیا", "chisinau": "کیشیناو", "frankfurt on the main": "فرانکفورت",
}
