package wabot

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"strings"
	"time"
)

func publicExamSchedule(q string) bool {
	q = strings.ToLower(Normalize(q))
	return calcContains(q, "сесси", "сеси", "экзам", "емтихан", "exam", "session") && calcContains(q, "распис", "кесте", "schedule", "timetable")
}

// Clarify the public academic group, never request a login or read a personal timetable.
func publicExamScheduleReply(ctx context.Context, s Settings, key, sender, q, lang string, senderCharged bool) ([]Reply, bool) {
	initial := publicExamSchedule(q)
	_, code := ParseGroupCmd(q)
	followup := false
	if !initial && code != "" {
		turns := privateConversations.load(key)
		if len(turns) >= 2 {
			if prev, ok := turns[len(turns)-2].Content.(string); ok {
				followup = publicExamSchedule(prev)
				if followup {
					lang = DetectLang(prev, lang)
				}
			}
		}
	}
	if (!initial && !followup) || explicitVoice(q) || Injection(q) || AsksContact(q) || OthersData(q) || Abusive(q) || ForeignLinks(q) || gradeRecordLookup.MatchString(q) && isGradeQuestion(q) {
		return nil, false
	}
	if code == "" {
		if ok, _ := allow(ctx, "wa:examhelp:"+key, 10, time.Hour); !ok {
			return nil, true
		}
		answer := tr(lang, "Қай топтың сессия кестесі керек? Толық топ кодын жазыңыз, мысалы: 06-057-25-02. Емтихан кестесін ресми сайттан тексеремін; WhatsApp-ты байланыстыру қажет емес.", "Для какой группы нужно расписание сессии? Напишите полный код, например: 06-057-25-02. Проверю экзамены на официальном сайте; подключать WhatsApp не нужно.", "Which academic group's exam schedule do you need? Send the full group code, for example 06-057-25-02. I'll check the official site; no account linking is required.")
		privateConversations.add(key, q, answer)
		return text(answer), true
	}
	if !senderCharged {
		if ok, _ := allow(ctx, "wa:sd:"+sender, s.SenderDaily, 24*time.Hour); !ok {
			return nil, true
		}
	}
	return answerAI(ctx, s, lang, chat.WAPublic, tr(lang, "ҚазАТУ-дың ", "Для группы КазАТИУ ", "For KATU group ")+code+tr(lang, " тобының қазіргі сессия емтихандарының кестесін ресми сайттан тексер. Кәдімгі сабақ кестесін берме. Нақты расталмаса, оны ашық айт.", " проверь актуальное расписание экзаменов сессии на официальном сайте. Не подменяй его расписанием занятий. Если подтвердить не удалось, скажи прямо.", ", check the current session exam schedule on the official site. Do not substitute the class timetable. Clearly state when it cannot be verified."), sender, false), true
}
