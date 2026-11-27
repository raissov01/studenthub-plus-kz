'use client';
/* «Құжаттарды дайындау» pages, loaded on their own (components/Screen.tsx, next/dynamic), so the programme lists stay
   out of the shared bundle:
   - /prep/<programme>: a vetted programme's documents (each with its official source and checked date) as the
     student's checklist, its steps, a note about the list and the way to the general guide;
   - /docguide/<type>: the general guide per type (master's, internship, exchange, Work and Travel): what documents
     usually exist, where they are obtained in Kazakhstan and how long it takes, with official links. */
import { useApp } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { NotFound } from '@/components/views/common';
import { DocChecklist } from '@/components/views/doccheck-list';
import { PROGRAMMES } from '@/features/doccheck/data';
import { PROG_TYPES, TOPICS, TYPE_GUIDES } from '@/features/doccheck/guide';
import type { ProgType, ProgrammeDocs } from '@/features/doccheck/logic';
import { CAVEATS, PROGRAMME_NAMES } from '@/features/doccheck/meta';
import { SCHOLARSHIPS } from '@/features/journey/data/scholarships';

const BY_KEY: Record<string, ProgrammeDocs> = Object.fromEntries(PROGRAMMES.map(p => [p.key, p]));
const dateOf = (ymd: string) => new Date(ymd + 'T00:00:00');

/** the official date of the next intake, when the programme announced one (scholarships' `deadline.next`) */
function officialDeadline(key: string): string | null {
  if (!key.startsWith('sch-')) return null;
  return SCHOLARSHIPS.find(s => 'sch-' + s.id === key)?.deadline.next ?? null;
}

const TYPE_LABEL: Record<ProgType, [string, string]> = {
  masters: ['Шетелде магистратура', 'Магистратура за рубежом'],
  internship: ['Шетелде тағылымдама', 'Стажировка за рубежом'],
  exchange: ['Алмасу, ұтқырлық', 'Обмен, мобильность'],
  wat: ['Work and Travel', 'Work and Travel'],
};

/** /prep/<programme> */
export function PrepScreen({ k }: { k: string }) {
  const { tt, L, I, go } = useApp();
  const p = BY_KEY[k];
  if (!p) return <NotFound />;
  const name = PROGRAMME_NAMES[k] ?? { kk: p.name, ru: p.name };
  const caveat = CAVEATS[k];
  const deadline = officialDeadline(k);
  return (
    <div className="doc-prep" id="prep" data-key={k}>
      <div className="badges">
        <span className="badge b-sky">{tt(...TYPE_LABEL[p.type])}</span>
        <span className="badge b-line">{tt('Ресми беттерден', 'С официальных страниц')}</span>
      </div>
      <h2 id="prepName">{L(name)}</h2>
      {caveat ? <p className="card doc-note small" id="prepCaveat"><Icon n="info" s={16} /> {L(caveat)}</p> : null}
      <DocChecklist listKey={'prog-' + k} title={{ kk: name.kk, ru: name.ru }} items={p.docs} deadline={deadline} ownDeadline />
      {p.steps.length ? (
        <section className="section" aria-labelledby="prepStepsH">
          <SectionHead title={<span id="prepStepsH">{tt('Қалай өтінім беріледі', 'Как подать заявку')}</span>} />
          <ol className="steps" id="prepSteps">{p.steps.map((s, i) => (
            <li key={i}><span>{L(s.text)} <a className="tiny doc-src" href={s.url} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={12} /> {tt('дереккөз', 'источник')}</a></span></li>
          ))}</ol>
        </section>
      ) : null}
      <p className="tiny muted">{tt(
        `Тізім бағдарламаның ресми бетінен көшірілді (${I.fDateY(dateOf(p.docs[0].checked))} тексерілді). Талаптар өзгеруі мүмкін: тапсырар алдында ресми беттен тексер.`,
        `Список перенесён с официальной страницы программы (проверено ${I.fDateY(dateOf(p.docs[0].checked))}). Требования могут меняться: перед подачей сверьтесь с официальной страницей.`,
      )}</p>
      <div className="jr-actions">
        <a className="btn" href={p.url} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={18} /> {tt('Ресми бет', 'Официальная страница')}</a>
        <button className="btn ghost" type="button" id="prepGuide" onClick={() => go('docguide:' + p.type)}><Icon n="book" s={18} /> {tt('Құжаттарды қайдан алуға болады', 'Где получить документы')}</button>
      </div>
    </div>
  );
}

/** /docguide/<type> */
export function DocGuideScreen({ type }: { type: string }) {
  const { tt, L, I, go } = useApp();
  if (!(PROG_TYPES as string[]).includes(type)) return <NotFound />;
  const g = TYPE_GUIDES[type as ProgType];
  const topics = g.topics.map(k => TOPICS.find(t => t.key === k)!).filter(Boolean);
  const progs = PROGRAMMES.filter(p => p.type === type);
  return (
    <div className="doc-guide" id="docGuide" data-type={type}>
      <div className="badges"><span className="badge b-sun">{tt('Жалпы бағдар', 'Общий ориентир')}</span></div>
      <h2>{L(g.title)}</h2>
      <p>{L(g.intro)}</p>
      <p className="card doc-note small"><Icon n="info" s={16} /> {tt(
        'Бұл жалпы бағдар, ресми талап емес. Мерзімдер мемлекеттік қызмет ережелерінен және ресми сайттардан алынды; нақты тізім мен мерзімді бағдарламаның, ЖОО-ның не елшіліктің өз бетінен тексер.',
        'Это общий ориентир, а не официальное требование. Сроки взяты из правил оказания госуслуг и с официальных сайтов; точный список и сроки сверяйте на странице программы, вуза или посольства.',
      )}</p>
      <section className="section" aria-labelledby="docTopicsH">
        <SectionHead title={<span id="docTopicsH">{tt('Әдетте керек құжаттар', 'Документы, которые обычно нужны')}</span>} />
        <div className="list" id="docTopics">{topics.map(t => (
          <article key={t.key} className="card doc-topic" data-topic={t.key}>
            <h3>{L(t.name)}</h3>
            <p className="small"><b>{tt('Қайдан', 'Где')}:</b> {L(t.where)}</p>
            {t.time ? <p className="small"><b>{tt('Мерзімі', 'Срок')}:</b> {L(t.time)}</p> : null}
            {t.siva ? (
              <button className="btn secondary doc-plt" type="button" onClick={() => go(t.siva!)}><Icon n="doc" s={16} /> {tt('SIVA-да өтінім бетін ашу', 'Открыть страницу заявки в SIVA')}</button>
            ) : null}
            {t.links.map(l => (
              <a key={l.url} className="tiny doc-src" href={l.url} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={12} /> {l.label}</a>
            ))}
            <span className="tiny muted">{tt('тексерілді', 'проверено')} {I.fDateY(dateOf(t.checked))}</span>
          </article>
        ))}</div>
      </section>
      {progs.length ? (
        <section className="section" aria-labelledby="docProgsH">
          <SectionHead title={<span id="docProgsH">{tt('Бағдарламалар бойынша тізім', 'Списки по программам')}</span>} />
          <div className="group">{progs.map(p => (
            <Row key={p.key} icon="file" title={L(PROGRAMME_NAMES[p.key] ?? { kk: p.name, ru: p.name })} sub={tt(`${p.docs.length} құжат`, `${p.docs.length} документов`)} go={'prep:' + p.key} />
          ))}</div>
        </section>
      ) : null}
    </div>
  );
}
