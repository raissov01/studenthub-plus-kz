package wabot

import (
	"regexp"
	"strings"
	"sync"
	"time"
)

type quizContext struct {
	request QuizRequest
	at      time.Time
}

var recentQuizzes = struct {
	sync.Mutex
	items map[string]quizContext
}{items: map[string]quizContext{}}

func quizExplicitLang(q string) string {
	q = strings.ToLower(q)
	for lang, phrases := range map[string][]string{"ru": {"на русском", "по-русски", "орысша", "орыс тілінде"}, "kk": {"на казахском", "по-казахски", "қазақша", "казакша", "қазақ тілінде"}, "en": {"in english", "ағылшынша", "на английском"}} {
		for _, phrase := range phrases {
			if strings.Contains(q, phrase) {
				return lang
			}
		}
	}
	return ""
}
func lastQuiz(key string) (QuizRequest, bool) {
	recentQuizzes.Lock()
	defer recentQuizzes.Unlock()
	v, ok := recentQuizzes.items[key]
	if ok && time.Since(v.at) > 30*time.Minute {
		delete(recentQuizzes.items, key)
		return QuizRequest{}, false
	}
	return v.request, ok
}
func rememberQuiz(key string, q QuizRequest, count int) {
	q.Data = nil
	q.Progress = nil
	q.Count = count
	recentQuizzes.Lock()
	defer recentQuizzes.Unlock()
	now := time.Now()
	for k, v := range recentQuizzes.items {
		if now.Sub(v.at) > 30*time.Minute {
			delete(recentQuizzes.items, k)
		}
	}
	if len(recentQuizzes.items) >= 256 {
		oldest := ""
		var at time.Time
		for k, v := range recentQuizzes.items {
			if oldest == "" || v.at.Before(at) {
				oldest = k
				at = v.at
			}
		}
		delete(recentQuizzes.items, oldest)
	}
	recentQuizzes.items[key] = quizContext{request: q, at: now}
}
func quizFollowup(key, q string) bool {
	if _, ok := lastQuiz(key); !ok || len([]rune(q)) > 180 {
		return false
	}
	f := strings.ToLower(q)
	if isGradeQuestion(q) || GroupPersonal(q) || strings.Contains(f, "расписан") || strings.Contains(f, "кесте") || strings.Contains(f, "справк") || strings.Contains(f, "договор") {
		return false
	}
	if quizResizeWithoutCount(q) {
		return true
	}
	if quizExplicitLang(q) != "" && len(strings.Fields(q)) <= 5 {
		return true
	}
	return quizCount.MatchString(q) && (strings.Contains(f, "больше") || strings.Contains(f, "көбірек") || strings.Contains(f, "кобирек") || strings.Contains(f, "хотя") || strings.Contains(f, "тағы") || strings.Contains(f, "еще") || len(strings.Fields(q)) <= 3)
}

var quizResize = regexp.MustCompile(`(?i)уменьш|сократ|поменьше|побольше|больше|көбірек|кобирек|көбейт|азайт|қысқарт`)

func quizResizeWithoutCount(q string) bool {
	return len([]rune(q)) <= 120 && quizResize.MatchString(q) && !strings.ContainsAny(q, "0123456789")
}
func forgetQuiz(key string) {
	recentQuizzes.Lock()
	delete(recentQuizzes.items, key)
	recentQuizzes.Unlock()
}
