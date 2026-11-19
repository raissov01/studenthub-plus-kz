'use client';
/* «Студенттік жол / Студенческий путь» (/journey): the stages 1–4 курс and «after graduation», each with its guides;
   the student's stage (from the profile's course) is open and marked, the others fold. A guide page (/journey/<key>)
   says what / who / when / cost, has checkable steps (the «Даму жоспары» state, shared), a tip, sources and the live
   items of the feed that match it («Қазір ашық»). StageBlock is the compact «Сенің кезеңің» card on the home screen
   (FEATURE_JOURNEY). Rules live in features/journey/logic.ts (tested). */
import { useMemo, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { NotFound, useFeature } from '@/components/views/common';
import { today } from '@/components/views/alerts';
import { LINKS, markStep, openLink } from '@/components/views/roadmap';
import { GUIDES, STAGE_INTRO, type Guide, type GuideCat, type Stage } from '@/features/journey/data/guides';
import {
  feedMatches, GUIDE_BY_KEY, guideProgress, guidesOf, nearestDeadline, nextGuides, stageOfCourse, stageProgress, STAGES,
} from '@/features/journey/logic';
import { CATEGORIES } from '@/features/roadmap/items';
import { MAX_CHOSEN, toggleChosen } from '@/features/roadmap/logic';
import { evTitle } from '@/lib/events';
import { feedItems, FEED_LABEL, type FeedItem } from '@/lib/feed';

/** the open feed (no ranking: the guide decides what matches), memoized on the content */
function useOpenFeed(): FeedItem[] {
  const { content } = useApp();
  return useMemo(() => feedItems({ opportunities: content.opportunities, jobs: content.jobs, events: content.events ?? [], today: today(), rank: null }),
    [content]);
}

function feedTitle(x: FeedItem, app: ReturnType<typeof useApp>) {
  return x.opp ? app.L(x.opp.title) : x.job ? app.L(x.job.title) : evTitle(x.event!, app.lang);
}
function feedSub(x: FeedItem, app: ReturnType<typeof useApp>) {
  const { tt, I } = app;
  const when = Number.isFinite(x.left) ? I.daysLeftTxt(x.left) : tt('Мерзімі шектелмеген', 'Без срока');
  return `${tt(...FEED_LABEL[x.group])} · ${when}`;
}

/** the stage of this student: the profile's course, else the first year (with a hint to set the course) */
function useStage(): { stage: Stage; known: boolean } {
  const { S } = useApp();
  const st = stageOfCourse(S.profile.course);
  return { stage: st ?? 'y1', known: !!st };
}

/** a guide with its progress; `cat`: say its category (the stage lists group by category already) */
function GuideRow({ g, cat = true }: { g: Guide; cat?: boolean }) {
  const app = useApp();
  const { S, tt, L } = app;
  const p = guideProgress(S.roadmap, g);
  const sub = `${cat ? L(CATEGORIES[g.cat]) + ' · ' : ''}${p.state === 'done' ? tt('Орындалды', 'Выполнено') : tt(`${p.done}/${p.total} қадам`, `${p.done}/${p.total} шаг.`)}`;
  return <Row go={'journey:' + g.key} icon={p.state === 'done' ? 'check' : 'target'} tone={p.state === 'done' ? 'ok' : ''} title={L(g.title)} sub={sub} />;
}

function StageSection({ stage, current, open, onToggle }: { stage: Stage; current: boolean; open: boolean; onToggle: () => void }) {
  const { S, tt, L } = useApp();
  const intro = STAGE_INTRO[stage];
  const pr = stageProgress(S.roadmap, stage);
  const list = guidesOf(stage);
  const id = 'jr-' + stage;
  return (
    <section className={`section jr-stage${current ? ' jr-current' : ''}`} id={id} aria-labelledby={id + '-h'}>
      <button className="jr-head" type="button" aria-expanded={open} aria-controls={id + '-body'} onClick={onToggle}>
        <span className="jr-dot" aria-hidden="true"></span>
        <span className="row-main">
          <span className="jr-title" id={id + '-h'}>{L(intro.title)}{current ? <span className="badge b-sky">{tt('Сен осындасың', 'Вы здесь')}</span> : null}</span>
          <span className="row-sub num">{tt(`${pr.done}/${pr.total} орындалды`, `Выполнено: ${pr.done}/${pr.total}`)}</span>
        </span>
        <span className="chev"><Icon n="chev" s={18} className={open ? 'jr-chev-open' : ''} /></span>
      </button>
      {open ? (
        <div id={id + '-body'} className="jr-body">
          <p className="small">{L(intro.lead)}</p>
          {list.length ? (Object.keys(CATEGORIES) as GuideCat[]).map(c => {
            const gs = list.filter(g => g.cat === c);
            return gs.length ? (
              <div key={c} className="jr-cat">
                <span className="eyebrow">{L(CATEGORIES[c])}</span>
                <div className="group">{gs.map(g => <GuideRow key={g.key} g={g} cat={false} />)}</div>
              </div>
            ) : null;
          }) : <p className="note">{tt('Бұл кезеңге әзірге нұсқаулық жоқ.', 'Для этого этапа пока нет подсказок.')}</p>}
        </div>
      ) : null}
    </section>
  );
}

/** /journey */
export function Journey() {
  const { tt, go } = useApp();
  const { stage, known } = useStage();
  const [open, setOpen] = useState<Stage[]>([stage]);
  const toggle = (s: Stage) => setOpen(o => (o.includes(s) ? o.filter(x => x !== s) : [...o, s]));
  return (
    <div className="journey" id="journey">
      <p className="small">{tt('Университетте не істеуге болатынын ерте біл: Work and Travel, ұтқырлық, тағылымдама, ғылым, сертификаттар. Әр кезеңде — нақты қадамдар.',
        'Узнайте заранее, что можно успеть в университете: Work and Travel, мобильность, стажировки, наука, сертификаты. На каждом этапе — конкретные шаги.')}</p>
      {known ? null : (
        <div className="group" id="jrCourseHint">
          <Row icon="user" title={tt('Курсыңды көрсет', 'Укажите свой курс')} sub={tt('Сонда өз кезеңің ашылып тұрады.', 'Тогда ваш этап будет открыт сразу.')} onClick={() => go('edit')} />
        </div>
      )}
      <div className="jr-line">
        {STAGES.map(s => <StageSection key={s} stage={s} current={s === stage} open={open.includes(s)} onToggle={() => toggle(s)} />)}
      </div>
      <section className="section">
        <SectionHead title={tt('Тағы', 'Ещё')} />
        <div className="group">
          <Row icon="cap" title={tt('Шетелде магистратура', 'Магистратура за рубежом')} sub={tt('Стипендиялар, университеттер, мерзімдер', 'Стипендии, университеты, сроки')} go="masters" />
          <Row icon="globe" title={tt('Шетелде тағылымдама', 'Стажировки за рубежом')} sub={tt('Бітіргеннен кейін', 'После выпуска')} go="grad-internships" />
          <Row icon="target" title={tt('Даму жоспары', 'План развития')} sub={tt('3–5 мақсат, аптасына 1–3 қадам', '3–5 целей, 1–3 шага в неделю')} go="roadmap" />
        </div>
      </section>
      <p className="note">{tt('Белгіленген қадамдар тек осы құрылғыда сақталады.', 'Отмеченные шаги хранятся только на этом устройстве.')}</p>
    </div>
  );
}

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

/** /journey/<key> */
export function GuideView({ k }: { k: string }) {
  const app = useApp();
  const { S, tt, L, update, toast } = app;
  const g = GUIDE_BY_KEY[k];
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
      {g.tip ? <p className="card jr-tip"><b>{tt('Кеңес', 'Совет')}.</b> {L(g.tip)}</p> : null}
      <OpenNow g={g} />
      <div className="jr-actions">
        {g.link && LINKS[g.link] ? <button className="btn" type="button" onClick={() => openLink(app, g.link!)}><Icon n="chev" s={18} /> {linkLabel(g.link, tt)}</button> : null}
        {chosen ? <p className="tiny muted">{tt('Даму жоспарыңда бар', 'Уже в вашем плане развития')}</p> : (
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

/** home: «Сенің кезеңің» — the next 2–3 guides of the stage and the nearest deadline among their live items */
export function StageBlock() {
  const on = useFeature('journey');
  return on ? <StageBlock_ /> : null;
}

function StageBlock_() {
  const app = useApp();
  const { S, tt, L, I, go } = app;
  const { stage } = useStage();
  const items = useOpenFeed();
  const next = nextGuides(S.roadmap, stage, 3);
  const near = nearestDeadline(items, guidesOf(stage).filter(g => guideProgress(S.roadmap, g).state !== 'done'));
  const pr = stageProgress(S.roadmap, stage);
  if (!GUIDES.length) return null;
  return (
    <section className="section" id="homeStage" aria-labelledby="homeStageH">
      <SectionHead title={<span id="homeStageH">{tt('Сенің кезеңің', 'Твой этап')}: {L(STAGE_INTRO[stage].title)}</span>}
        more={<button className="link-btn" type="button" onClick={() => go('journey')}>{tt('Студенттік жол', 'Студенческий путь')}</button>} />
      <div className="group">
        {next.map(g => <GuideRow key={g.key} g={g} />)}
        {next.length ? null : <Row icon="check" tone="ok" title={tt('Бұл кезеңнің бәрі орындалды', 'Всё на этом этапе выполнено')} sub={`${pr.done}/${pr.total}`} go="journey" />}
        {near ? (
          <Row icon="clock" tone="sun" title={feedTitle(near.item, app)}
            sub={`${L(near.guide.title)} · ${near.item.left === 0 ? I.daysLeftTxt(0) : tt(`мерзімі: ${I.daysLeftTxt(near.item.left).toLowerCase()}`, `срок: ${I.daysLeftTxt(near.item.left).toLowerCase()}`)}`} go={near.item.go} />
        ) : null}
      </div>
    </section>
  );
}
