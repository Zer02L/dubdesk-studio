package casting

import (
	"regexp"
	"strings"
	"unicode"
)

var femaleNames = map[string]struct{}{
	"мария": {}, "маша": {}, "анна": {}, "аня": {}, "елена": {}, "лена": {}, "ольга": {}, "оля": {},
	"наталья": {}, "наташа": {}, "татьяна": {}, "таня": {}, "ирина": {}, "ира": {}, "светлана": {}, "света": {},
	"екатерина": {}, "катерина": {}, "катя": {}, "дарья": {}, "даша": {}, "алиса": {}, "виктория": {}, "вика": {},
	"полина": {}, "ксения": {}, "ксюша": {}, "юлия": {}, "юля": {}, "софья": {}, "софия": {}, "соня": {},
	"валерия": {}, "лера": {}, "марина": {}, "анастасия": {}, "настя": {}, "кристина": {}, "лиза": {}, "елизавета": {},
	"арина": {}, "милана": {}, "варвара": {}, "кира": {}, "яна": {}, "эмилия": {}, "вероника": {}, "диана": {},
	"алена": {}, "алёна": {}, "любовь": {}, "вера": {}, "надежда": {}, "галина": {}, "галя": {}, "тамара": {},
	"maria": {}, "anna": {}, "elena": {}, "olga": {}, "natalia": {}, "tatyana": {}, "irina": {}, "kate": {},
	"katerina": {}, "alice": {}, "victoria": {}, "julia": {}, "sophia": {}, "valeria": {}, "marina": {},
	"faye": {}, "frieren": {}, "fern": {}, "flamme": {}, "aura": {}, "ubel": {}, "kanna": {}, "sakura": {}, "hinata": {},
	"asuna": {}, "rem": {}, "ram": {}, "mikasa": {}, "historia": {}, "annie": {}, "sasha": {}, "hange": {},
	"nami": {}, "robin": {}, "nezuko": {}, "shinobu": {}, "kanao": {}, "mitsuri": {}, "yor": {}, "anya": {},
	"makima": {}, "power": {}, "kobeni": {}, "himeno": {}, "misa": {}, "winry": {}, "riza": {}, "lust": {}, "mei": {},
	"rika": {}, "rei": {}, "asuka": {}, "misato": {}, "ritsuko": {}, "nobara": {}, "maki": {}, "mai": {}, "shoko": {},
	"kurisu": {}, "mayuri": {}, "suzuha": {}, "faris": {}, "moeka": {}, "lucy": {}, "rebecca": {}, "kiwi": {},
	"maomao": {}, "gyokuyou": {}, "loulan": {}, "momo": {}, "aira": {}, "seiko": {}, "chihiro": {}, "yubaba": {},
	"zero": {}, "violet": {}, "zerotwo": {}, "emilia": {}, "megumin": {}, "aqua": {}, "darkness": {}, "yumeko": {},
	"фэй": {}, "фрирен": {}, "ферн": {}, "фламме": {}, "аура": {}, "юбель": {}, "сакура": {}, "хината": {},
	"асуна": {}, "рем": {}, "рам": {}, "микаса": {}, "хистория": {}, "энни": {}, "нами": {}, "робин": {},
	"незуко": {}, "нэдзуко": {}, "синобу": {}, "шинобу": {}, "мицури": {}, "йор": {}, "макима": {},
	"пауэр": {}, "кобэни": {}, "химэно": {}, "миса": {}, "уинри": {}, "риза": {}, "рей": {}, "аска": {}, "мисато": {},
	"нобара": {}, "маки": {}, "курису": {}, "маюри": {}, "судзуха": {}, "люси": {}, "ребекка": {}, "маомао": {},
	"момо": {}, "тихиро": {}, "виолетта": {}, "мегумин": {}, "аква": {}, "юки": {}, "юи": {}, "аой": {},
	"рико": {}, "хана": {}, "мио": {}, "рин": {}, "мику": {}, "нана": {}, "ай": {}, "кагуя": {}, "тика": {}, "тисато": {},
	"такина": {}, "руби": {}, "кана": {}, "акане": {}, "аканэ": {}, "хори": {}, "тоору": {}, "марин": {}, "боччи": {},
}

var maleNames = map[string]struct{}{
	"алексей": {}, "леша": {}, "лёша": {}, "дмитрий": {}, "дима": {}, "иван": {}, "ваня": {}, "сергей": {},
	"сережа": {}, "серёжа": {}, "андрей": {}, "александр": {}, "михаил": {}, "миша": {}, "максим": {}, "макс": {},
	"артем": {}, "артём": {}, "никита": {}, "илья": {}, "егор": {}, "кирилл": {}, "павел": {}, "паша": {},
	"роман": {}, "рома": {}, "владимир": {}, "вова": {}, "денис": {}, "виктор": {}, "витя": {}, "николай": {},
	"коля": {}, "антон": {}, "евгений": {}, "олег": {}, "тимур": {}, "влад": {}, "владислав": {}, "руслан": {},
	"артур": {}, "глеб": {}, "борис": {}, "вадим": {}, "игорь": {}, "константин": {}, "костя": {}, "григорий": {},
	"гриша": {}, "федор": {}, "фёдор": {}, "станислав": {}, "стас": {}, "юрий": {}, "юра": {}, "степан": {},
	"саша": {}, "женя": {}, "петя": {}, "петр": {}, "пётр": {}, "слава": {}, "стёпа": {}, "толя": {}, "боря": {},
	"гена": {}, "фома": {}, "кузьма": {}, "лука": {}, "вася": {}, "василий": {}, "сеня": {}, "тима": {}, "даня": {},
	"alexey": {}, "alex": {}, "dmitry": {}, "ivan": {}, "sergey": {}, "andrey": {}, "alexander": {}, "michael": {},
	"mike": {}, "max": {}, "nikita": {}, "ilya": {}, "roman": {}, "denis": {}, "viktor": {}, "anton": {}, "oleg": {},
	"spike": {}, "jet": {}, "asimov": {}, "vicious": {}, "stark": {}, "himmel": {}, "eisen": {}, "heiter": {}, "sein": {},
	"naruto": {}, "sasuke": {}, "kakashi": {}, "itachi": {}, "jiraiya": {}, "gaara": {}, "shikamaru": {},
	"luffy": {}, "zoro": {}, "sanji": {}, "usopp": {}, "chopper": {}, "franky": {}, "brook": {}, "shanks": {}, "ace": {},
	"eren": {}, "armin": {}, "levi": {}, "erwin": {}, "jean": {}, "reiner": {}, "zeke": {}, "tanjiro": {}, "zenitsu": {},
	"inosuke": {}, "giyu": {}, "rengoku": {}, "muzan": {}, "gojo": {}, "itadori": {}, "yuji": {}, "megumi": {},
	"sukuna": {}, "nanami": {}, "geto": {}, "toji": {}, "yuta": {}, "loid": {}, "denji": {}, "aki": {}, "kishibe": {},
	"goku": {}, "vegeta": {}, "gohan": {}, "piccolo": {}, "light": {}, "ryuk": {}, "near": {}, "mello": {}, "soichiro": {},
	"edward": {}, "alphonse": {}, "roy": {}, "mustang": {}, "hughes": {}, "scar": {}, "greed": {}, "bradley": {},
	"shinji": {}, "kaworu": {}, "gendo": {}, "kaji": {}, "okabe": {}, "rintaro": {}, "daru": {}, "itaru": {},
	"david": {}, "maine": {}, "faraday": {}, "jinwoo": {}, "sung": {}, "okarun": {}, "ken": {}, "jiji": {}, "jinshi": {},
	"gaoshun": {}, "saitama": {}, "genos": {}, "king": {}, "garou": {}, "ichigo": {}, "aizen": {}, "renji": {},
	"спайк": {}, "джет": {}, "асимов": {}, "вишез": {}, "штарк": {}, "старк": {}, "химмель": {}, "айзен": {}, "хайтер": {},
	"зайн": {}, "наруто": {}, "саске": {}, "какаши": {}, "итачи": {}, "джирайя": {}, "гаара": {}, "луффи": {}, "зоро": {},
	"сандзи": {}, "санджи": {}, "усопп": {}, "эрен": {}, "армин": {}, "леви": {}, "эрвин": {}, "жан": {}, "райнер": {},
	"тандзиро": {}, "танджиро": {}, "зеницу": {}, "дзэницу": {}, "иноске": {}, "иносукэ": {}, "гию": {}, "ренгоку": {},
	"мудзан": {}, "годжо": {}, "годзё": {}, "итадори": {}, "юдзи": {}, "мегуми": {}, "мэгуми": {}, "сукуна": {},
	"нанами": {}, "гэто": {}, "тодзи": {}, "юта": {}, "лойд": {}, "дэндзи": {}, "денджи": {}, "аки": {}, "кисибэ": {},
	"гоку": {}, "вегета": {}, "лайт": {}, "рюк": {}, "ниа": {}, "мелло": {}, "эдвард": {}, "альфонс": {}, "рой": {},
	"мустанг": {}, "синдзи": {}, "каору": {}, "гэндо": {}, "окабэ": {}, "ринтаро": {}, "дару": {}, "дэвид": {},
	"мэйн": {}, "джинву": {}, "дзину": {}, "окарун": {}, "дзинси": {}, "джинши": {}, "сайтама": {}, "генос": {},
	"итиго": {}, "ичиго": {}, "айдзэн": {}, "рэндзи": {}, "кирито": {}, "субару": {}, "казума": {}, "кадзума": {},
	"лелуш": {}, "гинтама": {}, "гинтоки": {}, "гон": {}, "киллуа": {}, "курапика": {}, "леорио": {}, "хисока": {},
}

var maleAEndings = map[string]struct{}{
	"илья": {}, "никита": {}, "саша": {}, "женя": {}, "ваня": {}, "дима": {}, "петя": {}, "коля": {}, "миша": {},
	"паша": {}, "рома": {}, "сережа": {}, "серёжа": {}, "леша": {}, "лёша": {}, "вова": {}, "костя": {}, "гриша": {},
	"слава": {}, "степа": {}, "стёпа": {}, "юра": {}, "толя": {}, "боря": {}, "гена": {}, "фома": {}, "кузьма": {},
	"лука": {}, "вася": {}, "сеня": {}, "даня": {}, "тима": {}, "витя": {}, "гоша": {}, "жёра": {}, "жора": {},
	"акира": {}, "сора": {}, "харука": {}, "юта": {}, "кадзума": {}, "казума": {}, "сукуна": {}, "мустанг": {},
	"самурай": {}, "ниндзя": {}, "якудза": {}, "судья": {}, "мужчина": {}, "юноша": {}, "староста": {},
	"дедушка": {}, "папа": {}, "дядя": {}, "воевода": {}, "вельможа": {}, "слуга": {}, "коллега": {},
}

var (
	reVoiceNeutral = regexp.MustCompile(`(?i)универсал|любой|любые|neutral|any`)
	reVoiceFemale  = regexp.MustCompile(`(?i)жен|девуш|сопрано|меццо|контральто|female|woman|girl`)
	reVoiceMale    = regexp.MustCompile(`(?i)муж|парен|юнош|баритон|тенор|male|man|boy`)

	reNoteFemale = regexp.MustCompile(`(?i)женск|героиня|девушк|девочк|женщин|мать|мама|сестра|дочь|принцесс|королева|ведьма|богиня|female|woman|girl`)
	reNoteMale   = regexp.MustCompile(`(?i)мужск|парень|юнош|мужчин|отец|папа|брат|сын|король|принц|рыцарь|male|man|boy`)

	reNeutralRolePrefix = regexp.MustCompile(`(?i)^(диктор|рассказчик|narrator|announcer|голос|система|system|хор|толпа|crowd)`)

	reTitleFemale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(мисс|миссис|леди|госпожа|королева|принцесса|девочка|девушка|женщина|бабушка|старуха|мама|мать|сестра|дочь|жена|невеста|тётя|тетя|ученица|учительница|официантка|медсестра|продавщица|служанка|горничная|ведьма|богиня|монахиня|подруга|mrs|miss|ms|lady|queen|princess|mother|mom|sister|daughter|girl|woman|waitress|nurse|maid|witch)(?:$|[^\p{L}])|(?:-|\s)(?:тян|чан|chan|онээ|onee)`)
	reTitleMale   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(мистер|сэр|господин|король|принц|лорд|дедушка|старик|отец|папа|брат|сын|муж|жених|дядя|мальчик|парень|юноша|мужчина|ученик|учитель|охранник|солдат|рыцарь|доктор|профессор|капитан|детектив|инспектор|офицер|священник|монах|командир|босс|шеф|mr|sir|king|prince|lord|father|dad|brother|son|boy|man|guard|soldier|knight|captain|boss)(?:$|[^\p{L}])|(?:-|\s)(?:кун|kun|онии|onii)`)

	reCueFemale = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:я\s+(?:была|сказала|подумала|решила|видела|хотела|могла|пошла|пришла|сделала|знала|ждала|боялась|устала|готова|должна|уверена|рада|сама|одна|жива|права|поняла|нашла|смогла|стала|слышала|забыла|обещала|пыталась|надеялась|ошиблась|испугалась|вернулась|родилась)|мне\s+самой|со\s+мной\s+самой)(?:$|[^\p{L}])`)
	reCueMale   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:я\s+(?:был|сказал|подумал|решил|видел|хотел|мог|пошёл|пошел|пришёл|пришел|сделал|знал|ждал|боялся|устал|готов|должен|уверен|рад|сам|один|жив|прав|понял|нашёл|нашел|смог|стал|слышал|забыл|обещал|пытался|надеялся|ошибся|испугался|вернулся|родился)|мне\s+самому|со\s+мной\s+самим)(?:$|[^\p{L}])`)

	reGenericSpeaker = regexp.MustCompile(`(?i)^(персонаж|герой|собеседник|голос|speaker|character|unknown|extra|npc)$`)
	reCyrillic       = regexp.MustCompile(`[а-яё]`)
	reLatinWord      = regexp.MustCompile(`^[a-z]+$`)
	reRuFemEnd       = regexp.MustCompile(`(?:а|я)$`)
	reRuFemSurname   = regexp.MustCompile(`(?:ова|ева|ина|ская)$`)
	reRuJpFemEnd     = regexp.MustCompile(`(?:ко|ми|ка|на)$`)
	reRuJpMaleExcl   = regexp.MustCompile(`(?:акира|макото|кирито|наруто|саске)$`)
	reEnFemEnd       = regexp.MustCompile(`(?:ko|ia|ya|ina|ana|ela|isa|ika|uko|iko|ako|emi|umi|ami|omi)$`)
	reEnMaleExcl     = regexp.MustCompile(`(?:akira|sora|yuta|kazuma|sukuna|sasuke|naruto|kira)$`)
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

// InferActorGender resolves an actor's voice gender from explicit gender, voice_type, or first name.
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
	for _, tok := range tokenizeGenderWords(actor.Name) {
		if _, ok := femaleNames[tok]; ok {
			return "female"
		}
		if _, ok := maleNames[tok]; ok {
			return "male"
		}
	}
	return "neutral"
}

// InferCharacterGender resolves a character's voice gender from explicit gender, note, name/aliases, or dialogue cues.
func InferCharacterGender(char Character, cues []Cue) string {
	if g := NormalizeGender(char.Gender); g != "" {
		return g
	}
	note := strings.ToLower(char.Note)
	if reNoteFemale.MatchString(note) {
		return "female"
	}
	if reNoteMale.MatchString(note) {
		return "male"
	}

	allNames := make([]string, 0, 1+len(char.Aliases))
	if strings.TrimSpace(char.Name) != "" {
		allNames = append(allNames, char.Name)
	}
	for _, al := range char.Aliases {
		if strings.TrimSpace(al) != "" {
			allNames = append(allNames, al)
		}
	}
	combinedName := strings.Join(allNames, " ")
	trimmedPrimary := strings.TrimSpace(char.Name)

	if reNeutralRolePrefix.MatchString(trimmedPrimary) {
		return "neutral"
	}
	if reTitleFemale.MatchString(combinedName) {
		return "female"
	}
	if reTitleMale.MatchString(combinedName) {
		return "male"
	}

	for _, cand := range allNames {
		for _, tok := range tokenizeGenderWords(cand) {
			if _, ok := femaleNames[tok]; ok {
				return "female"
			}
			if _, ok := maleNames[tok]; ok {
				return "male"
			}
		}
	}

	if char.ID != "" && len(cues) > 0 {
		femHits, maleHits := 0, 0
		for _, q := range cues {
			if q.CharacterID != char.ID {
				continue
			}
			if reCueFemale.MatchString(q.Text) {
				femHits++
			}
			if reCueMale.MatchString(q.Text) {
				maleHits++
			}
		}
		if femHits > maleHits {
			return "female"
		}
		if maleHits > femHits {
			return "male"
		}
	}

	primaryTokens := tokenizeGenderWords(trimmedPrimary)
	if len(primaryTokens) > 0 {
		firstToken := primaryTokens[0]
		if len([]rune(firstToken)) >= 3 && !reGenericSpeaker.MatchString(firstToken) {
			if reCyrillic.MatchString(firstToken) {
				_, isMaleA := maleAEndings[firstToken]
				if reRuFemEnd.MatchString(firstToken) && !isMaleA && !reRuFemSurname.MatchString(firstToken) {
					return "female"
				}
				if len(primaryTokens) <= 2 && len([]rune(firstToken)) >= 4 &&
					reRuJpFemEnd.MatchString(firstToken) && !reRuJpMaleExcl.MatchString(firstToken) {
					return "female"
				}
			} else if reLatinWord.MatchString(firstToken) {
				if reEnFemEnd.MatchString(firstToken) && !reEnMaleExcl.MatchString(firstToken) {
					return "female"
				}
			}
		}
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
func AutoClassifyCharactersGender(characters []Character, cues []Cue, forceRedetect bool) GenderClassifyResult {
	out := make([]Character, len(characters))
	var res GenderClassifyResult
	for i, ch := range characters {
		base := ch
		if forceRedetect {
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
