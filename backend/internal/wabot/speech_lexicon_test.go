package wabot

import "testing"

func TestSpeechLexiconNoFalsePositives(t *testing.T) {
	for _, ok := range []string{
		"көмектесе аламын", "барамын", "айтамын", "адамың", "көтеремін", "бокс", "шешендік өнер", "хермес", "сигнал",
		"Мен тапсырманы орындай аламын және сізге көмектесемін.", "Бүгін адамдар көп болды", "көтеріліс болды", "Бокс секциясы сенбіде",
		"Сигнал берілді", "рыба сиг водится в озёрах", "кот сидит на окне",
		"Ebay and Ebola are words", "hermes bag", "bok choy salad", "the box is here", "Сікіл", "сіңімді тағам", "көтерме баға", "көтерілу",
		"хрусталь", "хлеб", "хуже некуда", "требует", "употреблять", "прогуляться по боку", "Хермес", "даунтаун", "Down syndrome",
		"амандасу", "амалсыз", "ауызша емтихан", "аузы-мұрны", "әкеңнің телефоны", "әкеңе сәлем айт", "шешенов", "Шешенстан", "Чечня",
		"сиктен", "Сикорский", "сикомор", "сигара", "сигнализация", "Сигизмунд", "Slutsky", "classroom", "Scunthorpe", "assemble", "passage",
		"Менің атым Амин", "амин", "аминь", "Бекболат", "Бурабай", "боксёр ринг", "бокал", "мудрость", "курс", "курсы", "шалаш",
		"хуан", "хуанхэ",
		"сиқыр", "сиқырлы әлем", "сиқыршы", "ебін тауып", "ебедейсіз", "ебімен", "Ебі көлі", "Ебург", "маңда", "сучки на дереве", "pussycat",
	} {
		if speechAbusive(ok) || speechAbusiveText(ok) {
			t.Errorf("false positive: %q", ok)
		}
	}
}

func TestSpeechLexiconCatches(t *testing.T) {
	for _, bad := range []string{
		"блять", "бля", "блядь", "blyat", "Блять!", "мудак", "мудила", "шлюха", "заебал", "заебись", "заебали", "еблан", "ебло", "уёбок", "ебись",
		"хер", "хрен", "иди нахер", "хера себе", "сік", "сігейін", "сиктим", "сікті", "аузыңды сиктим", "әкеңнің аузын", "әкеңді", "боқ", "боқ жеме", "сен боқсың",
		"көт", "көтің", "көтіңе", "жезөкше", "даун", "амжалақ", "жопа", "сволочь", "қаншық", "иттің баласы", "шешеңді", "амыңды", "амына", "амк", "котак",
		"бл*ять", "б л я т ь", "с.и.к.т.и.м", "блять сука", "bl.yat", "сиктір", "siktir", "пидор", "гандон", "залупа", "ты мразь и ублюдок", "аузыңды жап",
		"сіккен", "амыңнан", "s1kt1m", "S1kt1r", "сучка", "pussy", "ты суки", "хуйня", "заебись", "ебан",
		"ты сволочь", "ёбаный в рот", "ахуеть", "нихуя", "похуй", "sigeyin", "bljat", "бляяя", "сигейін",
	} {
		if !speechAbusive(bad) {
			t.Errorf("must be refused as audio: %q", bad)
		}
	}
}

func TestSpeechTextCheckSkipsAmbiguousWords(t *testing.T) {
	for _, s := range []string{"Добавьте хрен в соус", "бок о бок", "жопа"} {
		if speechAbusiveText(s) {
			t.Errorf("text reply %q must not be blocked by the ambiguous list", s)
		}
	}
	for _, s := range []string{"блять", "сіктім", "пизда", "пиздец", "п и з д а", "долбоёб", "долбоеб"} {
		if !speechAbusiveText(s) {
			t.Errorf("obscenity %q must still be blocked in text", s)
		}
	}
	if speechAbusiveText("ебісі") {
		t.Error("«ебісі» is an ordinary word")
	}
}

func TestSpeechTextIgnoresInputSubstringFilter(t *testing.T) {
	for _, s := range []string{"колебаться", "хлебал суп", "наступая на грабли", "застрахуй вещи", "қорлауға болмайды", "оскорбить нельзя", "это идиотизм и junk", "stupid mistake", "junkyard"} {
		if speechAbusiveText(s) {
			t.Errorf("text reply %q blocked by the input substring filter", s)
		}
	}
	if !speechAbusive("ты идиот") {
		t.Error("audio keeps the input filter")
	}
}
