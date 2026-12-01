# Менің әлсіз жерлерім (`weakspots`)

Квиз тарихының басында «Менің әлсіз жерлерім» блогы: соңғы күндерде ең көп қателескен пәндер мен бірнеше рет қате жауап берілген сұрақтар.

- Флаг: `FEATURE_WEAKSPOTS` (`features.Names`), фронтта `CONFIG.features.weakspots`. Әдепкі: өшік. «Карточкаға» түймесі `mistakecards` жалауын да керек етеді.
- API: `GET /api/quiz/me/weak?days=60` (кіру керек). `days` 7..180, басқасы 400 `bad_days`. Жауап: `{ days, subjects: [{ subject, answered, correct, percent, lastAt }], questions: [{ quizId, quizTitle, prompt, wrongCount, lastAttemptId, position, lastAt }] }`. Пәндер ≤ 5, сұрақтар ≤ 15. `percent` 8-ден аз жауапта `null` (UI: «Әзірге аз дерек»). Жауап кілті қайтарылмайды.
- Дерек: тек өз `quiz_attempts` / `quiz_attempt_answers` (`app_user_id()` және RLS, `db.WithUser`), `mode = 'practice'` (`retry` әрекеттері есептелмейді), `graded` және жауап берілген. Сұрақ тізіміне кемінде 2 түрлі әрекетте қате болғандары кіреді. Миграция жоқ; сұраныс `quiz_attempts_user (user_id, created_at desc)` индексін қолданады (`TestWeakSpotsUsesIndex`).
- Шектеу: басқа адамның жария емес/жасырылған квизіне берілген әрекеттер `quizzes` RLS себепті пән есебіне кірмейді.
- UI: `frontend/src/components/quiz/weak.tsx`, `catalog.tsx` «Тарих» табында бір орнату нүктесі. «Қайталау» → `/quiz/<id>/play?retry=<attempt>` (сол әрекеттің қате сұрақтары), «Карточкаға» → N1 колодасы.
- Тесттер: `backend/internal/quiz/weak_test.go` (өз деректері, IDOR, `days`, флаг, өлшем, индекс), `e2e/weakspots.spec.ts`.
