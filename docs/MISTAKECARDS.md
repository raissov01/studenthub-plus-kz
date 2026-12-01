# Қателерді карточкаға (`mistakecards`)

Квиз нәтижесінің экранында «Қателерді карточкаға (N)» түймесі: қате жауаптар бір колодаға түсіп, FSRS кезегіне «жаңа» карточка болып кіреді.

- Флаг: `FEATURE_MISTAKECARDS` (бэкенд `features.Names`), фронтта `CONFIG.features.mistakecards`. Әдепкі: өшік. Қосу: env + redeploy.
- Түйме тек `attemptId != null` нәтижеде (`components/quiz/play.tsx`). Үй тапсырмасында (`homework.tsx`), жанды квизде (`live.tsx`), ExamSim (`app/sim`) және қонақ нәтижесінде жоқ.
- Таза логика: `frontend/src/lib/mistake-cards.ts`. Қолдау: `mcq`, `mcq_multi`, `true_false`, `dropdown`, `fill_blank`. Өткізіледі: `matching`, `categorization`, `reorder`, `hotspot`, `labeling`, `comprehension`, `poll`, бағаланбағандар, кілті жоқтар. `q` және `a` ≤ 300 таңба; түсініктеме `a` ішіне жаңа жолмен қосылады.
- Колода id тұрақты: `dk-qz<quizId>`. Қайта басқанда `cardKey(deckId, q, a)` бойынша тек жаңа карточкалар қосылады. Колода `subject` өрісі тек квиз пәні «Пәндер» ішіндегі пән атына тура сәйкес келгенде қойылады.
- Деректер тек құрылғыда (`S.decks`), серверге ештеңе шықпайды, API мен миграция жоқ.
- Тесттер: `src/lib/mistake-cards.test.ts` (`npm run test:ts`), `e2e/mistakecards.spec.ts`.
