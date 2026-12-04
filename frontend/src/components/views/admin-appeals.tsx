'use client';
/* /admin/appeals: the appeals of «Студент ағыны» (docs/SOCIAL.md → «Модерация түбіртегі»). A student whose post or
   comment reports hid, or a moderator removed, asked once for a review; an admin sees the item, why it was hidden or
   removed, the report reasons and notes (never who reported) and the student's note, then reverses the decision
   (the item is published again, the reports count as unfounded) or upholds it, with an optional note to the student.
   Admin-only and only while the social feed is on, like the API (404 otherwise). */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Seg } from '@/components/ui';
import { AdminOnly, ErrorState, errCode, errText, Feature, Loading, useLoad } from '@/components/views/common';
import { api, ApiError } from '@/lib/account';
import { REASON_TEXT } from '@/lib/social';
import {
  APPEAL_NOTE_MAX, appealLink, appealsPath, appealTime, canReverse, decisionBody, decisionOutcome, decisionPath, itemState, reasonCounts, withoutAppeal,
  type AdminAppeal, type AppealAction, type AppealDecision, type AppealFilter,
} from '@/lib/social-appeals';
import './admin-appeals.css';

type TT = (kk: string, ru: string) => string;

export function AdminAppeals() {
  return <AdminOnly><Feature name="social_feed"><Appeals /></Feature></AdminOnly>;
}

function Appeals() {
  const { tt } = useApp();
  const [filter, setFilter] = useState<AppealFilter>('open');
  const q = useLoad<{ items: AdminAppeal[] }>(appealsPath(filter));
  // decided here: they leave the list at once; the reload's answer (a new data object) replaces them
  const [gone, setGone] = useState<{ of: unknown; ids: number[] }>({ of: null, ids: [] });
  const items = q.data ? (gone.of === q.data ? gone.ids.reduce(withoutAppeal, q.data.items) : q.data.items) : null;
  const done = (id: number) => { setGone(g => ({ of: q.data, ids: g.of === q.data ? [...g.ids, id] : [id] })); q.reload(); };
  return (
    <div className="stack" id="adminAppeals">
      <p className="small muted">{tt(
        'Шағыммен жасырылған не модератор өшірген жазбасы бойынша студент бір рет қайта қарауды сұрай алады. Шешіміңіз авторға хабарламамен жіберіледі. Шағым түсірушінің аты көрсетілмейді.',
        'Студент может один раз попросить пересмотреть запись, скрытую по жалобам или удалённую модератором. Ваше решение придёт автору в уведомлении. Имя пожаловавшегося не показывается.')}</p>
      <Seg filter label={tt('Апелляция сүзгісі', 'Фильтр апелляций')}
        items={[['open', tt('Шешілмеген', 'Нерассмотренные')], ['decided', tt('Шешілген', 'Рассмотренные')]]}
        cur={filter} onPick={v => setFilter(v as AppealFilter)} />
      <p className="tiny muted">{filter === 'open' ? tt('Ескісі бірінші.', 'Сначала старые.') : tt('Соңғы шешім бірінші.', 'Сначала последние решения.')}</p>
      {!items ? (q.err ? <ErrorState kind={q.kind} err={q.err} retry={q.reload} /> : <Loading />)
        : items.length ? (
          <>
            {q.err ? <ErrorState kind={q.kind} err={q.err} retry={q.reload} /> : null}
            <ul className="list appeal-list" aria-label={filter === 'open' ? tt('Шешілмеген апелляциялар', 'Нерассмотренные апелляции') : tt('Шешілген апелляциялар', 'Рассмотренные апелляции')}>
              {items.map(a => <li key={a.id}><AppealCard a={a} onDone={done} /></li>)}
            </ul>
          </>
        ) : <div className="group"><div className="empty" role="status">{tt('Апелляция жоқ', 'Апелляций нет')}</div></div>}
    </div>
  );
}

function stateText(a: AdminAppeal, tt: TT): string {
  switch (itemState(a)) {
    case 'deleted': return tt('Автор пікірді өшірген', 'Автор удалил комментарий');
    case 'published': return tt('Қазір жарияланған', 'Сейчас опубликовано');
    case 'hidden': return tt('Шағымдардан кейін жасырылған', 'Скрыто после жалоб');
    case 'removed_admin': return tt('Әкімші өшірген', 'Удалено администратором');
    default: return tt('Модератор өшірген', 'Удалено модератором');
  }
}

function AppealCard({ a, onDone }: { a: AdminAppeal; onDone: (id: number) => void }) {
  const { tt } = useApp();
  const head = `ap-${a.id}`;
  const reasons = reasonCounts(a.reasons);
  const kind = a.target === 'post' ? tt('Жазба', 'Запись') : tt('Пікір', 'Комментарий');
  return (
    <article className="card appeal-card" aria-labelledby={head} data-appeal={a.id}>
      <div className="badges">
        <span className="badge b-sky">{kind}</span>
        <span className={`badge ${a.status === 'published' ? 'b-ok' : 'b-bad'}`}>{stateText(a, tt)}</span>
        {a.appeal_status === 'reversed' ? <span className="badge b-line">{tt('Қайтарылды', 'Восстановлено')}</span> : null}
        {a.appeal_status === 'upheld' ? <span className="badge b-line">{tt('Шешім өзгеріссіз', 'Решение оставлено')}</span> : null}
      </div>
      <h3 id={head} className="appeal-title">{a.title || (a.target === 'post' ? tt('Тақырыпсыз жазба', 'Запись без заголовка') : tt('Пікір', 'Комментарий'))}</h3>
      <p className="small muted">{tt('Автор', 'Автор')}: {a.author_name || tt('Аты жоқ', 'Без имени')}</p>
      {a.deleted
        ? <p className="small appeal-body muted">{tt('Автор бұл пікірді өшірген: мәтіні жоқ, оны қайта жариялау мүмкін емес. Шешімді қалдыруға болады.', 'Автор удалил этот комментарий: текста нет, опубликовать его снова нельзя. Решение можно оставить в силе.')}</p>
        : <p className="appeal-body">{a.body}</p>}
      <a className="tiny" href={appealLink(a)} target="_blank" rel="noopener">{tt('Ағында ашу', 'Открыть в ленте')}</a>

      <dl className="kv kv-plain appeal-kv">
        <div className="kv-row"><dt>{tt('Себебі', 'Причина')}</dt><dd>{a.mod_reason ? tt(REASON_TEXT[a.mod_reason][0], REASON_TEXT[a.mod_reason][1]) : '—'}</dd></div>
        <div className="kv-row"><dt>{tt('Шағымдар', 'Жалобы')}</dt><dd>
          {reasons.length ? reasons.map(([r, n]) => tt(REASON_TEXT[r][0], REASON_TEXT[r][1]) + (n > 1 ? ` · ${n}` : '')).join('; ') : tt('Шағым жоқ (модератор шешімі)', 'Жалоб нет (решение модератора)')}
        </dd></div>
        <div className="kv-row"><dt>{tt('Апелляция берілді', 'Апелляция подана')}</dt><dd className="num">{appealTime(a.created_at)}</dd></div>
        {a.decided_at ? <div className="kv-row"><dt>{tt('Шешілді', 'Рассмотрено')}</dt><dd className="num">{appealTime(a.decided_at)}{a.decided_by_name ? ` · ${a.decided_by_name}` : ''}</dd></div> : null}
      </dl>
      {a.notes.length ? (
        <div className="appeal-notes">
          <span className="eyebrow">{tt('Шағым түсірушілердің түсіндірмесі', 'Пояснения пожаловавшихся')}</span>
          <ul className="small">{a.notes.map((n, i) => <li key={i}>{n}</li>)}</ul>
        </div>
      ) : null}
      <div className="appeal-quote">
        <span className="eyebrow">{tt('Студенттің түсіндірмесі', 'Пояснение студента')}</span>
        <p className="small">{a.note || tt('Түсіндірме жазылмаған.', 'Пояснение не написано.')}</p>
      </div>
      {a.appeal_status === 'open' ? <Decide a={a} onDone={onDone} /> : a.decision_note ? (
        <div className="appeal-quote">
          <span className="eyebrow">{tt('Студентке жазылған түсіндірме', 'Пояснение студенту')}</span>
          <p className="small">{a.decision_note}</p>
        </div>
      ) : null}
    </article>
  );
}

function Decide({ a, onDone }: { a: AdminAppeal; onDone: (id: number) => void }) {
  const { tt, lang, toast } = useApp();
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState<AppealAction | null>(null);
  const [err, setErr] = useState('');
  const id = `apNote-${a.id}`;
  const reverseOk = canReverse(a);
  const decide = async (action: AppealAction) => {
    if (busy) return;
    setBusy(action); setErr('');
    try {
      const d = await api<AppealDecision>(decisionPath(a.id), { method: 'POST', body: decisionBody(action, note), lang });
      const out = decisionOutcome(d, a.status);
      toast(out === 'restored'
        ? tt('Шешім өзгертілді: жазба қайта жарияланды, шағымдар негізсіз деп белгіленді. Автор хабарлама алады.', 'Решение изменено: запись снова опубликована, жалобы отмечены необоснованными. Автор получит уведомление.')
        : out === 'removed'
          ? tt('Шешім өзгеріссіз: жазба өшірілді. Автор хабарлама алады.', 'Решение оставлено: запись удалена. Автор получит уведомление.')
          : tt('Шешім өзгеріссіз: жазба өшірулі күйінде қалды. Автор хабарлама алады.', 'Решение оставлено: запись остаётся удалённой. Автор получит уведомление.'));
      onDone(a.id);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        toast(tt('Бұл апелляция енді жоқ: оны басқа әкімші шешкен не автор жазбаны өшірген.', 'Этой апелляции уже нет: её рассмотрел другой администратор или автор удалил запись.'));
        onDone(a.id);
        return;
      }
      setErr(errCode(e) === 'deleted'
        ? tt('Автор бұл пікірді өшірген, оны қайта жариялау мүмкін емес.', 'Автор удалил этот комментарий, опубликовать его снова нельзя.')
        : errText(e, tt('Болмады, қайталап көріңіз.', 'Не получилось, попробуйте ещё раз.')));
    } finally {
      setBusy(null);
    }
  };
  const left = APPEAL_NOTE_MAX - Array.from(note.trim()).length;
  return (
    <div className="appeal-decide" aria-busy={busy ? true : undefined}>
      <div className="field">
        <label htmlFor={id}>{tt('Студентке түсіндірме (міндетті емес)', 'Пояснение студенту (необязательно)')}</label>
        <textarea className="input" id={id} maxLength={APPEAL_NOTE_MAX} value={note} disabled={!!busy} onChange={e => setNote(e.target.value)}
          aria-describedby={`${id}-hint`} />
        <span className="tiny muted num" id={`${id}-hint`}>{tt('Хабарламаға қосылады.', 'Будет добавлено в уведомление.')} {Math.max(left, 0)} / {APPEAL_NOTE_MAX}</span>
      </div>
      {err ? <p className="small urgent" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn secondary" type="button" disabled={!!busy} onClick={() => decide('uphold')}>
          {busy === 'uphold' ? tt('Сақталып жатыр…', 'Сохраняем…') : tt('Шешімді қалдыру', 'Оставить решение')}
        </button>
        <button className="btn" type="button" disabled={!!busy || !reverseOk} onClick={() => decide('reverse')}
          aria-describedby={reverseOk ? undefined : `${id}-gone`}>
          {busy === 'reverse' ? tt('Сақталып жатыр…', 'Сохраняем…') : tt('Қайтару және жариялау', 'Восстановить и опубликовать')}
        </button>
      </div>
      {!reverseOk ? <p className="tiny muted" id={`${id}-gone`}>{tt('Өшірілген пікірді қайтаруға болмайды.', 'Удалённый комментарий восстановить нельзя.')}</p> : null}
    </div>
  );
}
