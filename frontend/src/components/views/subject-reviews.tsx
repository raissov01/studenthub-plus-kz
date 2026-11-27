'use client';
/* «Пәндерге пікір» (FEATURE_SUBJECT_REVIEWS, lib/subject-reviews.ts, docs/SUBJECT_REVIEWS.md): a compact block on the
   subject page and in the gradebook's subject sheet — three averages, the number of reviews and the moderated tips
   (each with «Шағым»), or «Пікір аз» below 5 reviews; «Пікір жазу» for a student whose Platonus shows the subject.
   About the subject only: there is no teacher field, and the server refuses teacher names and personal data. */
import { useEffect, useState } from 'react';
import { useApp, type App } from '@/components/app';
import { Chip, ConfirmSheet, Icon, SectionHead } from '@/components/ui';
import { ErrorLine, errText, useFeature } from '@/components/views/common';
import { ReportLink, type Reason } from '@/components/views/community-ui';
import { ApiError, useAccount } from '@/lib/account';
import { cleanSubjectName } from '@/lib/platonus-view';
import { deleteReview, draftOf, draftProblem, fmtAvg, getReviews, getSummary, parseTerm, REPORT_KIND, saveReview, termYears, TERMS, TIP_MAX, tipLooksPersonal, termStarted,
  type Draft, type Mine, type Summary, type SubjectReviews } from '@/lib/subject-reviews';

type TT = App['tt'];
/** the report reason this kind adds to the shared list */
const TEACHER_REASON: Reason = ['teacher', 'Оқытушы туралы жазылған', 'Написано о преподавателе'];
const KEYS = ['difficulty', 'usefulness', 'workload'] as const;
type Key = (typeof KEYS)[number];
const label = (k: Key, tt: TT) => (k === 'difficulty' ? tt('Қиындығы', 'Сложность') : k === 'usefulness' ? tt('Пайдасы', 'Польза') : tt('Жүктемесі', 'Нагрузка'));
const hint = (k: Key, tt: TT) => (k === 'difficulty' ? tt('1 — оңай, 5 — өте қиын', '1 — легко, 5 — очень сложно')
  : k === 'usefulness' ? tt('1 — пайдасы аз, 5 — өте пайдалы', '1 — мало пользы, 5 — очень полезно') : tt('1 — уақыт аз алады, 5 — көп уақыт алады', '1 — мало времени, 5 — много времени'));

export function termLabel(t: string, tt: TT): string {
  const p = parseTerm(t);
  if (!p) return '';
  const years = `${p.year}–${p.year + 1}`;
  return p.term.startsWith('-') ? tt(`${years}, жазғы (қосымша) кезең`, `${years}, летний (доп.) период`) : tt(`${years}, ${p.term}-семестр`, `${years}, ${p.term}-й семестр`);
}

function tipState(m: Mine, tt: TT): string {
  switch (m.tipStatus) {
    case 'pending': return tt('Кеңесіңіз модератор тексергенше көрінбейді.', 'Совет появится после проверки модератором.');
    case 'published': return tt('Кеңесіңіз жарияланды (аноним).', 'Совет опубликован (анонимно).');
    case 'hidden': return tt('Кеңесіңізге шағым түсті: модератор қайта қарап жатыр.', 'На совет пожаловались: модератор проверяет его снова.');
    case 'rejected': return tt(`Кеңес жарияланбады${m.tipReason ? ': ' + m.tipReason : ''}. Түзетіп, қайта жіберуге болады.`, `Совет не опубликован${m.tipReason ? ': ' + m.tipReason : ''}. Его можно исправить и отправить снова.`);
    default: return '';
  }
}

const whyText = (why: SubjectReviews['why'], tt: TT) =>
  why === 'no_platonus' ? tt('Пікірді Platonus қосылған, пәнді өткен студент қана жаза алады.', 'Отзыв может оставить только студент с подключённым Platonus, который проходил предмет.')
    : why === 'not_taken' ? tt('Бұл пән сіздің Platonus транскриптіңізде не журналыңызда жоқ: пікірді пәнді өткендер жазады.', 'Этого предмета нет в вашем транскрипте или журнале Platonus: отзывы пишут те, кто его проходил.')
      : '';

/** the block; `code` is the Russian Platonus code when known, else the server resolves `name` */
export function SubjectReviewsBlock({ code, name }: { code?: string; name: string }) {
  const on = useFeature('subject_reviews');
  const acc = useAccount();
  const { tt, lang, openSheet } = useApp();
  const [state, setState] = useState<{ key: string; data: SubjectReviews | null; err: string }>({ key: '', data: null, err: '' });
  const [n, setN] = useState(0);
  const key = `${code || ''}|${name}|${lang}|${n}`;
  const signed = !!acc.user && !acc.needsConsent;
  useEffect(() => {
    if (!on || !signed) return;
    const ac = new AbortController();
    getReviews(code ? { code } : { name }, lang, ac.signal).then(
      data => { if (!ac.signal.aborted) setState({ key, data, err: '' }); },
      e => { if (!ac.signal.aborted && !(e instanceof ApiError && e.code === 'aborted')) setState({ key, data: null, err: errText(e) }); });
    return () => ac.abort();
  }, [on, signed, code, name, lang, key]);
  if (!on || !signed) return null;
  const d = state.key === key ? state.data : null;
  if (d && !d.code) return null; // a subject Platonus does not know (an own subject): nothing to show
  const reload = () => setN(x => x + 1);
  const write = () => d && openSheet(<ReviewSheet code={d.code} name={name} mine={d.mine} onSaved={reload} />);
  return (
    <section className="section srv" aria-labelledby="srvH" id="subjReviews">
      <SectionHead title={<span id="srvH">{tt('Пәнге пікір', 'Отзывы о предмете')}</span>}
        more={d?.canWrite ? <button className="link-btn" type="button" id="srvWrite" onClick={write}>{d.mine ? tt('Пікірімді өзгерту', 'Изменить отзыв') : '+ ' + tt('Пікір жазу', 'Написать отзыв')}</button> : undefined} />
      {!d ? (state.err && state.key === key ? <p className="small muted">{state.err}</p> : <p className="small muted" role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>)
        : d.enough && d.avg ? (
          <div className="card srv-card">
            <div className="srv-avgs" id="srvAvgs">
              {KEYS.map(k => (
                <div key={k} className="srv-avg" data-avg={k}>
                  <span className="eyebrow">{label(k, tt)}</span>
                  <b className="num">{fmtAvg(d.avg![k], lang)}<span className="tiny muted"> /5</span></b>
                </div>
              ))}
            </div>
            <span className="tiny muted" id="srvCount">{tt(`${d.countAtLeast}+ студенттің пікірі бойынша`, `По отзывам ${d.countAtLeast}+ студентов`)}</span>
            <span className="tiny muted">{tt('Сандар топтап жаңартылады: бір жаңа пікір бірден көрінбейді.', 'Числа обновляются пачками: один новый отзыв сразу не виден.')}</span>
            {d.tips.length ? (
              <ul className="srv-tips" id="srvTips">
                {d.tips.map(t => (
                  <li key={t.id} className="srv-tip" data-tip={t.id}>
                    <p className="small">{t.text}</p>
                    <ReportLink kind={REPORT_KIND} id={t.id} extra={[TEACHER_REASON]} />
                  </li>
                ))}
              </ul>
            ) : <p className="tiny muted">{tt('Әзірге жарияланған кеңес жоқ.', 'Опубликованных советов пока нет.')}</p>}
          </div>
        ) : (
          <p className="small muted" id="srvFew">{tt(`Пікір аз. Пікірлер кемінде ${d.min} студент жазғанда көрінеді — авторы ешкімге көрсетілмейді.`, `Отзывов мало. Они появятся, когда напишут хотя бы ${d.min} студентов, — автор никому не показывается.`)}</p>
        )}
      {d?.mine ? (
        <p className="tiny muted" id="srvMine">
          {tt('Сіздің пікіріңіз сақталды', 'Ваш отзыв сохранён')}{d.mine.term ? ` · ${termLabel(d.mine.term, tt)}` : ''}. {tipState(d.mine, tt)}
          {!d.canWrite ? <> <button className="link-btn" type="button" id="srvDelete" onClick={() => openSheet(<DeleteSheet code={d.code} onDone={reload} />)}>{tt('Өшіру', 'Удалить')}</button></> : null}
        </p>
      ) : null}
      {d && !d.canWrite && !d.mine && whyText(d.why, tt) ? <p className="tiny muted" id="srvWhy">{whyText(d.why, tt)}</p> : null}
    </section>
  );
}

function DeleteSheet({ code, onDone }: { code: string; onDone: () => void }) {
  const { tt, lang, toast } = useApp();
  return <ConfirmSheet msg={tt('Пікіріңізді өшіру керек пе? Бағалар мен кеңес жойылады.', 'Удалить ваш отзыв? Оценки и совет будут удалены.')} yesLabel={tt('Иә, өшіру', 'Да, удалить')}
    yes={async () => { try { await deleteReview(code, lang); toast(tt('Пікір өшірілді', 'Отзыв удалён')); onDone(); } catch (e) { toast(errText(e)); } }} />;
}

/** the form: three 1–5 ratings, the term, an optional tip */
function ReviewSheet({ code, name, mine, onSaved }: { code: string; name: string; mine: Mine | null; onSaved: () => void }) {
  const { tt, lang, toast, closeSheet, openSheet } = useApp();
  const [d, setD] = useState<Draft>(() => draftOf(mine, new Date()));
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<Draft>) => { setD(x => ({ ...x, ...p })); setErr(''); };
  const problem = draftProblem(d, new Date());
  const personal = tipLooksPersonal(d.tip);
  const term = parseTerm(d.term) ?? { year: termYears(new Date())[0], term: '1' };
  return (
    <form className="form srv-form" id="srvForm" onSubmit={async e => {
      e.preventDefault();
      if (problem || busy) return;
      setBusy(true); setErr('');
      try {
        const r = await saveReview(code, d, lang);
        closeSheet();
        toast(r.mine.tipStatus === 'pending' ? tt('Сақталды. Кеңес модератор тексергеннен кейін көрінеді.', 'Сохранено. Совет появится после проверки модератором.') : tt('Пікір сақталды', 'Отзыв сохранён'));
        onSaved();
      } catch (e2) { setErr(errText(e2, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
    }}>
      <h2>{tt('Пәнге пікір', 'Отзыв о предмете')}</h2>
      <p className="small muted">{cleanSubjectName(name).name}</p>
      <p className="tiny muted">{tt('Тек пән туралы: оқытушының атын, біреудің жеке деректерін жазбаңыз. Авторы ешкімге көрсетілмейді.', 'Только о предмете: не пишите имя преподавателя и чужие личные данные. Автор никому не показывается.')}</p>
      {KEYS.map(k => (
        <fieldset key={k} className="field srv-rate" data-rate={k}>
          <legend>{label(k, tt)}</legend>
          <div className="chips" role="group" aria-label={label(k, tt)}>
            {[1, 2, 3, 4, 5].map(v => <Chip key={v} pressed={d[k] === v} onClick={() => set({ [k]: v } as Partial<Draft>)}>{v}</Chip>)}
          </div>
          <span className="tiny muted">{hint(k, tt)}</span>
        </fieldset>
      ))}
      <div className="field">
        <label htmlFor="srvYear">{tt('Қай оқу жылында өттіңіз', 'В каком учебном году проходили')}</label>
        <select className="input" id="srvYear" value={term.year} onChange={e => set({ term: `${e.target.value}-${term.term}` })}>
          {termYears(new Date()).map(y => <option key={y} value={y}>{y}–{y + 1}</option>)}
        </select>
      </div>
      <div className="field">
        <label htmlFor="srvTerm">{tt('Семестр', 'Семестр')}</label>
        <select className="input" id="srvTerm" value={term.term} onChange={e => set({ term: `${term.year}-${e.target.value}` })}>
          {TERMS.filter(t => termStarted(term.year, t, new Date())).map(t => <option key={t} value={t}>{t === '-1' ? tt('Жазғы (қосымша) кезең', 'Летний (доп.) период') : tt(`${t}-семестр`, `${t}-й семестр`)}</option>)}
        </select>
      </div>
      <div className="field">
        <label htmlFor="srvTip">{tt('Кеңес келесі курсқа (міндетті емес)', 'Совет следующему курсу (необязательно)')}</label>
        <textarea className="input" id="srvTip" maxLength={TIP_MAX} rows={4} value={d.tip} onChange={e => set({ tip: e.target.value })}
          placeholder={tt('Мысалы: семинарларға алдын ала дайындалыңыз, емтихан тест түрінде.', 'Например: готовьтесь к семинарам заранее, экзамен в форме теста.')} aria-describedby="srvTipCount" />
        <span className="tiny muted num" id="srvTipCount">{d.tip.trim().length}/{TIP_MAX}</span>
        {personal ? <p className="tiny urgent" role="alert">{tt('Телефон, email, сілтеме не құжат нөмірін жазбаңыз — мұндай кеңес қабылданбайды.', 'Не пишите телефон, email, ссылку или номер документа — такой совет не примут.')}</p> : null}
      </div>
      {problem === 'ratings' ? <p className="tiny muted">{tt('Үш бағаның бәрін қойыңыз.', 'Поставьте все три оценки.')}</p> : null}
      {problem === 'term' ? <p className="tiny muted">{tt('Бұл семестр әлі басталмаған.', 'Этот семестр ещё не начался.')}</p> : null}
      <ErrorLine err={err} />
      <div className="btn-row">
        {mine ? <button className="btn ghost danger" type="button" id="srvDeleteBtn" onClick={() => openSheet(<DeleteSheet code={code} onDone={onSaved} />)}><Icon n="trash" s={18} /> {tt('Өшіру', 'Удалить')}</button> : <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>}
        <button className="btn" type="submit" id="srvSave" disabled={!!problem || busy}>{tt('Сақтау', 'Сохранить')}</button>
      </div>
    </form>
  );
}

/** the averages of the gradebook's subjects with enough reviews, one request for the whole term */
export function useReviewSummary(codes: string[]): Summary['items'] {
  const on = useFeature('subject_reviews');
  const acc = useAccount();
  const { lang } = useApp();
  const signed = !!acc.user && !acc.needsConsent;
  const key = [...new Set(codes.filter(Boolean))].sort().join('\n');
  const [state, setState] = useState<{ key: string; items: Summary['items'] }>({ key: '', items: {} });
  useEffect(() => {
    if (!on || !signed || !key) return;
    const ac = new AbortController();
    getSummary(key.split('\n'), lang, ac.signal).then(r => { if (!ac.signal.aborted) setState({ key, items: r.items }); }, () => {});
    return () => ac.abort();
  }, [on, signed, key, lang]);
  return state.key === key ? state.items : {};
}

/** one line on a gradebook card: «Пікір · қиындығы 3,2 · пайдасы 4,1 · 7» */
export function ReviewLine({ s }: { s: { countAtLeast: number; avg: { difficulty: number; usefulness: number; workload: number } } | undefined }) {
  const { tt, lang } = useApp();
  if (!s) return null;
  return (
    <p className="tiny muted srv-line" data-srv-line>
      {tt('Пікір', 'Отзывы')}: {KEYS.map(k => `${label(k, tt).toLowerCase()} ${fmtAvg(s.avg[k], lang)}`).join(' · ')} · <span className="num">{s.countAtLeast}+</span>
    </p>
  );
}
