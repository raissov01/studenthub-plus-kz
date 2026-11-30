'use client';
/* «Файлдан оқу» (FEATURE_STUDYAI): the student uploads a lecture PDF, slides saved as PDF/PPTX, photos of pages, DOCX
   or TXT and gets flashcards for an SRS deck, a short summary note and a practice quiz. Every card and summary point
   shows where it is in the file («б. 3»); nothing is saved until the student presses a save button. Pure helpers are
   in lib/study-files.ts, the endpoint in backend/internal/quiz/study.go. */
import Link from 'next/link';
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Chip, Icon, Row } from '@/components/ui';
import { hasAccount, SignInCard } from '@/components/views/common';
import { todayYmd, useSubjects } from '@/components/views/subjects';
import { useAccount } from '@/lib/account';
import { useOnline } from '@/lib/pwa';
import { quizApi, type QuizLang } from '@/lib/quiz-api';
import { saveNote } from '@/lib/studydb';
import {
  checkFiles, citeOf, newDeck, STUDY_OUTPUTS, studyCards, summaryNote, type StudyOutput, type StudyResult,
} from '@/lib/study-files';

const OUT_LABEL: Record<StudyOutput, [string, string]> = {
  cards: ['Карточкалар', 'Карточки'],
  summary: ['Қысқаша конспект', 'Краткий конспект'],
  quiz: ['Жаттығу тесті', 'Тренировочный тест'],
};

type EditCard = { k: string; q: string; a: string; src: string };

export function StudyFromFilesSheet({ subject }: { subject?: string }) {
  const { tt, lang, update, go, toast } = useApp();
  const acc = useAccount();
  const online = useOnline();
  const { list } = useSubjects();
  const [subj, setSubj] = useState(subject ?? list[0]?.id ?? '');
  const [files, setFiles] = useState<File[]>([]);
  const [outs, setOuts] = useState<StudyOutput[]>(STUDY_OUTPUTS);
  const [outLang, setOutLang] = useState<QuizLang>(lang);
  const [count, setCount] = useState(10);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [res, setRes] = useState<StudyResult | null>(null);
  const [cards, setCards] = useState<EditCard[]>([]);
  const [deckName, setDeckName] = useState('');
  const [savedDeck, setSavedDeck] = useState('');
  const [summaryId, setSummaryId] = useState('');

  if (!hasAccount(acc)) return <SignInCard text={tt('Файлдан карточка, конспект және тест жасау үшін кіріңіз.', 'Чтобы сделать карточки, конспект и тест из файла, войдите.')} />;

  const fileErr = files.length ? checkFiles(files) : '';
  const fileMsg: Record<string, string> = {
    many: tt('Ең көбі 5 файл.', 'Не больше 5 файлов.'),
    big: tt('Әр файл 10 МБ-тан аспауы керек.', 'Каждый файл — не больше 10 МБ.'),
    type: tt('Тек PDF, PPTX, DOCX, TXT немесе JPEG/PNG/WebP фото.', 'Только PDF, PPTX, DOCX, TXT или фото JPEG/PNG/WebP.'),
  };
  const subjectName = list.find(s => s.id === subj)?.name ?? '';
  const toggle = (o: StudyOutput) => setOuts(x => (x.includes(o) ? x.filter(y => y !== o) : STUDY_OUTPUTS.filter(y => y === o || x.includes(y))));

  const run = async () => {
    if (busy || !files.length || fileErr || !outs.length) return;
    setBusy(true); setErr(''); setRes(null); setSavedDeck(''); setSummaryId('');
    try {
      const r = await quizApi.studyFiles(files, { outputs: outs, count, quizCount: Math.min(count, 20), lang: outLang }, lang);
      setRes(r);
      setCards((r.cards ?? []).map((c, i) => ({ k: 'c' + i, q: c.q, a: c.a, src: citeOf(c, r.files, outLang) })));
      setDeckName(`${subjectName ? subjectName + ': ' : ''}${r.summary?.title || r.files[0]?.name || ''}`.slice(0, 120));
    } catch (e) {
      setErr(e instanceof Error ? e.message : tt('Болмады. Қайталап көріңіз.', 'Не получилось. Попробуйте ещё раз.'));
    } finally { setBusy(false); }
  };

  const saveDeck = () => {
    const cs = studyCards(cards);
    if (!cs.length) return;
    const deck = newDeck(deckName || subjectName, cs, subj, Date.now());
    update(s => { s.decks.push(deck); });
    setSavedDeck(deck.id);
    toast(tt(`${cs.length} карточка сақталды`, `Сохранено карточек: ${cs.length}`));
  };
  const saveSummary = async () => {
    if (!res?.summary || !subj) return;
    const pts = res.summary.points.map(p => ({ text: p.text, cite: p.missing ? '' : citeOf(p, res.files, outLang) }));
    const n = summaryNote({ title: res.summary.title, points: pts }, res.files, subj, outLang, Date.now(), todayYmd());
    const ok = await saveNote(n);
    setSummaryId(n.id);
    toast(ok ? tt('Конспект сақталды', 'Конспект сохранён') : tt('Конспект тек осы сеанста қолжетімді.', 'Конспект доступен только в этой сессии.'));
  };
  const outErr = (o: StudyOutput) => (res?.errors?.[o] ? <p className="small ai-err" role="alert">{tt('Бұл бөлік жасалмады (бірлік қайтарылды). Қайталап көріңіз.', 'Эта часть не получилась (единица возвращена). Попробуйте ещё раз.')}</p> : null);

  return (
    <div className="form study-files">
      <h2>{tt('Файлдан оқу', 'Учёба по файлу')}</h2>
      <p className="small muted" id="sfWhy">{tt('Дәріс PDF-і, слайдтар (PDF/PPTX), беттің фотосы, DOCX не TXT. ЖИ тек файлдағы материалды қолданады, әр карточка мен ойдың қай бетте екенін көрсетеді.', 'PDF лекции, слайды (PDF/PPTX), фото страницы, DOCX или TXT. AI использует только материал файла и показывает, на какой странице каждая карточка и мысль.')}</p>
      <div className="field">
        <label htmlFor="sfSubj">{tt('Пән', 'Предмет')}</label>
        <select className="input" id="sfSubj" value={subj} onChange={e => setSubj(e.target.value)}>
          {list.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
        </select>
      </div>
      <div className="field">
        <label htmlFor="sfFiles">{tt('Файлдар (5-ке дейін)', 'Файлы (до 5)')}</label>
        <input className="input" id="sfFiles" type="file" multiple aria-describedby="sfWhy"
          accept=".pdf,.pptx,.docx,.txt,image/jpeg,image/png,image/webp,application/pdf"
          onChange={e => { setFiles(Array.from(e.target.files ?? [])); setRes(null); }} />
        {fileErr ? <span className="small ai-err" role="alert">{fileMsg[fileErr]}</span> : null}
      </div>
      <fieldset className="field">
        <legend>{tt('Не жасау керек', 'Что сделать')}</legend>
        <div className="chips wrap">{STUDY_OUTPUTS.map(o => <Chip key={o} pressed={outs.includes(o)} onClick={() => toggle(o)}>{tt(...OUT_LABEL[o])}</Chip>)}</div>
      </fieldset>
      <div className="study-row">
        <div className="field">
          <label htmlFor="sfLang">{tt('Нәтиже тілі', 'Язык результата')}</label>
          <select className="input" id="sfLang" value={outLang} onChange={e => setOutLang(e.target.value as QuizLang)}>
            <option value="kk">Қазақша</option>
            <option value="ru">Русский</option>
            <option value="en">English</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="sfCount">{tt('Карточка / сұрақ саны', 'Карточек / вопросов')}</label>
          <select className="input" id="sfCount" value={count} onChange={e => setCount(Number(e.target.value))}>
            {[5, 10, 15, 20].map(n => <option key={n} value={n}>{n}</option>)}
          </select>
        </div>
      </div>
      <p className="tiny muted">{tt('Әр нәтиже күндік ЖИ лимитінен 1 бірлік алады, әр фото тағы 2 бірлік. Файлдар сақталмайды.', 'Каждый результат — 1 единица дневного лимита AI, каждое фото — ещё 2. Файлы не сохраняются.')}</p>
      <button className="btn block" type="button" id="sfRun" disabled={busy || !online || !files.length || !!fileErr || !outs.length} onClick={() => void run()}>
        <Icon n="spark" s={18} /> {busy ? tt('ЖИ файлды оқып жатыр…', 'AI читает файл…') : tt('Жасау', 'Сделать')}
      </button>
      {!online ? <p className="tiny muted">{tt('ЖИ-ге интернет керек.', 'AI нужен интернет.')}</p> : null}
      {err ? <p className="small ai-err" role="alert">{err}</p> : null}

      {res ? (
        <div className="study-result" aria-live="polite">
          {res.truncated ? <p className="tiny muted">{tt('Материал ұзын болғандықтан, оның басы ғана қолданылды.', 'Материал длинный, поэтому использовано только начало.')}</p> : null}

          {outs.includes('summary') ? (
            <section className="card" aria-labelledby="sfSumH">
              <h3 id="sfSumH">{tt('Қысқаша конспект', 'Краткий конспект')}</h3>
              {outErr('summary')}
              {res.summary ? (
                <>
                  <ul className="study-points">{res.summary.points.map((p, i) => {
                    const c = p.missing ? '' : citeOf(p, res.files, outLang);
                    return <li key={i}>{p.text}{c ? <> <span className="cite-tag">{c}</span></> : null}</li>;
                  })}</ul>
                  {summaryId ? <Row go={'notes:' + summaryId} icon="doc" title={tt('Конспектіні ашу', 'Открыть конспект')} />
                    : <button className="btn secondary" type="button" disabled={!subj} onClick={() => void saveSummary()}><Icon n="doc" s={18} /> {tt('Конспект ретінде сақтау', 'Сохранить как конспект')}</button>}
                </>
              ) : null}
            </section>
          ) : null}

          {outs.includes('cards') ? (
            <section className="card" aria-labelledby="sfCardsH">
              <h3 id="sfCardsH">{tt('Карточкалар', 'Карточки')}</h3>
              {outErr('cards')}
              {cards.length ? (
                <>
                  <ol className="ai-cards">{cards.map((c, i) => (
                    <li key={c.k} className="ai-card">
                      <span className="row-title">{c.q}</span>
                      <span className="small">{c.a}</span>
                      {c.src ? <span className="cite-tag">{c.src}</span> : null}
                      <button className="link-btn" type="button" onClick={() => setCards(cards.filter(x => x.k !== c.k))}>{tt(`${i + 1}-карточканы алып тастау`, `Убрать карточку ${i + 1}`)}</button>
                    </li>
                  ))}</ol>
                  <div className="field">
                    <label htmlFor="sfDeck">{tt('Жиын атауы', 'Название набора')}</label>
                    <input className="input" id="sfDeck" value={deckName} maxLength={120} onChange={e => setDeckName(e.target.value)} />
                  </div>
                  {savedDeck ? (
                    <>
                      <Row go={'deck:' + savedDeck} icon="cards" title={tt('Жиынды ашу', 'Открыть набор')} />
                      <button className="link-btn" type="button" onClick={() => go('review:' + subj)}>{tt('Бүгін қайталау', 'Повторить сегодня')}</button>
                    </>
                  ) : <button className="btn secondary" type="button" onClick={saveDeck}><Icon n="cards" s={18} /> {tt('Жиынға сақтау', 'Сохранить в набор')}</button>}
                </>
              ) : null}
            </section>
          ) : null}

          {outs.includes('quiz') ? (
            <section className="card" aria-labelledby="sfQuizH">
              <h3 id="sfQuizH">{tt('Жаттығу тесті', 'Тренировочный тест')}</h3>
              {outErr('quiz')}
              {res.quiz ? (
                <>
                  <p className="small">{tt(`${res.quiz.generated} сұрақ. Тест тек сізге көрінеді.`, `Вопросов: ${res.quiz.generated}. Тест видите только вы.`)}</p>
                  <div className="btn-row">
                    <Link className="btn" href={`/quiz/${res.quiz.id}/play`}>{tt('Тестті бастау', 'Начать тест')}</Link>
                    <Link className="btn ghost" href={`/quiz/${res.quiz.id}/edit`}>{tt('Түзету', 'Изменить')}</Link>
                  </div>
                </>
              ) : null}
            </section>
          ) : null}
          <p className="tiny muted">{tt('ЖИ қателесуі мүмкін: бетті ашып, тексеріңіз. «Материалда жоқ» — файлда бұл туралы ақпарат жоқ деген сөз.', 'AI может ошибаться: откройте страницу и проверьте. «В материале нет» значит, что в файле этого нет.')}</p>
        </div>
      ) : null}
    </div>
  );
}
