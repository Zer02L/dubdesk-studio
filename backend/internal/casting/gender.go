package casting

import (
	"regexp"
	"strings"
	"unicode"
)

var femaleNames = map[string]struct{}{
	// Russian & Slavic
	"мария": {}, "маша": {}, "анна": {}, "аня": {}, "елена": {}, "лена": {}, "ольга": {}, "оля": {},
	"наталья": {}, "наташа": {}, "татьяна": {}, "таня": {}, "ирина": {}, "ира": {}, "светлана": {}, "света": {},
	"екатерина": {}, "катерина": {}, "катя": {}, "дарья": {}, "даша": {}, "алиса": {}, "виктория": {}, "вика": {},
	"полина": {}, "ксения": {}, "ксюша": {}, "юлия": {}, "юля": {}, "софья": {}, "софия": {}, "соня": {},
	"валерия": {}, "лера": {}, "марина": {}, "анастасия": {}, "настя": {}, "кристина": {}, "лиза": {}, "елизавета": {},
	"арина": {}, "милана": {}, "варвара": {}, "варя": {}, "кира": {}, "яна": {}, "эмилия": {}, "вероника": {}, "ника": {},
	"диана": {}, "алена": {}, "алёна": {}, "любовь": {}, "люба": {}, "вера": {}, "надежда": {}, "надя": {},
	"галина": {}, "галя": {}, "тамара": {}, "тома": {}, "маргарита": {}, "рита": {}, "алина": {}, "карина": {},
	"регина": {}, "сабина": {}, "эвелина": {}, "ангелина": {}, "валентина": {}, "валя": {}, "людмила": {}, "люда": {},
	"люся": {}, "клавдия": {}, "клава": {}, "раиса": {}, "рая": {}, "лариса": {}, "лара": {}, "алла": {}, "белла": {},
	"жанна": {}, "снежана": {}, "оксана": {}, "олеся": {}, "ульяна": {}, "злата": {}, "мирослава": {}, "богдана": {},
	"элина": {}, "василиса": {}, "есения": {}, "таисия": {}, "тася": {}, "евдокия": {}, "дуня": {}, "александра": {},
	"евгения": {}, "лилия": {}, "лиля": {}, "роза": {}, "майя": {}, "зоя": {}, "инна": {}, "нина": {}, "зина": {},
	"дина": {}, "лина": {}, "эмма": {}, "нонна": {}, "римма": {}, "стелла": {}, "альбина": {}, "фаина": {},
	"антонина": {}, "тоня": {}, "анжела": {}, "анжелика": {}, "каролина": {}, "влада": {}, "ярослава": {},
	"инга": {}, "илона": {}, "эльвира": {}, "эля": {}, "рената": {}, "лейла": {}, "зарина": {}, "мадина": {},
	"динара": {}, "лидия": {}, "лида": {}, "геля": {},

	// Western / English (Latin & Cyrillic transliterations)
	"maria": {}, "mary": {}, "anna": {}, "ann": {}, "elena": {}, "helen": {}, "olga": {}, "natalia": {}, "natalie": {},
	"natasha": {}, "tatyana": {}, "irina": {}, "kate": {}, "katie": {}, "katerina": {}, "katherine": {}, "catherine": {},
	"alice": {}, "victoria": {}, "vicky": {}, "julia": {}, "julie": {}, "sophia": {}, "sophie": {}, "valeria": {},
	"valerie": {}, "marina": {}, "patricia": {}, "jennifer": {}, "jenny": {}, "linda": {}, "elizabeth": {}, "barbara": {},
	"susan": {}, "jessica": {}, "sarah": {}, "sara": {}, "karen": {}, "lisa": {}, "nancy": {}, "betty": {},
	"margaret": {}, "maggie": {}, "sandra": {}, "sandy": {}, "ashley": {}, "kimberly": {}, "emily": {}, "donna": {},
	"michelle": {}, "carol": {}, "caroline": {}, "amanda": {}, "dorothy": {}, "melissa": {}, "deborah": {},
	"stephanie": {}, "rebecca": {}, "becky": {}, "sharon": {}, "laura": {}, "lauren": {}, "cynthia": {}, "cindy": {},
	"kathleen": {}, "amy": {}, "angela": {}, "shirley": {}, "brenda": {}, "emma": {}, "nicole": {}, "samantha": {},
	"christine": {}, "christina": {}, "rachel": {}, "janet": {}, "heather": {}, "diane": {}, "ruth": {}, "olivia": {},
	"joyce": {}, "virginia": {}, "kelly": {}, "joan": {}, "evelyn": {}, "judith": {}, "judy": {}, "megan": {},
	"cheryl": {}, "andrea": {}, "hannah": {}, "jacqueline": {}, "martha": {}, "gloria": {}, "teresa": {}, "madison": {},
	"frances": {}, "abigail": {}, "grace": {}, "isabella": {}, "mia": {}, "charlotte": {}, "amelia": {}, "harper": {},
	"ava": {}, "chloe": {}, "ella": {}, "scarlett": {}, "aria": {}, "claire": {}, "nora": {}, "lily": {}, "zoe": {},
	"zoey": {}, "leah": {}, "hazel": {}, "violet": {}, "aurora": {}, "savannah": {}, "audrey": {}, "bella": {},
	"stella": {}, "maya": {}, "luna": {}, "naomi": {}, "penelope": {}, "layla": {}, "ellie": {}, "wanda": {},
	"peggy": {}, "gwen": {}, "jane": {}, "lois": {}, "diana": {}, "selina": {}, "harley": {}, "pamela": {},
	"wendy": {}, "molly": {}, "rose": {}, "ruby": {}, "amber": {}, "jade": {}, "holly": {}, "ivy": {}, "iris": {},
	"monica": {}, "phoebe": {}, "jill": {}, "ada": {}, "elsa": {}, "hermione": {}, "ginny": {}, "minerva": {},
	"мэри": {}, "дженнифер": {}, "дженни": {}, "линда": {}, "элизабет": {}, "барбара": {}, "сьюзан": {},
	"джессика": {}, "сара": {}, "карен": {}, "нэнси": {}, "бетти": {}, "маргарет": {}, "сандра": {}, "эшли": {},
	"кимберли": {}, "эмили": {}, "донна": {}, "мишель": {}, "кэрол": {}, "кэролайн": {}, "аманда": {}, "дороти": {},
	"мелисса": {}, "дебора": {}, "стефани": {}, "шэрон": {}, "лора": {}, "лорен": {}, "синтиа": {}, "кэтлин": {},
	"эми": {}, "анджела": {}, "ширли": {}, "бренда": {}, "николь": {}, "хелен": {}, "саманта": {},
	"кэтрин": {}, "кристин": {}, "рейчел": {}, "джанет": {}, "хезер": {}, "дайана": {}, "рут": {}, "джули": {},
	"оливия": {}, "джойс": {}, "вирджиния": {}, "келли": {}, "джоан": {}, "эвелин": {}, "джудит": {}, "меган": {},
	"шерил": {}, "андреа": {}, "ханна": {}, "жаклин": {}, "марта": {}, "глория": {}, "тереза": {}, "мэдисон": {},
	"фрэнсис": {}, "джейн": {}, "эбигейл": {}, "грейс": {}, "джуди": {}, "изабелла": {}, "мия": {}, "шарлотта": {},
	"амелия": {}, "харпер": {}, "эйва": {}, "хлоя": {}, "элла": {}, "скарлетт": {}, "ария": {}, "клэр": {},
	"нора": {}, "лили": {}, "зои": {}, "лея": {}, "хейзел": {}, "аврора": {}, "одри": {}, "натали": {}, "луна": {},
	"наоми": {}, "пенелопа": {}, "элли": {}, "ванда": {}, "пегги": {}, "гвен": {}, "лоис": {},
	"селина": {}, "харли": {}, "памела": {}, "уэнди": {}, "молли": {}, "роуз": {}, "эмбер": {}, "джейд": {},
	"холли": {}, "айви": {}, "айрис": {}, "мэгги": {}, "кэти": {}, "софи": {}, "моника": {}, "фиби": {},
	"джилл": {}, "кэрри": {}, "эльза": {}, "гермиона": {}, "джинни": {}, "минерва": {},

	// Anime / Japanese / Fictional (Latin & Cyrillic)
	"faye": {}, "frieren": {}, "fern": {}, "flamme": {}, "aura": {}, "ubel": {}, "kanna": {}, "sakura": {}, "hinata": {},
	"asuna": {}, "rem": {}, "ram": {}, "mikasa": {}, "historia": {}, "annie": {}, "sasha": {}, "hange": {},
	"nami": {}, "nezuko": {}, "shinobu": {}, "kanao": {}, "mitsuri": {}, "yor": {}, "anya": {},
	"makima": {}, "power": {}, "kobeni": {}, "himeno": {}, "misa": {}, "winry": {}, "riza": {}, "lust": {}, "mei": {},
	"rika": {}, "rei": {}, "asuka": {}, "misato": {}, "ritsuko": {}, "nobara": {}, "maki": {}, "mai": {}, "shoko": {},
	"kurisu": {}, "mayuri": {}, "suzuha": {}, "faris": {}, "moeka": {}, "lucy": {}, "kiwi": {},
	"maomao": {}, "gyokuyou": {}, "loulan": {}, "momo": {}, "aira": {}, "seiko": {}, "chihiro": {}, "yubaba": {},
	"zerotwo": {}, "megumin": {}, "aqua": {}, "darkness": {}, "yumeko": {},
	"kaguya": {}, "chika": {}, "chisato": {}, "takina": {}, "kana": {}, "akane": {}, "hori": {}, "marin": {}, "bocchi": {},
	"yui": {}, "mio": {}, "miku": {}, "nana": {}, "ai": {}, "hana": {}, "aoi": {}, "riko": {}, "ochako": {},
	"tsuyu": {}, "jirou": {}, "mina": {}, "kyouka": {}, "tooru": {}, "erza": {},
	"mikoto": {}, "kuroko": {}, "ruiko": {}, "kazari": {}, "homura": {}, "madoka": {}, "sayaka": {}, "kyoko": {},
	"mami": {}, "nagisa": {}, "ushio": {}, "tomoyo": {}, "kotomi": {}, "fuko": {}, "kyou": {}, "ryou": {},
	"taiga": {}, "minori": {}, "ami": {}, "cagalli": {}, "lacus": {}, "tifa": {}, "aerith": {}, "yuffie": {},
	"yuna": {}, "rikku": {}, "lulu": {}, "lightning": {}, "serah": {}, "vanille": {}, "zelda": {}, "samus": {},
	"фэй": {}, "фрирен": {}, "ферн": {}, "фламме": {}, "аура": {}, "юбель": {}, "сакура": {}, "хината": {},
	"асуна": {}, "рем": {}, "рам": {}, "микаса": {}, "хистория": {}, "энни": {}, "нами": {}, "робин": {},
	"незуко": {}, "нэдзуко": {}, "синобу": {}, "шинобу": {}, "мицури": {}, "йор": {}, "макима": {},
	"пауэр": {}, "кобэни": {}, "химэно": {}, "миса": {}, "уинри": {}, "риза": {}, "рей": {}, "аска": {}, "мисато": {},
	"нобара": {}, "маки": {}, "курису": {}, "маюри": {}, "судзуха": {}, "люси": {}, "ребекка": {}, "маомао": {},
	"момо": {}, "тихиро": {}, "виолетта": {}, "мегумин": {}, "аква": {}, "юки": {}, "юи": {}, "аой": {},
	"рико": {}, "хана": {}, "мио": {}, "рин": {}, "мику": {}, "нана": {}, "ай": {}, "кагуя": {}, "тика": {}, "тисато": {},
	"такина": {}, "руби": {}, "кана": {}, "акане": {}, "аканэ": {}, "хори": {}, "тоору": {}, "марин": {}, "боччи": {},
	"очако": {}, "цую": {}, "эрза": {}, "микото": {}, "куроко": {}, "хомура": {}, "мадока": {}, "саяка": {}, "кёко": {},
	"тайга": {}, "тифа": {}, "аэрис": {}, "юна": {}, "рикку": {}, "зельда": {},
}

var maleNames = map[string]struct{}{
	// Russian & Slavic
	"алексей": {}, "леша": {}, "лёша": {}, "дмитрий": {}, "дима": {}, "иван": {}, "ваня": {}, "сергей": {},
	"сережа": {}, "серёжа": {}, "андрей": {}, "александр": {}, "михаил": {}, "миша": {}, "максим": {}, "макс": {},
	"артем": {}, "артём": {}, "никита": {}, "илья": {}, "егор": {}, "кирилл": {}, "павел": {}, "паша": {},
	"роман": {}, "рома": {}, "владимир": {}, "вова": {}, "володя": {}, "денис": {}, "виктор": {}, "витя": {},
	"николай": {}, "коля": {}, "антон": {}, "евгений": {}, "олег": {}, "тимур": {}, "влад": {}, "владислав": {},
	"руслан": {}, "артур": {}, "глеб": {}, "борис": {}, "вадим": {}, "игорь": {}, "константин": {}, "костя": {},
	"григорий": {}, "гриша": {}, "федор": {}, "фёдор": {}, "станислав": {}, "стас": {}, "юрий": {}, "юра": {},
	"степан": {}, "стёпа": {}, "степа": {}, "петя": {}, "петр": {}, "пётр": {}, "слава": {}, "толя": {},
	"боря": {}, "гена": {}, "геннадий": {}, "фома": {}, "кузьма": {}, "лука": {}, "вася": {}, "василий": {},
	"сеня": {}, "арсений": {}, "тима": {}, "даня": {}, "даниил": {}, "данил": {}, "данила": {}, "валентин": {},
	"валерий": {}, "виталий": {}, "виталя": {}, "вячеслав": {}, "георгий": {}, "гоша": {}, "жора": {}, "жёра": {},
	"герман": {}, "давид": {}, "демьян": {}, "елисей": {}, "емеля": {}, "ефим": {}, "захар": {}, "игнат": {},
	"игнатий": {}, "иосиф": {}, "клим": {}, "корней": {}, "лев": {}, "лёва": {}, "леонид": {}, "лёня": {},
	"макар": {}, "марат": {}, "марк": {}, "матвей": {}, "мирон": {}, "назар": {}, "наум": {}, "осип": {},
	"остап": {}, "платон": {}, "прохор": {}, "родион": {}, "ростислав": {}, "рудольф": {}, "савва": {}, "савелий": {},
	"святослав": {}, "семён": {}, "семен": {}, "серафим": {}, "тарас": {}, "тимофей": {}, "тихон": {}, "трофим": {},
	"феликс": {}, "филипп": {}, "харитон": {}, "эдуард": {}, "эдик": {}, "эмиль": {}, "эраст": {}, "юлиан": {},
	"яков": {}, "ярослав": {}, "ян": {}, "аркадий": {}, "богдан": {}, "всеволод": {}, "сева": {}, "рубен": {},
	"дамир": {}, "камиль": {}, "рамиль": {}, "тагир": {}, "айдар": {}, "мурат": {}, "рустам": {}, "арслан": {},
	"булат": {}, "ильдар": {}, "алик": {}, "гарик": {}, "толик": {}, "саня": {}, "шура": {}, "гера": {},

	// Western / English (Latin & Cyrillic transliterations)
	"alexey": {}, "alex": {}, "dmitry": {}, "ivan": {}, "sergey": {}, "andrey": {}, "alexander": {}, "michael": {},
	"mike": {}, "max": {}, "nikita": {}, "ilya": {}, "roman": {}, "denis": {}, "viktor": {}, "victor": {},
	"anton": {}, "oleg": {}, "john": {}, "jack": {}, "james": {}, "robert": {}, "william": {}, "richard": {},
	"joseph": {}, "thomas": {}, "charles": {}, "christopher": {}, "daniel": {}, "matthew": {}, "anthony": {},
	"mark": {}, "donald": {}, "steven": {}, "stephen": {}, "paul": {}, "andrew": {}, "joshua": {}, "kenneth": {},
	"kevin": {}, "brian": {}, "george": {}, "ronald": {}, "timothy": {}, "jason": {}, "jeffrey": {}, "ryan": {},
	"jacob": {}, "gary": {}, "nicholas": {}, "eric": {}, "jonathan": {}, "justin": {}, "scott": {}, "brandon": {},
	"benjamin": {}, "samuel": {}, "gregory": {}, "frank": {}, "raymond": {}, "patrick": {}, "peter": {}, "harry": {},
	"henry": {}, "walter": {}, "arthur": {}, "albert": {}, "carl": {}, "joe": {}, "sam": {}, "tom": {}, "bob": {},
	"bill": {}, "ben": {}, "dan": {}, "matt": {}, "chris": {}, "nick": {}, "steve": {}, "tony": {}, "luke": {},
	"liam": {}, "noah": {}, "oliver": {}, "ethan": {}, "lucas": {}, "mason": {}, "logan": {}, "leo": {}, "theo": {},
	"hugo": {}, "felix": {}, "oscar": {}, "simon": {}, "vincent": {}, "martin": {}, "marcus": {}, "nathan": {},
	"adam": {}, "aaron": {}, "alan": {}, "bruce": {}, "clark": {}, "barry": {}, "wade": {}, "hank": {}, "reed": {},
	"billy": {}, "tommy": {}, "johnny": {}, "jimmy": {}, "bobby": {}, "eddie": {}, "charlie": {}, "fred": {},
	"freddie": {}, "gus": {}, "jesse": {}, "saul": {}, "ron": {}, "neville": {}, "cedric": {}, "draco": {},
	"генри": {}, "джон": {}, "джек": {}, "джеймс": {}, "роберт": {}, "уильям": {}, "ричард": {}, "джозеф": {},
	"томас": {}, "чарльз": {}, "кристофер": {}, "дэниел": {}, "мэттью": {}, "энтони": {}, "стивен": {},
	"пол": {}, "эндрю": {}, "джошуа": {}, "кевин": {}, "брайан": {}, "джордж": {}, "тимоти": {}, "джейсон": {},
	"райан": {}, "джейкоб": {}, "николас": {}, "эрик": {}, "джонатан": {}, "джастин": {}, "скотт": {}, "брэндон": {},
	"бенджамин": {}, "сэмюэл": {}, "грегори": {}, "фрэнк": {}, "рэймонд": {}, "патрик": {}, "питер": {}, "гарри": {},
	"уолтер": {}, "альберт": {}, "карл": {}, "джо": {}, "сэм": {}, "том": {}, "боб": {}, "билл": {}, "бен": {},
	"дэн": {}, "мэтт": {}, "крис": {}, "ник": {}, "стив": {}, "тони": {}, "люк": {}, "лиам": {}, "ноа": {},
	"оливер": {}, "итан": {}, "лукас": {}, "логан": {}, "лео": {}, "тео": {}, "хьюго": {}, "оскар": {}, "саймон": {},
	"винсент": {}, "мартин": {}, "маркус": {}, "нейтан": {}, "адам": {}, "аарон": {}, "алан": {}, "брюс": {},
	"кларк": {}, "барри": {}, "уэйд": {}, "хэнк": {}, "билли": {}, "томми": {}, "джонни": {}, "джимми": {},
	"бобби": {}, "эдди": {}, "фред": {}, "фредди": {}, "джесси": {}, "сол": {}, "уолт": {}, "гус": {}, "рон": {},
	"невилл": {}, "седрик": {}, "драко": {},

	// Anime / Japanese / Fictional (Latin & Cyrillic)
	"spike": {}, "jet": {}, "asimov": {}, "vicious": {}, "stark": {}, "himmel": {}, "eisen": {}, "heiter": {}, "sein": {},
	"naruto": {}, "sasuke": {}, "kakashi": {}, "itachi": {}, "jiraiya": {}, "gaara": {}, "shikamaru": {},
	"luffy": {}, "zoro": {}, "sanji": {}, "usopp": {}, "chopper": {}, "franky": {}, "brook": {}, "shanks": {}, "ace": {},
	"eren": {}, "armin": {}, "levi": {}, "erwin": {}, "jean": {}, "reiner": {}, "zeke": {}, "tanjiro": {}, "zenitsu": {},
	"inosuke": {}, "giyu": {}, "rengoku": {}, "muzan": {}, "gojo": {}, "itadori": {}, "yuji": {},
	"sukuna": {}, "nanami": {}, "geto": {}, "toji": {}, "yuta": {}, "loid": {}, "denji": {}, "kishibe": {},
	"goku": {}, "vegeta": {}, "gohan": {}, "piccolo": {}, "light": {}, "ryuk": {}, "near": {}, "mello": {}, "soichiro": {},
	"edward": {}, "alphonse": {}, "roy": {}, "mustang": {}, "hughes": {}, "scar": {}, "greed": {}, "bradley": {},
	"shinji": {}, "gendo": {}, "kaji": {}, "okabe": {}, "rintaro": {}, "daru": {}, "itaru": {},
	"david": {}, "maine": {}, "faraday": {}, "jinwoo": {}, "sung": {}, "okarun": {}, "ken": {}, "jiji": {}, "jinshi": {},
	"gaoshun": {}, "saitama": {}, "genos": {}, "king": {}, "garou": {}, "ichigo": {}, "aizen": {}, "renji": {},
	"kirito": {}, "subaru": {}, "kazuma": {}, "lelouch": {}, "gintoki": {}, "gon": {}, "killua": {}, "leorio": {},
	"hisoka": {}, "kenji": {}, "daisuke": {}, "keisuke": {}, "kosuke": {}, "yusuke": {}, "haruto": {}, "kaito": {},
	"hayato": {}, "minato": {}, "souta": {}, "shota": {}, "ryota": {}, "takumi": {}, "takeshi": {}, "hiroshi": {},
	"satoshi": {}, "shinichi": {}, "katsuki": {}, "izuku": {}, "shoto": {}, "allmight": {}, "bakugo": {},
	"спайк": {}, "джет": {}, "асимов": {}, "вишез": {}, "штарк": {}, "старк": {}, "химмель": {}, "айзен": {}, "хайтер": {},
	"зайн": {}, "наруто": {}, "саске": {}, "какаши": {}, "итачи": {}, "джирайя": {}, "гаара": {}, "луффи": {}, "зоро": {},
	"сандзи": {}, "санджи": {}, "усопп": {}, "эрен": {}, "армин": {}, "леви": {}, "эрвин": {}, "жан": {}, "райнер": {},
	"тандзиро": {}, "танджиро": {}, "зеницу": {}, "дзэницу": {}, "иноске": {}, "иносукэ": {}, "гию": {}, "ренгоку": {},
	"мудзан": {}, "годжо": {}, "годзё": {}, "итадори": {}, "юдзи": {}, "сукуна": {},
	"нанами": {}, "гэто": {}, "тодзи": {}, "юта": {}, "лойд": {}, "дэндзи": {}, "денджи": {}, "кисибэ": {},
	"гоку": {}, "вегета": {}, "лайт": {}, "рюк": {}, "ниа": {}, "мелло": {}, "эдвард": {}, "альфонс": {}, "рой": {},
	"мустанг": {}, "синдзи": {}, "гэндо": {}, "окабэ": {}, "ринтаро": {}, "дару": {}, "дэвид": {},
	"мэйн": {}, "джинву": {}, "дзину": {}, "окарун": {}, "дзинси": {}, "джинши": {}, "сайтама": {}, "генос": {},
	"итиго": {}, "ичиго": {}, "айдзэн": {}, "рэндзи": {}, "кирито": {}, "субару": {}, "казума": {}, "кадзума": {},
	"лелуш": {}, "гинтоки": {}, "гон": {}, "киллуа": {}, "курапика": {}, "леорио": {}, "хисока": {},
	"кэндзи": {}, "кенджи": {}, "дайсукэ": {}, "дайске": {}, "юсукэ": {}, "юске": {}, "харуто": {}, "кайто": {},
	"хаято": {}, "минато": {}, "сота": {}, "сёта": {}, "такуми": {}, "такэси": {}, "хироси": {}, "сатоси": {},
	"синъити": {}, "кацуки": {}, "изуку": {}, "идзуку": {}, "сёто": {},
}

// Common Japanese surnames that often appear first in Japanese name order and end in -a/-ka/-mi/-wa/-da/-ya.
var japaneseSurnames = map[string]struct{}{
	"tanaka": {}, "танака": {}, "kurosawa": {}, "куросава": {}, "yamada": {}, "ямада": {},
	"nakamura": {}, "накамура": {}, "yoshida": {}, "ёсида": {}, "aoyama": {}, "аояма": {},
	"ikeda": {}, "икэда": {}, "ishikawa": {}, "исикава": {}, "maeda": {}, "маэда": {},
	"fujita": {}, "фудзита": {}, "ogawa": {}, "огава": {}, "okada": {}, "окада": {},
	"hasegawa": {}, "хасэгава": {}, "murakami": {}, "мураками": {}, "kimura": {}, "кимура": {},
	"shibata": {}, "сибата": {}, "uchiha": {}, "учиха": {}, "утиха": {}, "hyuga": {}, "хьюга": {},
	"agatsuma": {}, "агацума": {}, "hashibira": {}, "хасибира": {}, "tomioka": {}, "томиока": {},
	"ishida": {}, "исида": {}, "midoriya": {}, "мидория": {}, "kirishima": {}, "кирисима": {},
	"uraraka": {}, "урарака": {}, "aizawa": {}, "айдзава": {}, "honda": {}, "хонда": {},
	"hidaka": {}, "хидака": {}, "takahashi": {}, "такахаси": {}, "watanabe": {}, "ватанабэ": {},
	"suzuki": {}, "сузуки": {}, "судзуки": {}, "sato": {}, "сато": {}, "kobayashi": {}, "кобаяси": {},
	"sakamoto": {}, "сакамото": {}, "fujimoto": {}, "фудзимото": {}, "shimizu": {}, "симидзу": {},
	"hashimoto": {}, "хасимото": {}, "kamado": {}, "камадо": {}, "kugisaki": {}, "кугисаки": {},
	"fushiguro": {}, "фусигуро": {}, "zenin": {}, "дзэнин": {}, "kurosaki": {}, "куросаки": {},
	"kuchiki": {}, "кучики": {}, "todoroki": {}, "тодороки": {}, "kaminari": {}, "каминари": {},
	"uzumaki": {}, "узумаки": {}, "удзумаки": {}, "hatake": {}, "хатакэ": {},
}

var maleAEndings = map[string]struct{}{
	"илья": {}, "никита": {}, "саша": {}, "женя": {}, "ваня": {}, "дима": {}, "петя": {}, "коля": {}, "миша": {},
	"паша": {}, "рома": {}, "сережа": {}, "серёжа": {}, "леша": {}, "лёша": {}, "вова": {}, "костя": {}, "гриша": {},
	"слава": {}, "степа": {}, "стёпа": {}, "юра": {}, "толя": {}, "боря": {}, "гена": {}, "фома": {}, "кузьма": {},
	"лука": {}, "вася": {}, "сеня": {}, "даня": {}, "тима": {}, "витя": {}, "гоша": {}, "жёра": {}, "жора": {},
	"саня": {}, "шура": {}, "володя": {}, "лёня": {}, "лёва": {}, "данила": {}, "емеля": {},
	"акира": {}, "сора": {}, "харука": {}, "юта": {}, "кадзума": {}, "казума": {}, "сукуна": {}, "мустанг": {},
	"самурай": {}, "ниндзя": {}, "якудза": {}, "судья": {}, "мужчина": {}, "юноша": {}, "староста": {},
	"дедушка": {}, "папа": {}, "дядя": {}, "воевода": {}, "вельможа": {}, "слуга": {}, "коллега": {},
	"сирота": {}, "старшина": {}, "батя": {}, "папаша": {}, "дядька": {}, "братишка": {}, "сынишка": {},
}

var nonVerbMaleNouns = map[string]struct{}{
	"канал": {}, "финал": {}, "журнал": {}, "сериал": {}, "сигнал": {}, "материал": {}, "капитал": {},
	"потенциал": {}, "идеал": {}, "оригинал": {}, "вокзал": {}, "металл": {}, "кристалл": {}, "балл": {},
	"футбол": {}, "баскетбол": {}, "волейбол": {}, "алкоголь": {}, "контроль": {}, "пароль": {}, "стол": {},
	"стул": {}, "пол": {}, "укол": {}, "глагол": {}, "чехол": {}, "ствол": {}, "факел": {}, "пепел": {},
	"стимул": {}, "титул": {}, "модуль": {}, "циркуль": {}, "патруль": {}, "караул": {}, "скандал": {},
	"провал": {}, "привал": {}, "штурвал": {}, "зал": {}, "бал": {}, "вал": {}, "аул": {},
}

var (
	reVoiceNeutral = regexp.MustCompile(`(?i)универсал|любой|любые|neutral|any`)
	reVoiceFemale  = regexp.MustCompile(`(?i)жен|девуш|сопрано|меццо|контральто|female|woman|girl|soprano|mezzo|alto`)
	reVoiceMale    = regexp.MustCompile(`(?i)муж|парен|юнош|баритон|тенор|(?:^|[^\p{L}])(male|man|boy|baritone|tenor|bass)(?:$|[^\p{L}])`)

	reNoteFemale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:женск\p{L}*|героин\p{L}*|девушк\p{L}*|девочк\p{L}*|женщин\p{L}*|мать|матер\p{L}*|мама|сестр\p{L}*|дочь|дочер\p{L}*|принцесс\p{L}*|королев\p{L}*|ведьм\p{L}*|богин\p{L}*|актрис\p{L}*|певиц\p{L}*|злодейк\p{L}*|бабушк\p{L}*|старух\p{L}*|жена|невест\p{L}*|сопрано|меццо|контральто|female|woman|girl|she|her|hers|actress|heroine|lady|queen|princess|mother|mom|sister|daughter|soprano|mezzo|alto)(?:$|[^\p{L}])`)
	reNoteMale   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мужск\p{L}*|парень|парн\p{L}*|юнош\p{L}*|мальчик\p{L}*|мужчин\p{L}*|отец|отц\p{L}*|папа|брат\p{L}*|сын\p{L}*|король|корол\p{L}*|принц\p{L}*|рыцар\p{L}*|акт[её]р\p{L}*|герой|злодей|дед|дедушк\p{L}*|старик\p{L}*|муж|жених|баритон|тенор|бас|male|man|boy|he|him|his|actor|hero|lord|king|prince|father|dad|brother|son|baritone|tenor|bass)(?:$|[^\p{L}])`)

	reNeutralRolePrefix = regexp.MustCompile(`(?i)^(?:диктор|рассказчик|narrator|announcer|голос|система|system|хор|толпа|crowd|комментатор|робот|компьютер|автоответчик|радио|телевизор|титры|надпись|прохожие|ученики|студенты|солдаты|стражники|люди|все|chorus|everyone|voiceover|voice-over|captions|sfx)(?:$|[^\p{L}])`)

	// Japanese honorifics: check male kinship before generic -chan/-тян so onii-chan / онии-тян resolves as male.
	reJpHonorificMale   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:онии|онни|нии|одзи|одзии|дзи|дзии|onii|nii|ojii|jii)[-\s]*(?:тян|чан|сан|сама|chan|san|sama)(?:$|[^\p{L}])|(?:-|\s)(?:кун|kun|доно|dono)(?:$|[^\p{L}])`)
	reJpHonorificFemale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:онээ|онэ|нээ|оба|обаа|баа|химэ|химе|одзё|onee|nee|obaa|baa|hime|ojou|ojousama)(?:[-\s]*(?:тян|чан|сан|сама|chan|san|sama)|$)|(?:-|\s)(?:тян|чан|chan)(?:$|[^\p{L}])`)

	reTitleFemale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мисс|миссис|леди|мадам|госпожа|королева|принцесса|императрица|герцогиня|графиня|баронесса|царица|царевна|княжна|княгиня|девочк[аиеу]|девушк[аиеу]|женщин[аыеу]|бабушк[аиеу]|бабуля|старух[аиеу]|старушка|мам[аы]|мать|матери|матушка|сестр[аыеуё]|сестр[её]нка|дочь|дочери|дочк[аиеу]|жен[аы]|невеста|т[её]тя|т[её]тушка|ученица|учительница|школьница|студентка|официантка|медсестра|продавщица|служанка|горничная|ведьма|колдунья|волшебница|богиня|жрица|монахиня|подруга|актриса|певица|танцовщица|художница|журналистка|стюардесса|красавица|красотка|злодейка|героиня|вдова|фея|вампирша|демоница|mrs|miss|ms|lady|madam|ma'am|dame|queen|princess|empress|duchess|countess|baroness|mother|mom|mommy|grandma|grandmother|sister|sis|daughter|girl|woman|girlfriend|wife|bride|widow|aunt|auntie|niece|waitress|nurse|maid|barmaid|housewife|witch|sorceress|goddess|priestess|nun|actress|heroine|schoolgirl|lass|gal)(?:$|[^\p{L}])`)
	reTitleMale   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мистер|сэр|господин|король|принц|лорд|император|герцог|граф|барон|царь|царевич|князь|королевич|дедушк[аиеу]|дед|старик[ау]?|отец|отца|пап[аы]|папаша|батя|брат[ау]?|братик|братишка|братан|сын[ау]?|сынок|сынишка|муж[ау]?|жених|дяд[яи]|дядька|мальчик[ау]?|парень|парн[яюе]|пацан|юнош[аиеу]|мужчин[аыеу]|ученик|школьник|рыцарь|священник|монах|жрец|волшебник|колдун|паладин|самурай|богатырь|mr|sir|king|prince|lord|duke|count|emperor|baron|father|dad|daddy|grandpa|grandfather|brother|bro|son|boy|man|guy|dude|lad|boyfriend|husband|groom|butler|knight|priest|monk|wizard|sorcerer|schoolboy)(?:$|[^\p{L}])`)

	reWeakTitleMale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:доктор|профессор|капитан|детектив|инспектор|офицер|командир|босс|шеф|учитель|охранник|солдат|водитель|полицейский|бармен|официант|продавец|врач|doctor|professor|detective|officer|commander|captain|boss|guard|soldier|teacher)(?:$|[^\p{L}])`)

	// Russian 1st-person dialogue patterns: "я" + up to 3 optional adverbs/particles + past verb / short adj.
	reRuSelfVerbFem = regexp.MustCompile(`(?i)(?:^|[^\p{L}])я(?:\s+(?:не|уже|же|бы|ведь|так|просто|тоже|всё|все|даже|опять|снова|почти|чуть|больше|всегда|никогда|ничего|никому|никого|очень|совсем|слишком|ещё|еще|тут|там|здесь|теперь|сейчас|тогда|потом|наконец|правда|честно|лично|точно|наверняка|кажется|вроде|может|сама|одна)){0,3}\s+([а-яё]{2,}(?:ла|лась)|готова|должна|уверена|рада|согласна|виновата|обязана|свободна|счастлива|права|жива|мертва|влюблена|поражена|удивлена|расстроена|напугана|ранена|проклята|беременна|знакома|больна|здорова|красива|молода|глупа|слаба|сильна|мила|добра|зла|хитра|горда|верна|нужна|важна|похожа|способна|склонна|достойна|благодарна|довольна|обижена|огорчена|взволнована|обеспокоена|занята|такая|другая|девушка|женщина|девочка|сестра|мать|мама|дочь|жена|подруга|невеста|принцесса|королева|ведьма|богиня)(?:$|[^\p{L}])`)
	reRuSelfVerbMale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])я(?:\s+(?:не|уже|же|бы|ведь|так|просто|тоже|всё|все|даже|опять|снова|почти|чуть|больше|всегда|никогда|ничего|никому|никого|очень|совсем|слишком|ещё|еще|тут|там|здесь|теперь|сейчас|тогда|потом|наконец|правда|честно|лично|точно|наверняка|кажется|вроде|может|сам|один)){0,3}\s+([а-яё]{2,}(?:лся|л)|мог|смог|помог|лёг|лег|привык|исчез|умер|замёрз|замерз|спас|принёс|принес|унёс|унес|вёл|вел|довёл|довел|погиб|ослеп|оглох|вырос|дорос|промок|высох|окреп|потух|утих|притих|затих|готов|должен|уверен|рад|согласен|виноват|обязан|свободен|счастлив|прав|жив|мёртв|мертв|влюблён|влюблен|поражён|поражен|удивлён|удивлен|расстроен|напуган|ранен|проклят|знаком|болен|здоров|красив|молод|глуп|слаб|силён|силен|мил|добр|зол|хитёр|хитер|горд|верен|нужен|важен|похож|способен|склонен|достоин|благодарен|доволен|обижен|огорчён|огорчен|взволнован|обеспокоен|занят|такой|другой|парень|мужчина|мальчик|юноша|брат|отец|папа|сын|муж|друг|жених|принц|король)(?:$|[^\p{L}])`)

	reRuObliqueFem  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мне\s+(?:самой|одной)|(?:со\s+мной|обо\s+мне|ко\s+мне|для\s+меня|у\s+меня)\s+самой|меня\s+(?:саму|одну)|я\s+сама|сама\s+(?:не\s+знаю|виновата|справлюсь|решу))(?:$|[^\p{L}])`)
	reRuObliqueMale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мне\s+(?:самому|одному)|(?:со\s+мной|обо\s+мне|ко\s+мне|для\s+меня|у\s+меня)\s+(?:самим|самом|самого)|меня\s+(?:самого|одного)|я\s+сам|сам\s+(?:не\s+знаю|виноват|справлюсь|решу))(?:$|[^\p{L}])`)

	reEnSelfFem  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])i(?:'m|\s+am)\s+(?:(?:a|an|the|your|his|her)\s+)?(?:girl|woman|lady|sister|daughter|mother|mom|wife|girlfriend|bride|princess|queen|witch|actress|heroine|maid|waitress|nurse)(?:$|[^\p{L}])`)
	reEnSelfMale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])i(?:'m|\s+am)\s+(?:(?:a|an|the|your|his|her)\s+)?(?:boy|man|guy|dude|gentleman|brother|son|father|dad|husband|boyfriend|groom|prince|king|knight|wizard|actor|hero|butler)(?:$|[^\p{L}])`)

	reGenericSpeaker = regexp.MustCompile(`(?i)^(?:персонаж|герой|собеседник|голос|speaker|character|unknown|extra|npc|неизвестный|неизвестная|аноним)$`)
	reCyrillic       = regexp.MustCompile(`[а-яё]`)
	reLatinWord      = regexp.MustCompile(`^[a-z]+$`)

	reRuFemPatronymic  = regexp.MustCompile(`(?:овна|евна|ична|инична)$`)
	reRuMalePatronymic = regexp.MustCompile(`(?:ович|евич|ич)$`)
	reRuFemSurname     = regexp.MustCompile(`(?:ова|ева|ина|ская|цкая)$`)
	reRuMaleSurname    = regexp.MustCompile(`(?:ов|ев|ский|цкий)$`)

	reRuFemEnd     = regexp.MustCompile(`(?:а|я)$`)
	reRuJpFemEnd   = regexp.MustCompile(`(?:ко|ми|ка|на|ё|хо)$`)
	reRuJpMaleEnd  = regexp.MustCompile(`(?:хико|сукэ|суке|скэ|ске|мару|таро|дзиро|итиро|сиро|дзи|джи|ити|ичи|хэй|хей)$`)
	reRuJpMaleTo   = regexp.MustCompile(`то$`)
	reRuJpMaleExcl = regexp.MustCompile(`(?:акира|макото|кирито|наруто|саске|такуми)$`)

	reEnFemEnd     = regexp.MustCompile(`(?:ko|ia|ya|ina|ana|ela|ella|ette|etta|essa|lyn|lynn|belle|anne|anna|isa|issa|ika|uko|iko|ako|emi|umi|ami|omi|nah|rah|lah)$`)
	reEnMaleEnd    = regexp.MustCompile(`(?:hiko|suke|maru|taro|jiro|ichiro|shiro|kuro|ichi|hei|ius)$`)
	reEnMaleExcl   = regexp.MustCompile(`(?:akira|sora|yuta|kazuma|sukuna|sasuke|naruto|kira|takumi|ezra|ira|luca|joshua|noah|elijah|isaiah|jonah|micah|jeremiah)$`)
	reEnUsMaleExcl = regexp.MustCompile(`^(?:bonus|focus|status|virus|circus|cactus|chorus|venus|lotus|animus)$`)
)

func tokenizeGenderWords(text string) []string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// NormalizeGender returns "male", "female", "neutral", or "" if unrecognized.
func NormalizeGender(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "male", "m":
		return "male"
	case "female", "f":
		return "female"
	case "neutral", "any", "uni":
		return "neutral"
	default:
		return ""
	}
}

// InferActorGender resolves an actor's voice gender from explicit gender, voice_type, or name.
func InferActorGender(actor Actor) string {
	if g := NormalizeGender(actor.Gender); g != "" {
		return g
	}
	voice := strings.ToLower(actor.VoiceType)
	if reVoiceNeutral.MatchString(voice) {
		return "neutral"
	}
	if reVoiceFemale.MatchString(voice) {
		return "female"
	}
	if reVoiceMale.MatchString(voice) {
		return "male"
	}
	for _, tok := range tokenizeGenderWords(voice) {
		if tok == "бас" {
			return "male"
		}
	}
	if g := scoreNameTokens(actor.Name); g != "" {
		return g
	}
	if g := inferGenderFromEndings(tokenizeGenderWords(actor.Name)); g != "" {
		return g
	}
	return "neutral"
}

func scoreNameTokens(name string) string {
	tokens := tokenizeGenderWords(name)
	if len(tokens) == 0 {
		return ""
	}
	femScore, maleScore := 0, 0
	for _, tok := range tokens {
		if _, ok := femaleNames[tok]; ok {
			femScore += 3
		}
		if _, ok := maleNames[tok]; ok {
			maleScore += 3
		}
		if reCyrillic.MatchString(tok) && len([]rune(tok)) >= 5 {
			if reRuFemPatronymic.MatchString(tok) {
				femScore += 3
			} else if reRuMalePatronymic.MatchString(tok) && tok != "кирпич" && tok != "москвич" && tok != "паралич" {
				maleScore += 3
			} else if reRuFemSurname.MatchString(tok) && tok != "старшина" && tok != "мужчина" {
				femScore += 2
			} else if reRuMaleSurname.MatchString(tok) && !isNonNameRuMaleSuffix(tok) {
				maleScore += 2
			}
		}
	}
	if femScore > maleScore {
		return "female"
	}
	if maleScore > femScore {
		return "male"
	}
	return ""
}

func isNonNameRuMaleSuffix(tok string) bool {
	switch tok {
	case "остров", "вызов", "позов", "засов", "улов", "суров", "готов", "здоров", "таков", "каков",
		"мужской", "женский", "детский", "русский", "английский", "японский", "драконов", "демонский", "адский", "райский":
		return true
	default:
		return false
	}
}

func inferGenderFromEndings(tokens []string) string {
	for _, tok := range tokens {
		runes := []rune(tok)
		if len(runes) < 3 || reGenericSpeaker.MatchString(tok) {
			continue
		}
		if _, isSurname := japaneseSurnames[tok]; isSurname {
			continue
		}
		if reCyrillic.MatchString(tok) {
			if _, isMaleA := maleAEndings[tok]; isMaleA {
				return "male"
			}
			if len(runes) >= 4 && reRuJpMaleEnd.MatchString(tok) {
				return "male"
			}
			if len(runes) >= 5 && reRuJpMaleTo.MatchString(tok) && tok != "микото" {
				return "male"
			}
			if reRuFemEnd.MatchString(tok) && !reRuJpMaleExcl.MatchString(tok) {
				return "female"
			}
			if len(tokens) <= 2 && len(runes) >= 4 &&
				reRuJpFemEnd.MatchString(tok) && !reRuJpMaleExcl.MatchString(tok) {
				return "female"
			}
		} else if reLatinWord.MatchString(tok) {
			if reEnMaleExcl.MatchString(tok) || reEnMaleEnd.MatchString(tok) {
				return "male"
			}
			if len(runes) >= 5 && strings.HasSuffix(tok, "us") && !reEnUsMaleExcl.MatchString(tok) {
				return "male"
			}
			if len(runes) >= 5 && strings.HasSuffix(tok, "to") && tok != "mikoto" {
				return "male"
			}
			if reEnFemEnd.MatchString(tok) {
				return "female"
			}
		}
	}
	return ""
}

func scoreDialogueCues(charID string, cues []Cue) (femHits, maleHits int) {
	if charID == "" || len(cues) == 0 {
		return 0, 0
	}
	for _, q := range cues {
		if q.CharacterID != charID {
			continue
		}
		if m := reRuSelfVerbFem.FindStringSubmatch(q.Text); len(m) > 1 {
			word := strings.ToLower(m[1])
			if word != "сначала" && word != "полдела" {
				femHits++
			}
		}
		if m := reRuSelfVerbMale.FindStringSubmatch(q.Text); len(m) > 1 {
			word := strings.ToLower(m[1])
			if _, isNoun := nonVerbMaleNouns[word]; !isNoun {
				maleHits++
			}
		}
		if reRuObliqueFem.MatchString(q.Text) {
			femHits++
		}
		if reRuObliqueMale.MatchString(q.Text) {
			maleHits++
		}
		if reEnSelfFem.MatchString(q.Text) {
			femHits++
		}
		if reEnSelfMale.MatchString(q.Text) {
			maleHits++
		}
	}
	return femHits, maleHits
}

// InferCharacterGender resolves a character's voice gender from explicit gender, note, name/aliases, or dialogue cues.
func InferCharacterGender(char Character, cues []Cue) string {
	if g := NormalizeGender(char.Gender); g != "" {
		return g
	}

	note := strings.ToLower(char.Note)
	if note != "" {
		femNote := len(reNoteFemale.FindAllString(note, -1))
		maleNote := len(reNoteMale.FindAllString(note, -1))
		if femNote > maleNote {
			return "female"
		}
		if maleNote > femNote {
			return "male"
		}
	}

	allNames := make([]string, 0, 1+len(char.Aliases))
	trimmedPrimary := strings.TrimSpace(char.Name)
	if trimmedPrimary != "" {
		allNames = append(allNames, trimmedPrimary)
	}
	for _, al := range char.Aliases {
		if trimmed := strings.TrimSpace(al); trimmed != "" {
			allNames = append(allNames, trimmed)
		}
	}
	combinedName := strings.Join(allNames, " ")

	if reJpHonorificMale.MatchString(combinedName) {
		return "male"
	}
	if reJpHonorificFemale.MatchString(combinedName) {
		return "female"
	}

	hasFemTitle := reTitleFemale.MatchString(combinedName)
	hasMaleTitle := reTitleMale.MatchString(combinedName)
	if reNeutralRolePrefix.MatchString(trimmedPrimary) && !hasFemTitle && !hasMaleTitle {
		return "neutral"
	}
	if hasFemTitle && !hasMaleTitle {
		return "female"
	}
	if hasMaleTitle && !hasFemTitle {
		return "male"
	}

	if g := scoreNameTokens(trimmedPrimary); g != "" {
		return g
	}
	for _, al := range char.Aliases {
		if g := scoreNameTokens(al); g != "" {
			return g
		}
	}

	femHits, maleHits := scoreDialogueCues(char.ID, cues)
	if femHits > maleHits {
		return "female"
	}
	if maleHits > femHits {
		return "male"
	}

	if g := inferGenderFromEndings(tokenizeGenderWords(trimmedPrimary)); g != "" {
		return g
	}
	for _, al := range char.Aliases {
		if g := inferGenderFromEndings(tokenizeGenderWords(al)); g != "" {
			return g
		}
	}

	if reWeakTitleMale.MatchString(combinedName) {
		return "male"
	}

	return "neutral"
}

// GenderClassifyResult reports classified characters and counts.
type GenderClassifyResult struct {
	Characters   []Character `json:"characters"`
	MaleCount    int         `json:"male_count"`
	FemaleCount  int         `json:"female_count"`
	NeutralCount int         `json:"neutral_count"`
}

// AutoClassifyCharactersGender detects gender for characters and populates Gender fields.
// When forceRedetect is false, characters already marked "male" or "female" keep their gender,
// while unset ("") or "neutral" characters are re-evaluated using current rules and dialogue cues.
func AutoClassifyCharactersGender(characters []Character, cues []Cue, forceRedetect bool) GenderClassifyResult {
	out := make([]Character, len(characters))
	var res GenderClassifyResult
	for i, ch := range characters {
		base := ch
		if forceRedetect || NormalizeGender(base.Gender) == "neutral" {
			base.Gender = ""
		}
		resolved := InferCharacterGender(base, cues)
		ch.Gender = resolved
		out[i] = ch
		switch resolved {
		case "male":
			res.MaleCount++
		case "female":
			res.FemaleCount++
		default:
			res.NeutralCount++
		}
	}
	res.Characters = out
	return res
}
