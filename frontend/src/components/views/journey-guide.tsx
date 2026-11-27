'use client';
/* A «Студенттік жол» guide page (/journey/<key>): what / who / when / cost, checkable steps (the «Даму жоспары» state,
   shared), a tip, sources, the live feed items that match it («Қазір ашық»), the related section and adding it to /
   removing it from the plan. Loaded on its own (components/Screen.tsx, next/dynamic): the long guide texts
   (features/journey/data/guides.ts) stay out of the shared bundle. */
import { useApp } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { NotFound } from '@/components/views/common';
import { feedSub, feedTitle, useOpenFeed } from '@/components/views/journey';
import { LINKS, markStep, openLink } from '@/components/views/roadmap';
import { GUIDES, STAGE_INTRO, type Guide } from '@/features/journey/data/guides';
import { feedMatches, guideProgress } from '@/features/journey/logic';
import { CATEGORIES } from '@/features/roadmap/items';
import { MAX_CHOSEN, toggleChosen } from '@/features/roadmap/logic';
import { PrepButton } from '@/components/views/doccheck-list';
import { GUIDE_PROGRAMMES, PROGRAMME_NAMES } from '@/features/doccheck/meta';

const BY_KEY: Record<string, Guide> = Object.fromEntries(GUIDES.map(g => [g.key, g]));

/** «Қазір ашық»: up to 5 live items for the guide, and the way to the whole list */
function OpenNow({ g }: { g: Guide }) {
  const app = useApp();
  const { tt, go, setUi, content } = app;
  const items = useOpenFeed();
  if (!g.feed || content.source === 'loading') return null;
  const list = feedMatches(items, g.feed, 5);
  const kw = g.feed.keywords?.[0];
  const all = () => {
    if (kw) { setUi({ sq: kw, sk: 'all' }); go('search'); } else if (g.link) openLink(app, g.link); else go('foryou');
  };
  return (
    <section className="section" id="jrOpen" aria-labelledby="jrOpenH">
      <SectionHead title={<span id="jrOpenH">{tt('Қазір ашық', 'Сейчас открыто')}</span>}
        more={list.length && (kw || g.link) ? <button className="link-btn" type="button" onClick={all}>{tt('Барлығын көру', 'Смотреть все')}</button> : null} />
      {list.length
        ? <div className="group">{list.map(x => <Row key={x.key} icon={x.group === 'jobs' ? 'briefcase' : x.group === 'events' ? 'ticket' : 'globe'} title={feedTitle(x, app)} sub={feedSub(x, app)} go={x.go} />)}</div>
        : <p className="note">{tt('Дәл қазір сәйкес хабарландыру жоқ. Жаңасы шыққанда осында көрінеді.', 'Сейчас подходящих объявлений нет. Новые появятся здесь.')}</p>}
    </section>
  );
}

function linkLabel(link: NonNullable<Guide['link']>, tt: (kk: string, ru: string) => string): string {
  switch (link) {
    case 'internships': return tt('Тағылымдамаларды ашу', 'Открыть стажировки');
    case 'mobility': return tt('Ұтқырлық бағдарламалары', 'Программы мобильности');
    case 'grants': return tt('Гранттар мен стипендиялар', 'Гранты и стипендии');
    case 'courses': return tt('Курстарды ашу', 'Открыть курсы');
    case 'events': return tt('Іс-шараларды ашу', 'Открыть мероприятия');
    case 'jobs': return tt('Жұмыстарды ашу', 'Открыть вакансии');
    case 'resume': return tt('Түйіндеме жасау', 'Составить резюме');
    case 'ai': return tt('ЖИ көмекшіге сұрау', 'Спросить AI-помощника');
    case 'interview': return tt('Сұхбатқа дайындық', 'Подготовка к собеседованию');
    case 'masters': return tt('Шетелде магистратура', 'Магистратура за рубежом');
    case 'gradIntern': return tt('Шетелде тағылымдама', 'Стажировки за рубежом');
  }
}

/** /journey/<key> */
export function GuideView({ k }: { k: string }) {
  const app = useApp();
  const { S, tt, L, update, toast } = app;
  const g = BY_KEY[k];
  if (!g) return <NotFound />;
  const done = S.roadmap.done[k] ?? [];
  const p = guideProgress(S.roadmap, g);
  const chosen = S.roadmap.chosen.includes(k);
  const facts = ([['who', tt('Кімге', 'Кому'), g.who], ['when', tt('Қашан', 'Когда'), g.when], ['cost', tt('Құны', 'Стоимость'), g.cost]] as const).filter(f => f[2]);
  return (
    <div className="journey-guide" id="guide">
      <div className="badges">
        <span className="badge b-line">{L(CATEGORIES[g.cat])}</span>
        {g.stages.map(s => <span key={s} className="badge b-sky">{L(STAGE_INTRO[s].title)}</span>)}
      </div>
      <p>{L(g.what)}</p>
      {facts.length ? (
        <dl className="kv card" id="guideFacts">
          {facts.map(([id, label, v]) => <div className="kv-row" key={id}><dt>{label}</dt><dd>{L(v!)}</dd></div>)}
        </dl>
      ) : null}
      <section className="section">
        <SectionHead title={tt('Қадамдар', 'Шаги')} more={<span className="tiny muted num">{p.done}/{p.total}</span>} />
        <div className="group" id="guideSteps">
          {g.steps.map((st, i) => (
            <label key={i} className="row check">
              <input type="checkbox" checked={done.includes(i)} onChange={e => markStep(app, k, i, e.target.checked)} />
              <span className="row-main"><span className="row-title">{L(st)}</span></span>
            </label>
          ))}
        </div>
      </section>
      {GUIDE_PROGRAMMES[k] ? (
        <section className="section" id="guidePrep" aria-labelledby="guidePrepH">
          <SectionHead title={<span id="guidePrepH">{tt('Құжаттарды дайындау', 'Подготовка документов')}</span>} />
          <div className="btn-row">
            {GUIDE_PROGRAMMES[k].map(p => <PrepButton key={p} k={p} label={L(PROGRAMME_NAMES[p])} />)}
            <button className="btn ghost" type="button" onClick={() => app.go('docguide:' + (k === 'work_travel' ? 'wat' : 'exchange'))}><Icon n="book" s={18} /> {tt('Жалпы бағдар', 'Общий ориентир')}</button>
          </div>
        </section>
      ) : null}
      {g.tip ? <p className="card jr-tip"><b>{tt('Кеңес', 'Совет')}.</b> {L(g.tip)}</p> : null}
      <OpenNow g={g} />
      <div className="jr-actions" id="guidePlan">
        {g.link && LINKS[g.link] ? <button className="btn" type="button" onClick={() => openLink(app, g.link!)}><Icon n="chev" s={18} /> {linkLabel(g.link, tt)}</button> : null}
        {chosen ? (
          <button className="btn ghost" type="button" onClick={() => {
            update(s => { s.roadmap = toggleChosen(s.roadmap, k); });
            toast(tt('Даму жоспарынан алынды', 'Убрано из плана развития'));
          }}><Icon n="x" s={18} /> {tt('Жоспардан алып тастау', 'Убрать из плана')}</button>
        ) : (
          <button className="btn ghost" type="button" onClick={() => {
            if (S.roadmap.chosen.length >= MAX_CHOSEN) { toast(tt(`Жоспарда ең көбі ${MAX_CHOSEN} пункт`, `В плане не больше ${MAX_CHOSEN} пунктов`)); return; }
            update(s => { s.roadmap = toggleChosen(s.roadmap, k); });
            toast(tt('Даму жоспарына қосылды', 'Добавлено в план развития'));
          }}><Icon n="plus" s={18} /> {tt('Даму жоспарына қосу', 'Добавить в план развития')}</button>
        )}
      </div>
      {g.sources?.length ? (
        <section className="section">
          <SectionHead title={tt('Дереккөздер', 'Источники')} />
          <div className="group">{g.sources.map(s => <Row key={s.url} icon="ext" title={s.label} href={s.url} />)}</div>
        </section>
      ) : null}
    </div>
  );
}
