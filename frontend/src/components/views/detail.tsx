'use client';
/* Detail screens: vacancy and opportunity (database events: views/events.tsx). Job and opportunity pages carry the trust block. */
import { useEffect, useMemo, type ReactNode } from 'react';
import { useDesktop } from '@/lib/desktop';
import { useApp } from '@/components/app';
import { CommunityReport } from '@/components/views/ambassador';
import { track } from '@/features/analytics/track';
import { remindLink } from '@/features/telegram/webapp';
import { featureOn, useConfig } from '@/lib/config';
import { openTelegramLink, useTelegram } from '@/lib/telegram';
import { Icon, ShareRow } from '@/components/ui';
import { VerifiedSheet } from '@/components/views/sheets';
import { CalendarActions, deadlinePinTarget } from '@/components/views/calendar';
import { EmployerApplyCta, EmployerJobInfo, JobReportButton, LiveEmployerJob, OfficialBadge } from '@/components/views/jobs-b2b';
import { isEmployerJob, jobDbId } from '@/lib/b2b';
import { reportHref } from '@/lib/config';
import { CITIES, JOB_TAGS } from '@/lib/data/static';
import { hourly, oppLeft, payText, qualify, typeLabel } from '@/lib/domain';
import { dOff, parseYmd } from '@/lib/format';
import { pathOf } from '@/lib/routes';
import { getState, update } from '@/lib/store';
import { pruneSeen } from '@/lib/foryou';
import { isReminded, sendOppReminderOff } from '@/lib/oppremind';
import { useAccount } from '@/lib/account';
import type { Job, Opportunity, Provenance } from '@/lib/types';
import { ScreenLoading } from '@/components/ScreenLoading';
import { FeedBadge, FeedNote, isFeed } from '@/components/views/feeds';
import { MarkAppliedSheet } from '@/components/views/applications';
import { OppDocChecklist } from '@/components/views/doccheck-list';
import { oppItems } from '@/features/doccheck/logic';

/** one view event per screen opening (effects may run twice for the same mount in development) */
let lastView = { key: '', at: 0 };
function trackView(name: 'job_view' | 'opportunity_view', id: string) {
  markSeen(id);
  const key = name + ':' + id, now = Date.now();
  if (lastView.key === key && now - lastView.at < 1500) return;
  lastView = { key, at: now };
  track(name, { id });
}

/** «Көрілгенді жасыру» (FEATURE_ALERTS): the page was opened on this device */
function markSeen(id: string) {
  if (getState().seen?.[id]) return;
  update(s => { s.seen = pruneSeen({ ...(s.seen ?? {}), [id]: Date.now() }); });
}

/** «Тексерілген» badge; tapping it explains what was checked */
function VerifiedBadge({ item, kind, id }: { item: Provenance; kind: string; id: string }) {
  const { tt, openSheet } = useApp();
  const path = pathOf(`${kind}:${id}`);
  return (
    <button type="button" className="badge b-ok verified" onClick={() => openSheet(<VerifiedSheet item={item} kind={kind} id={id} path={path} />)}
      aria-haspopup="dialog">
      <Icon n="shield" s={12} /> {tt('Тексерілген', 'Проверен')}
    </button>
  );
}

const hostOf = (url: string) => { try { return new URL(url).hostname.replace(/^www\./, ''); } catch { return url; } };

/** source, dates, contacts and the report link, in the card/kv style of the rest of the page */
function TrustBlock({ item, kind, id, report }: { item: Provenance; kind: string; id: string; report?: ReactNode }) {
  const { tt, fDateY, lang } = useApp();
  const c = item.contact || {};
  // a feed item is collected from an aggregator or a post: its link is «Дереккөз», only a record we checked is «Ресми дереккөз»
  const auto = isFeed(item as Provenance & Pick<Opportunity, 'source' | 'feed'>);
  const url = window.location.origin + pathOf(`${kind}:${id}`);
  return (
    <section className="section trust">
      <h2>{tt('Дереккөз және тексеру', 'Источник и проверка')}</h2>
      <div className="card">
        <dl className="kv">
          <dt>{auto ? tt('Дереккөз', 'Источник') : tt('Ресми дереккөз', 'Официальный источник')}</dt>
          <dd>{!item.source_url
            ? <span className="muted">{tt('Көрсетілмеген', 'Не указан')}</span>
            : <a href={item.source_url} target="_blank" rel="noopener">{hostOf(item.source_url)}</a>}</dd>
          {item.posted_at ? <><dt>{tt('Жарияланған күні', 'Дата публикации')}</dt><dd>{fDateY(parseYmd(item.posted_at))}</dd></> : null}
          {item.verified_at ? <><dt>{tt('Соңғы тексерілген күні', 'Последняя проверка')}</dt><dd>{fDateY(parseYmd(item.verified_at))}</dd></> : null}
          {c.phone ? <><dt>{tt('Телефон', 'Телефон')}</dt><dd><a href={`tel:${c.phone.replace(/[^\d+]/g, '')}`}>{c.phone}</a></dd></> : null}
          {c.email ? <><dt>Email</dt><dd><a href={`mailto:${c.email}`}>{c.email}</a></dd></> : null}
          {c.site ? <><dt>{tt('Сайт', 'Сайт')}</dt><dd><a href={c.site} target="_blank" rel="noopener">{hostOf(c.site)}</a></dd></> : null}
        </dl>
        {report ?? (
          <a className="btn ghost" href={reportHref(id, kind, url, lang)} target="_blank" rel="noopener">
            <Icon n="bell" s={18} /> {tt('Қате не алаяқтық туралы хабарлау', 'Сообщить об ошибке или мошенничестве')}
          </a>
        )}
      </div>
    </section>
  );
}

export function JobView({ id }: { id: string }) {
  const { content } = useApp();
  const wide = useDesktop();
  const j = content.jobs.find(x => x.id === id);
  const found = !!j || !!jobDbId(id);
  useEffect(() => { if (found) trackView('job_view', id); }, [found, id]);
  // an employer job that is not in the cached content yet (or hidden for this viewer's age) comes from the API
  if (!j && content.source === 'loading') return <ScreenLoading />;
  if (!j) return jobDbId(id) ? <LiveEmployerJob id={id} render={x => <JobBody j={x} wide={wide} />} /> : null;
  return <JobBody j={j} wide={wide} />;
}

/** a vacancy page body; also the admin editor's preview. `wide`: the laptop layout with a right rail */
export function JobBody({ j, wide }: { j: Job; wide?: boolean }) {
  const { S, tt, tp, L, I, go, openSheet } = useApp();
  const real = isEmployerJob(j);
  const perHour = hourly(j);
  const pt = payText(j, I), applied = !!S.applied[j.id];
  const head = (
    <div className="detail-head">
      <div className="badges">
        {j.today ? <span className="badge b-sun"><Icon n="bolt" s={12} /> {tt('Бүгінгі жұмыс', 'Работа на сегодня')}</span> : null}
        {j.tags.filter(k => JOB_TAGS[k]).map(k => <span key={k} className="badge b-line">{tp(JOB_TAGS[k])}</span>)}
      </div>
      <h1>{L(j.title)}</h1>
      <FeedBadge o={j} />
      <ShareRow path={pathOf('job:' + j.id)} title={L(j.title)} kind="job" id={j.id} />
      <p className="muted">{L(j.org)} {real ? null : <VerifiedBadge item={j} kind="job" id={j.id} />}</p>
    </div>
  );
  const facts = (
    <div className="card">
      <div className="card-row" style={{ justifyContent: 'space-between', alignItems: 'baseline' }}><span className="big-num">{pt.main}</span><span className="muted small">{pt.sub}</span></div>
      <dl className="kv">
        {Number.isFinite(perHour) && perHour > 0 ? <><dt>{tt('Сағатына', 'В час')}</dt><dd className="num">≈ {I.money(perHour)}</dd></> : null}
        {L(j.sched).trim() ? <><dt>{tt('Кесте', 'График')}</dt><dd>{L(j.sched)}</dd></> : null}
        <dt>{tt('Қала', 'Город')}</dt><dd>{L(CITIES[j.city])}</dd>
      </dl>
    </div>
  );
  const cal = <CalendarActions item={'job:' + j.id} target={deadlinePinTarget('job', j)} />;
  const info = <><EmployerJobInfo j={j} /><FeedNote o={j} /></>;
  const body = (
    <>
      <section className="section"><h2>{tt('Не істеу керек', 'Что нужно делать')}</h2><p style={real ? { whiteSpace: 'pre-line', overflowWrap: 'anywhere' } : undefined}>{L(j.desc)}</p></section>
      {j.req.length ? <section className="section"><h2>{tt('Талаптар', 'Требования')}</h2><ul className="bullets">{j.req.map((r, i) => <li key={i}>{L(r)}</li>)}</ul></section> : null}
      <div className="demo-note"><Icon n="shield" s={18} /><span>{tt('Қауіпсіздік: жұмысқа орналасу үшін алдын ала ақша төлемеңіз. Төлем мен жұмыс уақыты алдын ала жазылуы тиіс.', 'Безопасность: не платите деньги за трудоустройство. Оплата и время работы должны быть указаны заранее.')}</span></div>
      <TrustBlock item={j} kind="job" id={j.id} report={real ? <JobReportButton j={j} /> : undefined} />
    </>
  );
  const cta = real ? (
    <EmployerApplyCta j={j}>
      <button className="btn ghost" type="button" onClick={() => go('match:' + j.id)}><Icon n="target" s={18} /> {tt('Сәйкестікті тексеру', 'Проверить совпадение')}</button>
    </EmployerApplyCta>
  ) : <div className="sticky-cta">
    {applied
      ? <button className="btn secondary" type="button" onClick={() => go('applications')}><Icon n="check" s={18} /> {tt('Өтінім берілді', 'Отклик отмечен')}</button>
      : <button className="btn" type="button" onClick={() => openSheet(<MarkAppliedSheet j={j} />)}><Icon n="send" s={18} /> {tt('Өтінім бердім', 'Я откликнулся')}</button>}
    <button className="btn ghost" type="button" onClick={() => go('match:' + j.id)}><Icon n="target" s={18} /> {tt('Сәйкестікті тексеру', 'Проверить совпадение')}</button>
  </div>;
  if (wide) return <DetailGrid main={<>{head}{info}{body}</>} rail={<>{facts}{cta}{cal}</>} />;
  return <>{head}{facts}{cal}{info}{body}{cta}</>;
}

export function OppView({ id }: { id: string }) {
  const { content } = useApp();
  const wide = useDesktop();
  const o = content.opportunities.find(x => x.id === id);
  const found = !!o;
  useEffect(() => { if (found) trackView('opportunity_view', id); }, [found, id]);
  if (!o) return content.source === 'loading' ? <ScreenLoading /> : null;
  return <OppBody o={o} wide={wide} />;
}

/** the laptop rail's «more like this»: up to three open opportunities of the same type */
function Related({ o }: { o: Opportunity }) {
  const { content, tt, L, I, go } = useApp();
  const list = content.opportunities.filter(x => x.id !== o.id && x.type === o.type).slice(0, 3);
  if (!list.length) return null;
  return (
    <section className="section rail-related">
      <h2>{tt('Ұқсас мүмкіндіктер', 'Похожие возможности')}</h2>
      <div className="group">
        {list.map(x => {
          const l = oppLeft(x);
          return (
            <button key={x.id} type="button" className="row" onClick={() => go('opp:' + x.id)}>
              <span className="row-main"><span className="row-title">{L(x.title)}</span>
                <span className="row-sub">{L(x.org)}{Number.isFinite(l) ? ' · ' + I.daysLeftTxt(l) : ''}</span></span>
            </button>
          );
        })}
      </div>
    </section>
  );
}

/** a laptop page: the reading column and a sticky rail with the deadline, the actions and the key facts */
function DetailGrid({ main, rail }: { main: ReactNode; rail: ReactNode }) {
  return <div className="detail-grid"><div className="detail-main">{main}</div><aside className="detail-rail">{rail}</aside></div>;
}

/** an opportunity page body; also the admin editor's preview. `wide`: the laptop layout with a right rail */
export function OppBody({ o, wide }: { o: Opportunity; wide?: boolean }) {
  const { S, ui, tt, L, I, setUi, update, toast, go } = useApp();
  const id = o.id;
  const cfg = useConfig();
  const ambOn = featureOn(cfg, 'ambassador');
  const tg = useTelegram();
  const remind = remindLink(cfg.botUsername, o.id);
  const showCheck = ui.oppCheck[id];
  const q = qualify(o, S.profile, I);
  const docItems = useMemo(() => oppItems(o.docs), [o.docs]);
  const left = oppLeft(o);
  const saved = !!S.saved[o.id];
  const head = (
    <>
      <div className="detail-head">
        <div className="badges">
          <span className="badge b-sky">{typeLabel(o, I)}</span>
          {o.funded ? <span className="badge b-ok">{tt('Қаржыландырылады', 'Финансируется')}</span> : null}
          <OfficialBadge o={o} />
          <FeedBadge o={o} />
        </div>
        <h1>{L(o.title)}</h1>
        <ShareRow path={pathOf('opp:' + o.id)} title={L(o.title)} kind="opp" id={o.id} />
        {o.id.startsWith('amb-') && ambOn ? <CommunityReport kind="opportunity" id={o.id} /> : null}
        <p className="muted">{L(o.org)} {isFeed(o) ? null : <VerifiedBadge item={o} kind="opp" id={o.id} />}</p>
        <p className={`small ${left <= 14 ? 'urgent' : ''}`}><Icon n="clock" s={14} /> {Number.isFinite(left)
          ? <>{tt('Қабылдау', 'Приём до')}: {I.fDate(dOff(left))} · {I.daysLeftTxt(left)}</>
          : tt('Өтінім мерзімі шектелмеген', 'Приём заявок без срока')}</p>
      </div>
    </>
  );
  const cal = (
    <>
      <CalendarActions item={'opp:' + o.id} target={deadlinePinTarget('opp', o)} />
    </>
  );
  const desc = (
    <>
      <p>{L(o.desc)}</p>
      <FeedNote o={o} />
    </>
  );
  const check = (
    <>
      <section className="card">
        <div className="card-row" style={{ alignItems: 'center' }}>
          <span className={`ico ${showCheck ? (q.ok ? 'ok' : 'bad') : ''}`}><Icon n="target" /></span>
          <div className="row-main"><h3>{tt('Мен сәйкеспін бе?', 'Подхожу ли я?')}</h3><span className="row-sub">{tt('Профиліңізді талаптармен салыстырамыз', 'Сравним ваш профиль с требованиями')}</span></div>
        </div>
        {showCheck ? (
          <>
            <div>{q.res.map((r, i) => <div key={i} className="res"><span className={`dot ${r.mid ? 'mid' : r.ok ? 'ok' : 'no'}`}>{r.mid && !r.ok ? '?' : r.ok ? '✓' : '✕'}</span><div className="row-main"><span className="row-title">{r.t}</span><span className="row-sub">{r.you}</span></div></div>)}</div>
            <p className="small"><b>{q.ok ? tt('Негізгі талаптарға сәйкес келесіз.', 'Вы соответствуете основным требованиям.') : tt('Кейбір талаптарды нақтылау қажет.', 'Некоторые требования нужно уточнить.')}</b></p>
            <p className="tiny muted">{tt('Бұл алдын ала бағалау. Соңғы шешімді бағдарлама ұйымдастырушысы қабылдайды.', 'Это предварительная оценка. Окончательное решение принимает организатор программы.')}</p>
            {!q.ok ? <button className="btn ghost" type="button" onClick={() => go('edit')}><Icon n="edit" s={18} /> {tt('Профильді жаңарту', 'Обновить профиль')}</button> : null}
          </>
        ) : <button className="btn" type="button" onClick={() => setUi(u => ({ oppCheck: { ...u.oppCheck, [id]: true } }))}>{tt('Тексеру', 'Проверить')}</button>}
      </section>
    </>
  );
  const rest = (
    <>
      {docItems.length ? <OppDocChecklist o={o} items={docItems} /> : null}
      {o.steps.length ? <section className="section"><h2>{tt('Қалай рәсімдеу керек', 'Как оформить')}</h2><ol className="steps">{o.steps.map((s, i) => <li key={i}><span>{L(s)}</span></li>)}</ol></section> : null}
      <TrustBlock item={o} kind="opp" id={o.id} />
    </>
  );
  const reminded = isReminded(S.remind, o.id);
  const canRemind = Number.isFinite(left) && left >= 0; // a real deadline that has not passed
  const acc = useAccount();
  const toggleRemind = () => {
    const on = !reminded;
    update(s => { if (on) s.remind[o.id] = true; else delete s.remind[o.id]; });
    if (on) track('deadline_saved', { id: o.id, source: 'remind' });
    else if (acc.user) void sendOppReminderOff(acc.user.id, o.id);
    toast(on ? tt('Мерзімі алдында еске саламыз', 'Напомним перед дедлайном') : tt('Еске салу өшірілді', 'Напоминание выключено'));
  };
  const saveBtn = (
    <button className={`btn ${saved ? 'secondary' : ''} block`} type="button" id="oppSave" aria-pressed={saved} onClick={() => {
      update(s => { if (s.saved[o.id]) delete s.saved[o.id]; else s.saved[o.id] = Date.now(); });
      toast(!saved ? tt('Сақталды', 'Сохранено') : tt('Сақталғаннан алынды', 'Убрано из сохранённых'));
    }}>
      {saved ? <><Icon n="check" s={18} /> {tt('Сақталған', 'Сохранено')}</> : <><Icon n="bookmark" s={18} /> {tt('Сақтау', 'Сохранить')}</>}
    </button>
  );
  const remindBtns = (
    <>
      {canRemind || reminded ? (
        <button className={`btn ${reminded ? 'secondary' : 'ghost'} block`} type="button" id="oppRemind" aria-pressed={reminded} onClick={toggleRemind}>
          <Icon n="bell" s={18} /> {reminded ? tt('Мерзімі еске салынады', 'Напомним о дедлайне') : tt('Мерзімді еске сал', 'Напомнить о дедлайне')}
        </button>
      ) : null}
      {reminded && remind ? (
        <a className="btn ghost block" href={remind} target="_blank" rel="noopener" onClick={e => { if (tg.app) { e.preventDefault(); openTelegramLink(remind); } }}>
          <Icon n="send" s={18} /> {tt('Telegram-да еске салу', 'Напомнить в Telegram')}
        </a>
      ) : null}
    </>
  );
  /* two separate choices: «Сақтау» only bookmarks the page; «Мерзімді еске сал» is what puts the deadline in the calendar and
     sends a reminder (lib/oppremind.ts). On a phone only «Сақтау» sticks to the bottom (the strip over the text stays one
     button tall); the reminder sits in the page after the dates. The laptop rail keeps both together. */
  const cta = <div className="sticky-cta">{saveBtn}{remindBtns}</div>;
  if (wide) {
    const deadline = (
      <div className="card rail-deadline">
        <span className="tiny muted"><Icon n="clock" s={14} /> {tt('Қабылдау', 'Приём до')}</span>
        {Number.isFinite(left)
          ? <><b className="big-num num">{I.fDate(dOff(left))}</b><span className={`small ${left <= 14 ? 'urgent' : 'muted'}`}>{I.daysLeftTxt(left)}</span></>
          : <b>{tt('Өтінім мерзімі шектелмеген', 'Приём заявок без срока')}</b>}
      </div>
    );
    return <DetailGrid main={<>{head}{desc}{rest}</>} rail={<>{deadline}{cta}{cal}{check}<Related o={o} /></>} />;
  }
  const remindBlock = canRemind || reminded ? <div className="detail-remind">{remindBtns}</div> : null;
  return <>{head}{cal}{remindBlock}{desc}{check}{rest}<div className="sticky-cta">{saveBtn}</div></>;
}
