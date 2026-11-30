package materiallang

import (
	"strings"
	"testing"
)

func TestMaterialLanguage(t *testing.T) {
	const russian = "Скорость тела показывает, какой путь оно проходит за единицу времени. Для равномерного движения это постоянная величина, которую можно вычислить делением пути на время."
	const kazakh = "Дененің жылдамдығы оның уақыт бірлігінде жүріп өткен жолын көрсетеді. Бірқалыпты қозғалыста жылдамдық тұрақты болады."
	formula := strings.Repeat(`v=s/t; x_2=(a+b)/2; sin(x)^2+cos(x)^2=1; \frac{d}{dx} \mathrm{exp}(x); `, 30)
	for _, c := range []struct{ name, source, fallback, want string }{
		{"university heading", "Қазақ ұлттық зерттеу университеті\n" + russian, "kk", "ru"},
		{"short technical material after a heading", "Әл-Фараби атындағы Қазақ ұлттық университеті\nНайдите производную функции. Вычислите определённый интеграл.", "kk", "ru"},
		{"proper name", "В лаборатории Айгерім Әбдірахманова измерила скорость. " + russian, "kk", "ru"},
		{"English branding", "School of Engineering and Technology\n" + kazakh, "en", "kk"},
		{"Kazakh footer", "Entropy measures the number of microscopic configurations consistent with a thermodynamic state.\nҚазақ ұлттық университеті", "kk", "en"},
		{"Latin formulas in Russian", russian + "\n" + formula, "en", "ru"},
		{"Latin formulas in Kazakh", kazakh + "\n" + formula, "en", "kk"},
		{"formula only", formula, "ru", "ru"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Detect(c.source, c.fallback); got != c.want {
				t.Fatalf("material language = %q, want %q", got, c.want)
			}
		})
	}
}
