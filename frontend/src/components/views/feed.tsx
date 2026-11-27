'use client';
/* «Сен үшін / Для тебя» (/foryou, FEATURE_FEED, lib/feed.ts): opportunities, vacancies and events in one list,
   study items first. The chip (?f=) rides in the URL without a navigation, so «back» from an item and a reload land on
   the same chip; 20 items at a time. FeedPreview is the top 5 above the Мүмкіндіктер hub. */
import { Suspense, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { useApp } from '@/components/app';
import { Chip, Empty, Heart, Icon, Row, SectionHead, ViewLink } from '@/components/ui';
import { today, useRankInput } from '@/components/views/alerts';
import { PinButton } from '@/components/views/calendar';
import { Feature, Loading, useFeature } from '@/components/views/common';
import { Why } from '@/components/views/opps';
import { CITIES } from '@/lib/data/static';
import { typeLabel } from '@/lib/domain';
import { evTitle } from '@/lib/events';
import { feedItems, filterFeed, FEED_FILTERS, FEED_LABEL, feedKind, isFeedFilter, KIND_ICON, KIND_LABEL, URGENT_DAYS, type FeedFilter, type FeedItem } from '@/lib/feed';
import { pathOf } from '@/lib/routes';

export const FEED_PAGE = 20;
export const FEED_PREVIEW = 5;

/** the feed of this device, with «Көрілгенді жасыру» applied */
function useFeed(enabled = true) {
  const { S, ui, content } = useApp();
  const rank = useRankInput();
  const items = !enabled ? [] : feedItems({ opportunities: content.opportunities, jobs: content.jobs, events: content.events ?? [], today: today(), rank, seen: S.seen, hideSeen: ui.hideSeen });
  // «hide seen» is applied inside feedItems, before the job quota; an event is never marked seen, so it stays
  return { items, ranked: !!rank, loading: content.source === 'loading' };
}

function titleOf(x: FeedItem, app: ReturnType<typeof useApp>) {
  return x.opp ? app.L(x.opp.title) : x.job ? app.L(x.job.title) : evTitle(x.event!, app.lang);
}
function orgOf(x: FeedItem, app: ReturnType<typeof useApp>) {
  if (x.opp) return app.L(x.opp.org);
  if (x.job) return `${app.L(x.job.org)}${CITIES[x.job.city] ? ', ' + app.L(CITIES[x.job.city]) : ''}`;
  return x.event!.place_text || '';
}
/** «N күн қалды»; an event shows its date too, an item without a deadline says so */
function leftText(x: FeedItem, app: ReturnType<typeof useApp>) {
  const { tt, I } = app;
  if (!Number.isFinite(x.left)) return tt('Мерзімі шектелмеген', 'Без срока');
  const days = I.daysLeftTxt(x.left);
  return x.event ? `${I.fDate(new Date(x.event.starts_at))}, ${days.toLowerCase()}` : days;
}

function FeedCard({ x }: { x: FeedItem }) {
  const app = useApp();
  const { tt, I } = app;
  const org = orgOf(x, app);
  const kind = feedKind(x);
  // the kind says what it is; a contest or event adds its own type (Стартап, Олимпиада, Хакатон) when that says more
  const type = x.opp && (kind === 'contest' || kind === 'event') ? typeLabel(x.opp, I) : '';
  return (
    <div className="fav-card">
      <ViewLink className="card" to={x.go}>
        <div className="badges">
          <span className="badge b-sky"><Icon n={KIND_ICON[kind]} s={12} /> {tt(...KIND_LABEL[kind])}</span>
          {type && type !== tt(...KIND_LABEL[kind]) ? <span className="badge b-line">{type}</span> : null}
        </div>
        <h3>{titleOf(x, app)}</h3>
        {org ? <span className="row-sub">{org}</span> : null}
        <div className="card-row" style={{ alignItems: 'center' }}>
          <span className={`tiny ${x.left <= URGENT_DAYS ? 'urgent' : 'muted'}`}><Icon n="clock" s={13} /> {leftText(x, app)}</span>
        </div>
        <Why why={x.reason} />
      </ViewLink>
      {x.opp ? <Heart id={x.opp.id} opp /> : x.job ? <Heart id={x.job.id} opp={false} /> : null}
      <PinButton item={x.go} />
    </div>
  );
}

function FeedBody() {
  const app = useApp();
  const { tt, ui, setUi, go } = app;
  const sp = useSearchParams();
  const { items, ranked, loading } = useFeed();
  // the chip lives in state, updated at once on a click; the URL follows without a navigation. A URL change (an outside
  // navigation, «back») is adopted when it is the live URL, as in the sections' sub-tabs (components/views/search.tsx)
  const urlF = sp.get('f');
  const [st, setSt] = useState({ urlF, f: urlF });
  if (st.urlF !== urlF) {
    const live = new URLSearchParams(window.location.search).get('f');
    setSt(live === urlF ? { urlF, f: urlF } : { ...st, urlF });
  }
  const f: FeedFilter = isFeedFilter(st.f) ? st.f : 'all';
  const [shown, setShown] = useState({ f, n: FEED_PAGE });
  // a chip change that came from the URL («back») starts again at the first page too
  if (shown.f !== f) setShown({ f, n: FEED_PAGE });
  const pick = (next: FeedFilter) => {
    if (next === st.f) return;
    setSt(s => ({ ...s, f: next }));
    try { window.history.replaceState(null, '', pathOf('foryou') + (next === 'all' ? '' : `?f=${next}`)); } catch { /* ignore */ }
  };
  if (loading) return <Loading />;
  const list = filterFeed(items, f);
  const page = list.slice(0, shown.n);
  return (
    <div className="feed" id="feed">
      <div className="chips wrap" role="group" aria-label={tt('Сүзгі', 'Фильтр')}>
        {FEED_FILTERS.map(k => <Chip key={k} pressed={f === k} onClick={() => pick(k)}>{tt(...FEED_LABEL[k])}</Chip>)}
        <Chip pressed={ui.hideSeen} onClick={() => setUi({ hideSeen: !ui.hideSeen })}>{tt('Көрілгенді жасыру', 'Скрыть просмотренное')}</Chip>
      </div>
      {ranked ? null : (
        <div className="group" id="feedHint">
          <Row icon="target" title={tt('Факультет пен курсты көрсетіңіз', 'Укажите факультет и курс')}
            sub={tt('Профиль толса, мүмкіндіктер сізге қарай сұрыпталады.', 'Когда профиль заполнен, возможности подбираются под вас.')} onClick={() => go('edit')} />
        </div>
      )}
      {list.length ? (
        <>
          <p className="tiny muted" role="status">{tt(`Табылды: ${list.length}`, `Найдено: ${list.length}`)}</p>
          <div className="list" id="feedList">{page.map(x => <FeedCard key={x.key} x={x} />)}</div>
          {list.length > shown.n ? (
            <button className="btn ghost block" type="button" id="feedMore" onClick={() => setShown(s => ({ ...s, n: s.n + FEED_PAGE }))}>{tt('Тағы көрсету', 'Показать ещё')}</button>
          ) : null}
        </>
      ) : (
        <Empty icon="search" action={f !== 'all' ? <button className="btn ghost" type="button" onClick={() => pick('all')}>{tt('Барлығына қайту', 'Вернуться ко всем')}</button> : null}>
          {f === 'all'
            ? tt('Әзірге ештеңе жоқ — жаңалары жарияланғанда осында шығады.', 'Пока ничего нет — новое появится здесь.')
            : tt('Бұл сүзгіде ештеңе жоқ.', 'В этом фильтре ничего нет.')}
        </Empty>
      )}
    </div>
  );
}

/** /foryou */
export function FeedScreen() {
  return <Feature name="feed"><Suspense fallback={null}><FeedBody /></Suspense></Feature>;
}

/** the preview above the Мүмкіндіктер hub is on screen (FEATURE_FEED, and the feed holds something): the hub list then
    leaves out its own «Сен үшін» row, which would open the same page */
export function useFeedPreviewShown(enabled: boolean): boolean {
  const on = useFeature('feed');
  const { items } = useFeed(enabled && on);
  return on && items.length > 0;
}

/** the top of the feed above the Мүмкіндіктер hub (only with FEATURE_FEED) */
export function FeedPreview() {
  const on = useFeature('feed');
  return on ? <FeedPreview_ /> : null;
}

function FeedPreview_() {
  const app = useApp();
  const { tt, go } = app;
  const { items } = useFeed();
  const top = items.slice(0, FEED_PREVIEW);
  if (!top.length) return null;
  return (
    <section className="section hub-sec hub-feed" id="hubFeed" aria-labelledby="hubFeedH">
      <SectionHead title={<span id="hubFeedH">{tt('Саған сай', 'Подобрано для тебя')}</span>}
        more={<button className="link-btn" type="button" onClick={() => go('foryou')}>{tt('Барлығын көру', 'Смотреть все')}</button>} />
      <div className="group">
        {top.map(x => (
          <Row key={x.key} icon={KIND_ICON[feedKind(x)]}
            title={titleOf(x, app)} sub={`${tt(...KIND_LABEL[feedKind(x)])} · ${leftText(x, app)}`} go={x.go} />
        ))}
      </div>
    </section>
  );
}
