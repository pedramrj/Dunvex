package migrate

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Other panels let a user be named anything; a Dunvex name is Latin letters,
// digits and - _ . (it travels in the cores' configs and in the bot). Latin
// writes such a name in those: بهرام کاوه becomes Bahram_Kaveh. The name as it
// was stays in the user's note.

// maxName is the longest name an imported user gets.
const maxName = 48

// Latin is name in the letters a Dunvex user name may have, at most maxName
// of them. A name that is one already stays as it is; "" = nothing in it can
// be written so (only emoji, or a script it does not know).
func Latin(name string) string {
	plain := true
	for i := 0; i < len(name) && plain; i++ {
		plain = nameByte(name[i])
	}
	if plain && len(name) <= maxName {
		return name
	}
	var out strings.Builder
	gap, last := false, byte('_') // a gap between two words is one _, none beside - _ .
	write := func(s string) {
		if s == "" {
			return
		}
		if gap && !strings.ContainsRune("-_.", rune(last)) && !strings.ContainsRune("-_.", rune(s[0])) {
			out.WriteByte('_')
		}
		gap = false
		out.WriteString(s)
		last = s[len(s)-1]
	}
	var word []rune // a run of Persian or Arabic letters
	flush := func() {
		if len(word) > 0 {
			write(title(persianWord(word)))
			word = word[:0]
		}
	}
	inWord := false // inside a word of a script written letter by letter
	for _, r := range name {
		if l, ok := arabic(r); ok {
			if l != 0 {
				word = append(word, l)
			}
			continue
		}
		if len(word) > 0 && joins(r) {
			word = append(word, zwnj)
			continue
		}
		flush()
		letter := inWord
		inWord = false
		switch {
		case r < utf8.RuneSelf && nameByte(byte(r)):
			write(string(r))
		case '۰' <= r && r <= '۹':
			write(string('0' + r - '۰'))
		case '٠' <= r && r <= '٩':
			write(string('0' + r - '٠'))
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r):
			inWord = letter // accents and marks of direction are no letters
		default:
			s, ok := letters()[unicode.ToLower(r)]
			if !ok {
				gap = true
				break
			}
			if unicode.IsUpper(r) {
				s = title(s)
			}
			inWord = true
			write(s)
		}
	}
	flush()
	return cutName(out.String())
}

func nameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '.'
}

func title(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// cutName keeps a name within maxName, whole words where it can.
func cutName(s string) string {
	if len(s) > maxName {
		cut := s[:maxName]
		if !strings.ContainsRune("-_.", rune(s[maxName])) {
			if i := strings.LastIndexByte(cut, '_'); i > maxName/2 {
				cut = cut[:i]
			}
		}
		s = cut
	}
	return strings.Trim(s, "-_.")
}

// ---------------------------------------------------------------- Persian and Arabic

const zwnj = '‌' // parts of one word: حسن‌زاده

func joins(r rune) bool { return r == zwnj || r == '‍' }

// arabic is a letter of the Arabic script as the names below are written
// (0 = a mark that is not read), and whether r is of the script at all.
func arabic(r rune) (rune, bool) {
	switch r {
	case 'ي', 'ى', 'ې', 'ێ', 'ے', 'ی':
		return 'ی', true
	case 'ك', 'ک', 'ڪ':
		return 'ک', true
	case 'ة', 'ۀ', 'ہ', 'ھ', 'ە', 'ۃ', 'ه':
		return 'ه', true
	case 'آ', 'أ', 'إ', 'ٱ', 'ا':
		return 'ا', true
	case 'ؤ', 'ۆ', 'ۇ', 'و':
		return 'و', true
	case 'ڤ':
		return 'و', true
	case 'ڕ', 'ڑ':
		return 'ر', true
	case 'ڵ':
		return 'ل', true
	case 'ٹ':
		return 'ت', true
	case 'ڈ':
		return 'د', true
	case 'ں':
		return 'ن', true
	case 'ء', 'ـ', 'ٰ': // hamza alone, the stretch of a word, a small alef
		return 0, true
	}
	if r >= 'ً' && r <= 'ٟ' { // short vowels and doubling, where they are written
		return 0, true
	}
	if _, ok := consonants[r]; ok || r == 'ئ' || r == 'ع' {
		return r, true
	}
	return 0, false
}

var consonants = map[rune]string{
	'ب': "b", 'پ': "p", 'ت': "t", 'ث': "s", 'ج': "j", 'چ': "ch", 'ح': "h", 'خ': "kh", 'د': "d", 'ذ': "z", 'ر': "r",
	'ز': "z", 'ژ': "zh", 'س': "s", 'ش': "sh", 'ص': "s", 'ض': "z", 'ط': "t", 'ظ': "z", 'غ': "gh", 'ف': "f", 'ق': "gh",
	'ک': "k", 'گ': "g", 'ل': "l", 'م': "m", 'ن': "n", 'ه': "h",
}

// persianWord reads one word: from the list of names, as two or three of
// them joined (محمدرضا, حسن‌زاده, کریمیان), or letter by letter.
func persianWord(w []rune) string {
	if s := known(string(w), 0); s != "" {
		return s
	}
	if bare := strings.ReplaceAll(string(w), string(zwnj), ""); bare != string(w) {
		if s := known(bare, 0); s != "" {
			return s
		}
		var out strings.Builder
		for _, part := range strings.Split(string(w), string(zwnj)) {
			if s := known(part, 0); s != "" {
				out.WriteString(s)
			} else if s := ending(part); s != "" {
				out.WriteString(s)
			} else {
				out.WriteString(byLetter([]rune(part)))
			}
		}
		return out.String()
	}
	return byLetter(w)
}

// known finds a word in the list of names, whole or as names joined.
func known(w string, depth int) string {
	if s := names()[w]; s != "" {
		return s
	}
	if depth > 1 {
		return ""
	}
	r := []rune(w)
	for i := len(r) - 1; i >= 2; i-- {
		first := names()[string(r[:i])]
		if first == "" {
			continue
		}
		rest := string(r[i:])
		if s := ending(rest); s != "" {
			return first + s
		}
		if len(r)-i >= 3 {
			if s := known(rest, depth+1); s != "" {
				return first + s
			}
		}
	}
	return ""
}

// byLetter reads a word as it is spelled. Persian leaves its short vowels
// out, so an "a" goes in where too many consonants meet to be said.
func byLetter(w []rune) string {
	if len(w) == 4 && w[1] == 'ا' && consonants[w[0]] != "" && consonants[w[2]] != "" && consonants[w[3]] != "" {
		return consonants[w[0]] + "a" + consonants[w[2]] + "e" + consonants[w[3]] // کامل, عادل, فاضل: one pattern
	}
	type unit struct {
		s     string
		vowel bool
	}
	var units []unit
	isVowel := func(i int) bool { return i >= 0 && i < len(w) && strings.ContainsRune("اویئ", w[i]) }
	for i, r := range w {
		after := len(units) > 0 && units[len(units)-1].vowel // follows a vowel
		first := len(units) == 0
		switch r {
		case zwnj:
		case 'ا':
			if first && i+1 < len(w) && (w[i+1] == 'و' || w[i+1] == 'ی') && !isVowel(i+2) {
				continue // او, ای: the next letter says it
			}
			if !after || units[len(units)-1].s != "a" {
				units = append(units, unit{"a", true})
			}
		case 'و':
			if (first && i == 0) || after || isVowel(i+1) && i+1 < len(w) {
				units = append(units, unit{"v", false})
			} else {
				units = append(units, unit{"u", true})
			}
		case 'ی':
			if (first && i == 0) || after && isVowel(i+1) {
				units = append(units, unit{"y", false})
			} else {
				units = append(units, unit{"i", true})
			}
		case 'ئ':
			units = append(units, unit{"e", true})
		case 'ع':
			if !after && !isVowel(i+1) {
				units = append(units, unit{"a", true})
			}
		case 'ه':
			if i == len(w)-1 && !after && !first {
				units = append(units, unit{"eh", true})
			} else {
				units = append(units, unit{"h", false})
			}
		default:
			units = append(units, unit{consonants[r], false})
		}
	}
	var out strings.Builder
	run, most := 0, 1 // consonants since the last vowel; a word starts with one at most
	for _, u := range units {
		if u.vowel {
			run, most = 0, 2
		} else {
			if run == most {
				out.WriteByte('a')
				run, most = 0, 2
			}
			run++
		}
		out.WriteString(u.s)
	}
	return out.String()
}

// ---------------------------------------------------------------- the lists

var names = sync.OnceValue(func() map[string]string { return pairs(nameList) })

var endings = sync.OnceValue(func() map[string]string { return pairs(endingList) })

func ending(w string) string { return endings()[w] }

func pairs(list string) map[string]string {
	f := strings.Fields(list)
	out := make(map[string]string, len(f)/2)
	for i := 0; i+1 < len(f); i += 2 {
		var key []rune
		for _, r := range f[i] {
			if l, ok := arabic(r); ok && l != 0 {
				key = append(key, l)
			}
		}
		out[string(key)] = f[i+1]
	}
	return out
}

// letters are the other scripts written letter by letter: Cyrillic, and Latin
// letters with accents.
var letters = sync.OnceValue(func() map[rune]string {
	out := map[rune]string{}
	f := strings.Fields(letterList)
	for i := 0; i+1 < len(f); i += 2 {
		s := f[i+1]
		if s == "-" {
			s = ""
		}
		for _, r := range f[i] {
			out[r] = s
		}
	}
	return out
})

const letterList = `а a б b в v г g ґ g д d е e ё e є ye ж zh з z и i і i ї yi й y к k л l м m н n о o п p р r с s т t
	у u ў u ф f х kh ц ts ч ch ш sh щ shch ъ - ы y ь - э e ю yu я ya
	àáâãåāăąә a äæ ae çćč c ďđð d èéêëēėęě e ğģ g ìíîïīįıi̇ i ķ k łļľ l ñńņňŋ n òóôõőø o öœ oe ŕř r śşšș s ß ss
	ťţțþ t ùúûūůűų u ü u ýÿ y źżž z`

// endings join the name before them and do not stand alone.
const endingList = `ی i یی ei ئی ei یان ian ان an زاده zadeh پور pour نژاد nejad نیا nia فر far لو lou وند vand مند mand
	منش manesh خواه khah راد rad تبار tabar کار kar چی chi گر gar دوست doust الله ollah اله ollah اللهی ollahi الدین eddin
	الهی elahi قلی gholi بیگ beig بیگی beigi دخت dokht مهر mehr نوش noush جان jan خانی khani ها ha`

// nameList is how the names people carry in Iran, and the words an owner
// marks users with, are usually spelled in Latin letters.
const nameList = `محمد mohammad علی ali رضا reza حسین hossein حسن hassan مهدی mahdi امیر amir احمد ahmad محمود mahmoud مصطفی mostafa
	مرتضی morteza مجتبی mojtaba ابراهیم ebrahim اسماعیل esmaeil عباس abbas اکبر akbar اصغر asghar قاسم ghasem کریم karim
	رحیم rahim رحمان rahman رحمن rahman سعید saeed مجید majid حمید hamid وحید vahid نوید navid امید omid فرید farid
	جواد javad جعفر jafar موسی mousa عیسی eisa یوسف yousef یعقوب yaghoub داود davoud داوود davoud سلیمان soleiman یحیی yahya
	زکریا zakaria هادی hadi کاظم kazem صادق sadegh باقر bagher تقی taghi نقی naghi طاها taha یاسین yasin یاسر yaser
	میثم meysam ابوال abol ابو abou فضل fazl سجاد sajjad حامد hamed خالد khaled ناصر naser منصور mansour مسعود masoud
	محسن mohsen بهزاد behzad بهنام behnam بهرام bahram بهمن bahman بابک babak آرش arash آرمان arman آرمین armin آرین arian
	آریا aria آراد arad آرتین artin آرسین arsin اشکان ashkan افشین afshin افشار afshar اردلان ardalan اردشیر ardeshir
	ایمان iman ایرج iraj پارسا parsa پدرام pedram پویا pouya پیمان peyman پژمان pejman پرویز parviz پوریا pouria پورا poura
	تورج touraj جمشید jamshid جهان jahan جلال jalal جمال jamal حبیب habib خسرو khosro دانیال danial دانش danesh رامین ramin
	رامتین ramtin رسول rasoul روزبه rouzbeh سامان saman سام sam سینا sina سیاوش siavash سهراب sohrab سهیل soheil
	سیروس sirous شاهین shahin شهاب shahab شهرام shahram شهریار shahriar شهروز shahrouz شایان shayan صابر saber صالح saleh
	طاهر taher طالب taleb فرزاد farzad فرزین farzin فرشاد farshad فرشید farshid فرهاد farhad فرهنگ farhang فرامرز faramarz
	فریدون fereydoun فرخ farrokh کامران kamran کامبیز kambiz کاوه kaveh کیان kian کیوان keyvan کیانوش kianoush کیارش kiarash
	کوروش kourosh کورش kourosh کسری kasra مازیار maziar ماهان mahan مانی mani مبین mobin معین moein متین matin مهران mehran
	مهرداد mehrdad مهرزاد mehrzad مهیار mahyar میلاد milad نادر nader نیما nima نصر nasr نریمان nariman هومن houman
	هوشنگ houshang هیراد hirad یاشار yashar یزدان yazdan یونس younes عرفان erfan علیار aliyar عماد emad علا ala غلام gholam
	عبد abd عبدال abdol فتح fath نعمت nemat قدرت ghodrat عزت ezzat رحمت rahmat حجت hojjat عصمت esmat حشمت heshmat
	مسلم moslem مسیح masih مختار mokhtar منوچهر manouchehr ولی vali قربان ghorban صفر safar رجب rajab شعبان shaban
	رمضان ramezan حیدر heydar صفدر safdar حمزه hamzeh یاور yavar یار yar امین amin ادیب adib اسد asad سیف seif شمس shams
	نور nour روح rouh لطف lotf یداله yadollah ید yad شکر shokr خیر kheir نظر nazar مراد morad کرم karam شریف sharif
	سلطان soltan رستم rostam زارع zare ملک malek نجف najaf شفیع shafi هاشم hashem هاشمی hashemi حکیم hakim کمال kamal
	جلیل jalil خلیل khalil جبار jabbar ستار sattar غفار ghaffar غفور ghafour قادر ghader قدیر ghadir بشیر bashir نصیر nasir
	نذیر nazir عزیز aziz عظیم azim سلیم salim وکیل vakil شهید shahid رشید rashid موسوی mousavi علوی alavi رضوی razavi
	تقوی taghavi نبوی nabavi نقوی naghavi مرتضوی mortazavi مصطفوی mostafavi مهدوی mahdavi صفوی safavi خسروی khosravi
	حسنی hassani کاویانی kaviani پهلوان pahlavan شفیعی shafiei رفیع rafi رفیعی rafiei ربیعی rabiei سمیعی samiei بدیعی badiei
	شجاع shoja شجاعی shojaei مطهری motahhari منتظری montazeri عابد abed عابدی abedi زاهد zahed حداد haddad نجار najjar
	خیاط khayat زرگر zargar صراف sarraf عطار attar فلاح fallah دهقان dehghan چوپان choupan میر mir میرزا mirza بابا baba
	مولا mola پناه panah نیک nik نیکو nikou خوش khosh پاک pak راست rast دلیر dalir دلاور delavar سید seyed سیده seyedeh
	خان khan خانم khanom آقا agha آقای aghaye حاج haj حاجی haji دکتر doctor مهندس mohandes استاد ostad مادر madar پدر pedar
	برادر baradar خواهر khahar مامان maman بابایی babaei عمو amoo عمه ammeh خاله khaleh دایی daei دوست doust همسر hamsar
	همکار hamkar داداش dadash آبجی abji خودم khodam خونه khouneh خانه khaneh شرکت sherkat مغازه maghazeh دفتر daftar
	مشتری moshtari کاربر karbar تست test جدید jadid قدیمی ghadimi قدیم ghadim موبایل mobile گوشی goushi لپتاپ laptop
	تبلت tablet کامپیوتر computer خیلی kheili با ba یک yek نام nam برای baraye تهران tehran اصفهان esfahan شیراز shiraz
	تبریز tabriz کرمان kerman خراسان khorasan گیلان gilan رشت rasht اهواز ahvaz همدان hamedan کاشان kashan یزد yazd
	مشهد mashhad قم ghom کرج karaj زنجان zanjan قزوین ghazvin اراک arak ساری sari بختیار bakhtiar لر lor کرد kord ترک tork
	زند zand فاطمه fatemeh زهرا zahra زهره zohreh مریم maryam زینب zeinab سارا sara سمیه somayeh سمیرا samira لیلا leila
	لیلی leili نرگس narges نسرین nasrin نازنین nazanin ناهید nahid نسیم nasim نسترن nastaran نگار negar نگین negin
	نیلوفر niloufar ندا neda نجمه najmeh نادیا nadia نازی nazi ناز naz نوشین noushin مینا mina مهسا mahsa مهناز mahnaz
	مهین mahin مهدیه mahdieh مهتاب mahtab مهشید mahshid میترا mitra منیژه manijeh معصومه masoumeh محبوبه mahboubeh
	محدثه mohaddeseh مژگان mojgan مژده mojdeh ملیکا melika مائده maedeh مونا mona مبینا mobina لاله laleh لادن ladan گل gol
	گلی goli کبری kobra کیمیا kimia کتایون katayoun فرزانه farzaneh فرشته fereshteh فریبا fariba فریده farideh فروغ forough
	فائزه faezeh فرناز farnaz عاطفه atefeh عسل asal طاهره tahereh طیبه tayebeh صدیقه sedigheh صبا saba صغری soghra
	شیرین shirin شیما shima شیوا shiva شهلا shahla شهره shohreh شقایق shaghayegh شبنم shabnam شادی shadi شکوفه shokoufeh
	ستاره setareh سپیده sepideh سپهر sepehr سمانه samaneh سحر sahar سوسن sousan سودابه soudabeh ساناز sanaz ساغر saghar
	سونیا sonia زیبا ziba زری zari ژاله zhaleh ژیلا zhila رویا roya ریحانه reyhaneh رقیه roghayeh راضیه razieh روشن roshan
	مرضیه marzieh پریسا parisa پروانه parvaneh پریا paria پری pari پروین parvin پگاه pegah پانته pante بهاره bahareh
	بهار bahar بنفشه banafsheh الهام elham الهه elaheh اکرم akram اعظم azam آزاده azadeh آزاد azad آیدا ayda آتنا atena
	آناهیتا anahita آیلین aylin آذر azar آوا ava اشرف ashraf انسیه ensieh حدیث hadis حدیثه hadiseh حمیده hamideh
	حمیرا homeyra خدیجه khadijeh خورشید khorshid دنیا donya دلارام delaram دریا darya عارف aref عارفه arefeh غزل ghazal
	غزاله ghazaleh هانیه hanieh هستی hasti هما homa هنگامه hengameh یلدا yalda یاسمن yasaman یاس yas یگانه yeganeh ثنا sana
	ثریا soraya حنانه hannaneh حسنا hosna زکیه zakieh سمین samin پرستو parastou پرنیا parnia پارمیدا parmida احسان ehsan
	ارسلان arsalan آرسام arsam آرتا arta آریو ario اسفندیار esfandiar البرز alborz الیاس elias انوشیروان anoushirvan
	بردیا bardia بنیامین benyamin بهادر bahador بهروز behrouz بهداد behdad بیژن bijan تیرداد tirdad توحید tohid جابر jaber
	جاوید javid چنگیز changiz حسام hesam خشایار khashayar داریوش dariush راستین rastin رهام roham رئوف raouf سروش soroush
	سعادت saadat سلمان salman سیامک siamak شاهپور shahpour شاهرخ shahrokh صمد samad صدرا sadra ضیا zia طوفان toufan
	عادل adel عقیل aghil فرزام farzam فرزان farzan فواد foad فولاد foulad قباد ghobad کسرا kasra کیومرث kioumars
	محراب mehrab مهراب mehrab معراج meraj مقداد meghdad مهدیار mahdiar نبی nabi وهاب vahab هاتف hatef همایون homayoun
	هیوا hiva یحیا yahya ابول abol امر amr ذبیح zabih آیت ayat شاه shah نوروز norouz رنجبر ranjbar حاتم hatam بیات bayat
	ایزد izad صدر sadr مظفر mozaffar شاکر shaker امام emam نیاز niaz کوه kouh شیخ sheikh شهباز shahbaz زمان zaman
	درویش darvish خدا khoda خداداد khodadad خزایی khazaei جهانگیر jahangir توکل tavakol تیمور teymour پیر pir بزرگ bozorg
	انصار ansar اسلام eslam قنبر ghanbar گودرز goudarz محب moheb معصوم masoum مقدم moghaddam مومن momen نظام nezam
	همت hemmat قائم ghaem فروتن foroutan فراهان farahan عسگر asgar عسکر askar عرب arab خادم khadem ذاکر zaker رزاق razzagh
	رضوان rezvan زینل zeinal سالار salar سرور sarvar شایسته shayesteh شیر shir صمیم samim طباطبایی tabatabaei عاشور ashour
	عطا ata غریب gharib فاضل fazel فرج faraj فرمان farman فروزان forouzan فیاض fayaz فیروز firouz قاضی ghazi کبیر kabir
	کلانتر kalantar کیا kia گنج ganj مالک malek متقی mottaghi محرم moharram مدنی madani مقصود maghsoud ملا molla مهر mehr
	نامدار namdar نصرت nosrat نعیم naeim واعظ vaez وفا vafa هدایت hedayat یکتا yekta پارس pars فارس fars کارت kart ساعد saed
	کاویان kavian صیاد sayad صیادی sayadi اصل asl راد rad اشراق eshragh آرزو arezoo آرام aram آرمیتا armita آسیه asieh
	آمنه ameneh افسانه afsaneh افروز afrouz الینا elina الیکا elika بتول batoul بیتا bita پونه pouneh ترانه taraneh
	تینا tina ثمین samin جمیله jamileh حلیمه halimeh حنا hana دیبا diba رعنا rana رومینا romina سبا saba سلما salma
	سوگند sogand سوگل sogol سهیلا soheila شراره sharareh شکیبا shakiba شکیلا shakila شمیم shamim صنم sanam طناز tannaz
	فرح farah فرنوش farnoush فرنگیس farangis فهیمه fahimeh کاملیا kamelia کوثر kosar گیتا gita گیتی giti محیا mahya
	مرجان marjan ملیحه maliheh ملینا melina منا mona منصوره mansoureh نازیلا nazila نرجس narjes نعیمه naeimeh نفیسه nafiseh
	نیکی niki نیوشا niousha وحیده vahideh هاجر hajar هدیه hedieh هدی hoda یسنا yasna ملیسا melisa رها raha روناک ronak
	باران baran دلسا delsa تارا tara ترنم tarannom ماهور mahour مرجانه marjaneh مهری mehri سعیده saeedeh مجیده majideh
	وجیهه vajiheh اختر akhtar اقدس aghdas عفت effat عذرا ozra شهناز shahnaz پسر pesar دختر dokhtar همسایه hamsayeh
	دانشگاه daneshgah مدرسه madreseh فروشگاه foroushgah کافه cafe املاک amlak خانواده khanevadeh ویژه vizheh رایگان raygan
	شماره shomareh خط khat اول aval دوم dovom سوم sevom جنوب jonoub شمال shomal شرق shargh غرب gharb`
