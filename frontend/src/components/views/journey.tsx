'use client';
/* «Студенттік жол / Студенческий путь» (/journey): the stages 1–4 курс and «after graduation», each with its guides;
   the student's stage (from the profile's course) is open and marked, the others fold. The guide page (/journey/<key>)
   is views/journey-guide.tsx, loaded on its own. StageBlock is the compact «Сіздің кезеңіңіз» card on the home screen
   (FEATURE_JOURNEY). Only the light guide data (data/guide-core.ts) is used here; rules in features/journey/logic.ts. */
import { useMemo, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { useFeature } from '@/components/views/common';
import { today } from '@/components/views/alerts';
import { GUIDE_CORE as GUIDES, STAGE_INTRO, type GuideCore as Guide } from '@/features/journey/data/guide-core';
import type { GuideCat, Stage } from '@/features/journey/data/guides';
import { guideProgress, guidesOf, nearestDeadline, nextGuides, stageOfCourse, stageProgress, STAGES } from '@/features/journey/logic';
import { guideIcon } from '@/features/journey/icons';
import { CATEGORIES } from '@/features/roadmap/items';
import { evTitle } from '@/lib/events';
import { feedItems, FEED_LABEL, type FeedItem } from '@/lib/feed';

/** the open feed (no ranking: the guide decides what matches), memoized on the content */
export function useOpenFeed(): FeedItem[] {
  const { content } = useApp();
  return useMemo(() => feedItems({ opportunities: content.opportunities, jobs: content.jobs, events: content.events ?? [], today: today(), rank: null }),
    [content]);
}

export function feedTitle(x: FeedItem, app: ReturnType<typeof useApp>) {
  return x.opp ? app.L(x.opp.title) : x.job ? app.L(x.job.title) : evTitle(x.event!, app.lang);
}
export function feedSub(x: FeedItem, app: ReturnType<typeof useApp>) {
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
  return <Row go={'journey:' + g.key} icon={p.state === 'done' ? 'check' : guideIcon(g.key)} tone={p.state === 'done' ? 'ok' : ''} title={L(g.title)} sub={sub} />;
}

function StageSection({ stage, current, open, onToggle }: { stage: Stage; current: boolean; open: boolean; onToggle: () => void }) {
  const { S, tt, L } = useApp();
  const intro = STAGE_INTRO[stage];
  const pr = stageProgress(S.roadmap, stage);
  const list = guidesOf(stage);
  const id = 'jr-' + stage;
  return (
    <section className={`section jr-stage${current ? ' jr-current' : ''}`} id={id} aria-labelledby={id + '-h'}>
      <button className="jr-head" type="button" aria-expanded={open} aria-controls={open ? id + '-body' : undefined} onClick={onToggle}>
        <span className="jr-dot" aria-hidden="true"></span>
        <span className="row-main">
          <span className="jr-title" id={id + '-h'}>{L(intro.title)}{current ? <span className="badge b-sky">{tt('Сіз осындасыз', 'Вы здесь')}</span> : null}</span>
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
      <p className="small">{tt('Университетте не істеуге болатынын ерте біліңіз: Work and Travel, ұтқырлық, тағылымдама, ғылым, сертификаттар. Әр кезеңде — нақты қадамдар.',
        'Узнайте заранее, что можно успеть в университете: Work and Travel, мобильность, стажировки, наука, сертификаты. На каждом этапе — конкретные шаги.')}</p>
      {known ? null : (
        <div className="group" id="jrCourseHint">
          <Row icon="user" title={tt('Курсыңызды көрсетіңіз', 'Укажите свой курс')} sub={tt('Сонда өз кезеңіңіз ашылып тұрады.', 'Тогда ваш этап будет открыт сразу.')} onClick={() => go('edit')} />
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
        </div>
      </section>
      <p className="note">{tt('Белгіленген қадамдар тек осы құрылғыда сақталады.', 'Отмеченные шаги хранятся только на этом устройстве.')}</p>
    </div>
  );
}

/** home: «Сіздің кезеңіңіз» — the next 2–3 guides of the stage and the nearest deadline among their live items */
export function StageBlock() {
  const on = useFeature('journey');
  return on ? <StageBlock_ /> : null;
}

function StageBlock_() {
  const app = useApp();
  const { S, tt, L, I, go } = app;
  const { stage, known } = useStage();
  const items = useOpenFeed();
  const next = nextGuides(S.roadmap, stage, 3);
  const near = nearestDeadline(items, guidesOf(stage).filter(g => guideProgress(S.roadmap, g).state !== 'done'));
  const pr = stageProgress(S.roadmap, stage);
  if (!GUIDES.length) return null;
  // the course is not set: the stage is a guess, so say so instead of «Ваш этап: 1 курс»
  if (!known) {
    return (
      <section className="section" id="homeStage" aria-labelledby="homeStageH">
        <SectionHead title={<span id="homeStageH">{tt('Сіздің кезеңіңіз', 'Ваш этап')}</span>}
          more={<button className="link-btn" type="button" onClick={() => go('journey')}>{tt('Студенттік жол', 'Студенческий путь')}</button>} />
        <div className="group">
          <Row icon="user" title={tt('Курсыңыз белгісіз', 'Курс не указан')} sub={tt('Курсты көрсетіңіз — сонда өз кезеңіңіз бен қадамдарыңыз шығады', 'Укажите курс — тогда появятся ваш этап и шаги')} go="edit" />
        </div>
      </section>
    );
  }
  return (
    <section className="section" id="homeStage" aria-labelledby="homeStageH">
      <SectionHead title={<span id="homeStageH">{tt('Сіздің кезеңіңіз', 'Ваш этап')}: {L(STAGE_INTRO[stage].title)}</span>}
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
