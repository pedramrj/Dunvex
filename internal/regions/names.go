package regions

import "github.com/pedramrj/dunvex/internal/i18n"

// Country names in the languages of internal/i18n besides Persian and
// English, which every profile carries itself (NameFa, Name). From CLDR, in
// the short form a sentence reads best with. TestNames checks that every
// profile has one in every language.
var names = map[string]map[string]string{
	"IR": {"zh": "伊朗", "ru": "Иран", "ar": "إيران", "tr": "İran", "ur": "ایران", "my": "အီရန်", "tk": "Eýran"},
	"CN": {"zh": "中国", "ru": "Китай", "ar": "الصين", "tr": "Çin", "ur": "چین", "my": "တရုတ်", "tk": "Hytaý"},
	"RU": {"zh": "俄罗斯", "ru": "Россия", "ar": "روسيا", "tr": "Rusya", "ur": "روس", "my": "ရုရှား", "tk": "Russiýa"},
	"TM": {"zh": "土库曼斯坦", "ru": "Туркменистан", "ar": "تركمانستان", "tr": "Türkmenistan", "ur": "ترکمانستان", "my": "တာ့ခ်မင်နစ္စတန်", "tk": "Türkmenistan"},
	"MM": {"zh": "缅甸", "ru": "Мьянма", "ar": "ميانمار", "tr": "Myanmar", "ur": "میانمار", "my": "မြန်မာ", "tk": "Mýanma"},
	"PK": {"zh": "巴基斯坦", "ru": "Пакистан", "ar": "باكستان", "tr": "Pakistan", "ur": "پاکستان", "my": "ပါကစ္စတန်", "tk": "Pakistan"},
	"TR": {"zh": "土耳其", "ru": "Турция", "ar": "تركيا", "tr": "Türkiye", "ur": "ترکیہ", "my": "တူရကီ", "tk": "Türkiýe"},
	"AE": {"zh": "阿联酋", "ru": "ОАЭ", "ar": "الإمارات", "tr": "Birleşik Arap Emirlikleri", "ur": "متحدہ عرب امارات", "my": "ယူအေအီး", "tk": "Birleşen Arap Emirlikleri"},
	"SA": {"zh": "沙特阿拉伯", "ru": "Саудовская Аравия", "ar": "السعودية", "tr": "Suudi Arabistan", "ur": "سعودی عرب", "my": "ဆော်ဒီအာရေးဘီးယား", "tk": "Saud Arabystany"},
	"QA": {"zh": "卡塔尔", "ru": "Катар", "ar": "قطر", "tr": "Katar", "ur": "قطر", "my": "ကာတာ", "tk": "Katar"},
	"OM": {"zh": "阿曼", "ru": "Оман", "ar": "عُمان", "tr": "Umman", "ur": "عمان", "my": "အိုမန်", "tk": "Oman"},
	"EG": {"zh": "埃及", "ru": "Египет", "ar": "مصر", "tr": "Mısır", "ur": "مصر", "my": "အီဂျစ်", "tk": "Müsür"},
	"BY": {"zh": "白俄罗斯", "ru": "Беларусь", "ar": "بيلاروس", "tr": "Belarus", "ur": "بیلاروس", "my": "ဘီလာရုစ်", "tk": "Belarus"},
	"VN": {"zh": "越南", "ru": "Вьетнам", "ar": "فيتنام", "tr": "Vietnam", "ur": "ویتنام", "my": "ဗီယက်နမ်", "tk": "Wýetnam"},
	"UZ": {"zh": "乌兹别克斯坦", "ru": "Узбекистан", "ar": "أوزبكستان", "tr": "Özbekistan", "ur": "ازبکستان", "my": "ဥဇဘက်ကစ္စတန်", "tk": "Özbegistan"},
	"KZ": {"zh": "哈萨克斯坦", "ru": "Казахстан", "ar": "كازاخستان", "tr": "Kazakistan", "ur": "قزاخستان", "my": "ကာဇက်စတန်", "tk": "Gazagystan"},
	"VE": {"zh": "委内瑞拉", "ru": "Венесуэла", "ar": "فنزويلا", "tr": "Venezuela", "ur": "وینزوئیلا", "my": "ဗင်နီဇွဲလား", "tk": "Wenesuela"},
	"CU": {"zh": "古巴", "ru": "Куба", "ar": "كوبا", "tr": "Küba", "ur": "کیوبا", "my": "ကျူးဘား", "tk": "Kuba"},
	"ET": {"zh": "埃塞俄比亚", "ru": "Эфиопия", "ar": "إثيوبيا", "tr": "Etiyopya", "ur": "ایتھوپیا", "my": "အီသီယိုးပီးယား", "tk": "Efiopiýa"},
}

// NameIn is p's name in the language with the given code (internal/i18n),
// English for a language the table does not have.
func (p *Profile) NameIn(lang string) string {
	switch lang {
	case "fa":
		return p.NameFa
	case "en", "":
		return p.Name
	}
	if n := names[p.Code][lang]; n != "" {
		return n
	}
	return p.Name
}

// Names is p's name in every language of internal/i18n, by language code:
// how the panel and the Dunvex app name the country.
func (p *Profile) Names() map[string]string {
	out := make(map[string]string, len(i18n.All))
	for _, l := range i18n.All {
		out[l.Code] = p.NameIn(l.Code)
	}
	return out
}
