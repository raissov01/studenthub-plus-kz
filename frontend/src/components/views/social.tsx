'use client';
/* «Студент ағыны» (/feed, docs/api/social.md): a Reddit + Threads style feed of channel posts (grants, internships,
   events mirrored from the feeds pipeline) and students' own posts. /feed the feed (Ортақ · Жазылғандар · topic chips,
   Ыстық / Жаңа / Үздік with a period, cursor pages loaded on scroll), /feed?id=<uuid> a post with its threaded comments.
   Reactions follow the viewer's A/B variant from the API's answers: «votes» ▲ score ▼ or «likes» ♥ count. Every change
   is optimistic (lib/social.ts reactReducer) and rolled back on an error. Reading is open; writing asks to sign in.
   A signed-in student may hide a channel or a student from the ⋯ menu (undo in the toast, the list under
   «Жасырылғандар»); a merged duplicate shows the other channels under «Тағы N арнада».
   «Сен үшін» (`features.social_rec`, docs/SOCIAL_REC.md) is the first tab of a signed-in student: the server's personalized
   order with a muted «Неге көрсетілді» line, «Қызық емес» in the ⋯ menu (with an undo) and the impression log.
   Off (`features.social_feed`, or a 404 from the API): the screen is the neutral not-found one. */
import './social.css';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useApp, copyText } from '@/components/app';
import { useAccount } from '@/lib/account';
import { ConfirmSheet, Icon, Seg, ViewLink } from '@/components/ui';
import { ErrorLine, ErrorState, errCode, errText, Loading, NotFound, useNeedAccount } from '@/components/views/common';
import { ConsentSheet } from '@/components/views/account';
import { useQueryId } from '@/components/views/subjects';
import { DraftNote } from '@/components/draft-note';
import { useDraft } from '@/lib/draft';
import { shrinkPhoto } from '@/lib/market';
import { pathOf } from '@/lib/routes';
import { useConfigState } from '@/lib/config';
import { withShareRef, track } from '@/features/analytics/track';
import {
  isOff, rememberVariant, sendImpressions, setProbeTopics, socialApi, trackSocial, useSocial, useVariant, viewSessionId,
} from '@/lib/social-api';
import {
  alsoInLinks, anchoredComment, commentDomId, buildTree, countReplies, deadlineDays, draftBody, draftIssues, imageTypeOk, isDeletedComment, mergePage, needsClamp, nextVote, ownMedia,
  createReactQueue, ImpressionTracker, isVariant, reactReducer, reactionView, relTime, safeHref, shortUrl, SOCIAL_LIMITS, splitLinks, UGC_REL, whyText, withoutAuthor, withReaction,
  pollDays, pollInputs, pollLeft, pollView, POLL_DAYS, type PollDays,
  type CommentNode, type MuteTarget, type SocialMute, type CommentSort, type FeedPeriod, type FeedSort, type FeedTopic, type PostDraft, type ReactAction, type ReactionVariant,
  trustLock, type ReportReason, type SocialAuthor, type SocialComment, type SocialMe, type SocialPost, type SocialTopic, type SocialTopicRef,
  KZ_HELPLINES, REPORT_REASONS, type SocialModeration,
} from '@/lib/social';

export function SocialScreen() {
  const { lang } = useApp();
  const s = useSocial(lang);
  const id = useQueryId();
  if (s.state === 'unknown') return <Loading />;
  if (s.state === 'off') return <NotFound />;
  if (s.state === 'error') return <ErrorState kind="" retry={s.retry} />;
  return <div className="sf">{id ? <PostPage key={id} id={id} /> : <Feed topics={s.topics} uid={s.uid} />}</div>;
}

/* ---------- small pieces ---------- */

const origin = () => (typeof window === 'undefined' ? '' : window.location.origin);
const postUrl = (id: string) => withShareRef(origin() + pathOf('feed:' + id));
type Tt = (kk: string, ru: string) => string;

/** what a write failure says: consent opens the app's consent sheet, the daily limits are named per action */
type Action = 'post' | 'comment' | 'report' | 'image' | 'react' | 'poll';
function useSocialFail() {
  const { tt, openSheet } = useApp();
  return useCallback((e: unknown, what: Action, fallback = '') => {
    const code = errCode(e);
    if (code === 'consent_required') {
      openSheet(<ConsentSheet />);
      return tt('Алдымен деректерді өңдеуге келісім беріңіз.', 'Сначала дайте согласие на обработку данных.');
    }
    if (code === 'daily_limit') {
      return what === 'post' ? tt('Бүгінгі пост шегіне жеттіңіз. Ертең тағы жаза аласыз.', 'Лимит постов на сегодня исчерпан. Завтра можно написать снова.')
        : what === 'comment' ? tt('Бүгінгі пікір шегіне жеттіңіз. Ертең жалғастырыңыз.', 'Лимит комментариев на сегодня исчерпан. Продолжите завтра.')
          : what === 'report' ? tt('Бүгінгі шағым шегіне жеттіңіз. Ертең қайталаңыз.', 'Лимит жалоб на сегодня исчерпан. Повторите завтра.')
            : tt('Бүгінгі шекке жеттіңіз. Ертең жалғастырыңыз.', 'Достигнут дневной лимит. Продолжите завтра.');
    }
    if (code === 'rate_limited') {
      return what === 'image' ? tt('Сурет тым жиі жүктелді. Сәлден соң қайталаңыз.', 'Слишком много изображений подряд. Повторите чуть позже.')
        : tt('Тым жиі. Сәл күтіп, қайталаңыз.', 'Слишком часто. Подождите немного и повторите.');
    }
    return errText(e, fallback);
  }, [tt, openSheet]);
}

function useTopicTitle() {
  const { L } = useApp();
  return (t: SocialTopicRef) => L({ kk: t.title_kk, ru: t.title_ru });
}

function Ago({ iso }: { iso: string }) {
  const { tt, I } = useApp();
  const r = relTime(iso);
  let text: string;
  if (r.unit === 'now') text = tt('қазір', 'сейчас');
  else if (r.unit === 'date') text = I.fDate(r.date);
  else if (r.unit === 'min') text = tt(`${r.n} мин`, `${r.n} мин`);
  else if (r.unit === 'h') text = tt(`${r.n} сағ`, `${r.n} ч`);
  else text = tt(`${r.n} күн`, `${r.n} дн.`);
  return <time dateTime={iso}>{text}</time>;
}

/** the author of a comment that was deleted but kept for its replies */
const isGone = (a: SocialAuthor) => a.name === '[deleted]';

/** one of five solid avatar colours, the same for a name every time */
const avaTone = (name: string) => Array.from(name).reduce((h, ch) => (h * 31 + ch.codePointAt(0)!) >>> 0, 7) % 5;

/** The picture when it is ours, otherwise a solid tile with the first letter of the name (students never have a
    picture, Deviation 5). A channel's tile is a rounded square, a student's a circle, so the two read apart at a glance. */
function Avatar({ a, small }: { a: SocialAuthor; small?: boolean }) {
  const src = isGone(a) ? null : ownMedia(a.avatar_url, origin());
  const letter = isGone(a) ? '?' : (a.name.match(/[\p{L}\p{N}]/u)?.[0]?.toUpperCase() ?? '?');
  const cls = `sf-ava${small ? ' sm' : ''}${a.type === 'channel' ? ' ch' : ''}`;
  return src
    // eslint-disable-next-line @next/next/no-img-element -- an API file (images: unoptimized)
    ? <img className={cls} src={src} alt="" width={small ? 32 : 40} height={small ? 32 : 40} />
    : <span className={`${cls} ${isGone(a) ? 'gone' : `t${avaTone(a.name)}`}`} aria-hidden="true">{letter}</span>;
}

/** the grey rows shown while a list loads: the shape of the feed, without motion */
function Skeleton({ rows = 3, small }: { rows?: number; small?: boolean }) {
  const { tt } = useApp();
  return (
    <div className={`sf-skel${small ? ' sm' : ''}`} role="status" aria-label={tt('Жүктеліп жатыр…', 'Загрузка…')}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="sf-skel-row" aria-hidden="true">
          <span className="sf-skel-ava" />
          <span className="sf-skel-lines"><i /><i /><i /></span>
        </div>
      ))}
    </div>
  );
}

function AuthorName({ a }: { a: SocialAuthor }) {
  const { tt } = useApp();
  if (isGone(a)) return <span className="sf-name muted">{tt('Жойылған', 'Удалено')}</span>;
  // a channel is checked by us; a student's «verified» is the university's confirmation
  const v = a.type === 'channel' ? tt('Расталған арна', 'Проверенный канал') : tt('Расталған студент', 'Подтверждённый студент');
  return (
    <span className="sf-name">
      <b>{a.name}</b>
      {a.verified ? <span className="sf-verified" role="img" aria-label={v} title={v}><Icon n="badge" s={14} /></span> : null}
    </span>
  );
}

/** plain text with clickable links */
function Linked({ text }: { text: string }) {
  return <>{splitLinks(text).map((s, i) => s.t === 'link'
    ? <a key={i} href={s.href} target="_blank" rel={UGC_REL}>{s.v}</a>
    : <span key={i}>{s.v}</span>)}</>;
}

function Body({ text, clamp }: { text: string; clamp: boolean }) {
  const { tt } = useApp();
  const [open, setOpen] = useState(false);
  const long = clamp && needsClamp(text);
  return (
    <>
      <p className={`sf-body${long && !open ? ' clamp' : ''}`}><Linked text={text} /></p>
      {long ? <button className="link-btn sf-more" type="button" aria-expanded={open} onClick={() => setOpen(o => !o)}>{open ? tt('жасыру', 'свернуть') : tt('толығырақ', 'подробнее')}</button> : null}
    </>
  );
}

function Images({ post }: { post: SocialPost }) {
  const { tt } = useApp();
  const list = post.images.map(i => ({ ...i, src: ownMedia(i.url, origin()) })).filter(i => i.src).slice(0, SOCIAL_LIMITS.images);
  if (!list.length) return null;
  return (
    <div className={`sf-imgs n${list.length}`}>
      {list.map((im, i) => (
        <a key={i} href={im.src!} target="_blank" rel={UGC_REL}>
          {/* eslint-disable-next-line @next/next/no-img-element -- an API file (images: unoptimized) */}
          <img src={im.src!} alt={tt(`${i + 1}-сурет`, `Изображение ${i + 1}`)} width={im.w || undefined} height={im.h || undefined} loading="lazy" />
        </a>
      ))}
    </div>
  );
}

function Deadline({ ymd }: { ymd: string | null }) {
  const { tt, I } = useApp();
  const d = deadlineDays(ymd);
  if (d === null || !ymd) return null;
  const date = I.fDate(new Date(ymd + 'T00:00:00'));
  return (
    <span className={`sf-deadline${d <= 3 ? ' soon' : ''}`}>
      <Icon n="clock" s={12} /> {d === 0 ? tt(`Мерзімі бүгін, ${date}`, `Срок сегодня, ${date}`) : tt(`Мерзімі ${date}, ${d} күн қалды`, `Срок ${date}, осталось ${d} дн.`)}
    </span>
  );
}

/* ---------- poll ---------- */

/** A post's poll. Results (bars with percents and the total) once the server sends the counts: after the viewer voted,
    to the author, and to everyone after it closed. Before that a signed-in student picks one option (a native radio
    group: arrows move, space picks) and sends it with «Дауыс беру»; the vote is final, as on Threads. A visitor sees
    the options and «Дауыс беру үшін кіріңіз». A post that is not published, or the write kill switch, takes no votes.
    After the vote the focus moves to the results and «Дауысыңыз қабылданды» is announced (the live region is the
    first child in both branches, so it stays mounted across the switch). */
function PollBlock({ post, patch, variant }: { post: SocialPost; patch: Patch<SocialPost>; variant: ReactionVariant | null }) {
  const { tt, lang, toast } = useApp();
  const acc = useAccount();
  const need = useNeedAccount();
  const fail = useSocialFail();
  const writable = useConfigState().config.socialWrite;
  const [pick, setPick] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [voted, setVoted] = useState(false);
  const results = useRef<HTMLElement>(null);
  const poll = post.poll;
  const v = poll && Array.isArray(poll.options) && poll.options.length ? pollView(poll) : null;
  const showsResults = v?.kind === 'results';
  useEffect(() => { if (voted && showsResults) results.current?.focus(); }, [voted, showsResults]);
  if (!poll || !v) return null;
  const said = <span className="visually-hidden" role="status">{voted ? tt('Дауысыңыз қабылданды', 'Ваш голос принят') : ''}</span>;
  const left = pollLeft(poll);
  const name = `sfPoll-${post.id}`;
  const status = !left ? tt('Аяқталды', 'Завершён')
    : left.unit === 'd' ? tt(`${left.n} күн қалды`, `Осталось ${left.n} дн.`)
      : left.unit === 'h' ? tt(`${left.n} сағ қалды`, `Осталось ${left.n} ч`)
        : tt(`${left.n} мин қалды`, `Осталось ${left.n} мин`);
  if (v.kind === 'results') {
    return (
      <>
      {said}
      <section ref={results} tabIndex={-1} className="sf-poll" aria-label={tt('Сауалнама нәтижесі', 'Результаты опроса')}>
        <ul className="sf-poll-rows">
          {v.rows.map(r => (
            <li key={r.id} className={`sf-poll-row${r.mine ? ' mine' : ''}${r.lead ? ' lead' : ''}`}>
              <span className="sf-poll-bar" style={{ width: `${r.pct}%` }} aria-hidden="true" />
              <span className="sf-poll-text">
                {r.mine ? <Icon n="check" s={14} /> : null}
                <span>{r.text}</span>
                {r.mine ? <span className="visually-hidden">{tt('(сіздің таңдауыңыз)', '(ваш выбор)')}</span> : null}
              </span>
              <span className="sf-poll-pct num">{r.pct}%</span>
            </li>
          ))}
        </ul>
        <p className="tiny muted sf-poll-meta">
          <span className="num">{tt(`${v.total} дауыс`, `Голосов: ${v.total}`)}</span>
          <span aria-hidden="true">·</span>
          {v.closed || !left ? <b className="sf-poll-done">{tt('Аяқталды', 'Завершён')}</b> : <span>{status}</span>}
        </p>
      </section>
      </>
    );
  }
  // SOCIAL_WRITE_ENABLED=false: the options are shown, the vote is not offered (the server would answer 503)
  const open = post.status === 'published' && !!left && writable;
  const signedIn = !!acc.user;
  const send = async () => {
    if (pick === null || busy || !need()) return;
    setBusy(true);
    try {
      const r = await socialApi.pollVote(post.id, pick, lang);
      if (r && r.poll) { setVoted(true); patch(p => ({ ...p, poll: r.poll })); }
      trackSocial('social_poll_vote', variant, {});
    } catch (e) {
      toast(fail(e, 'poll'));
    } finally { setBusy(false); }
  };
  return (
    <>
    {said}
    <form className="sf-poll" onSubmit={e => { e.preventDefault(); void send(); }}>
      <fieldset className="sf-poll-set" disabled={!open || !signedIn || busy}>
        <legend className="visually-hidden">{tt('Сауалнама', 'Опрос')}</legend>
        {poll.options.map(o => (
          <label key={o.id} className="check sf-poll-opt">
            <input type="radio" name={name} value={o.id} checked={pick === o.id} onChange={() => setPick(o.id)} />
            <span>{o.text}</span>
          </label>
        ))}
      </fieldset>
      <div className="sf-poll-foot">
        <span className="tiny muted">{status}</span>
        {!open ? null : signedIn
          ? <button className="btn secondary sf-poll-btn" type="submit" disabled={pick === null || busy}>{busy ? tt('Жіберілуде…', 'Отправка…') : tt('Дауыс беру', 'Проголосовать')}</button>
          : <button className="btn secondary sf-poll-btn" type="button" onClick={() => need()}>{tt('Дауыс беру үшін кіріңіз', 'Войдите, чтобы проголосовать')}</button>}
      </div>
    </form>
    </>
  );
}

/* ---------- impressions («Сен үшін») ---------- */

/** whether the personalized tab exists for this viewer: the switch, and a signed-in student */
function useRec(uid: number): boolean {
  return useConfigState().config.features.social_rec === true && uid > 0;
}

const FLUSH_MS = 15_000;
interface ImpressionLog { watch: (id: string) => (el: HTMLElement | null) => void; opened: (id: string) => void; start: () => () => void }

/** Logs what the student saw of one list (docs/SOCIAL_REC.md): a card that is half on screen for a second, the time it
    stays there and whether it was opened, in batches every 15 s and when the page is hidden or left (sendBeacon). */
function createImpressionLog(session: string): ImpressionLog {
  const tracker = new ImpressionTracker();
  const els = new Map<string, HTMLElement>();
  const ids = new Map<Element, string>();
  const refs = new Map<string, (el: HTMLElement | null) => void>();
  let io: IntersectionObserver | null = null;
  const flush = (leaving: boolean) => sendImpressions(session, tracker.flush(), leaving);
  return {
    // one stable ref callback per post, so React does not re-attach it on every render
    watch: id => {
      let f = refs.get(id);
      if (!f) {
        f = el => {
          const was = els.get(id);
          if (was && was !== el) { io?.unobserve(was); ids.delete(was); els.delete(id); tracker.hide(id); }
          if (el) { els.set(id, el); ids.set(el, id); io?.observe(el); }
        };
        refs.set(id, f);
      }
      return f;
    },
    opened: id => tracker.open(id),
    start: () => {
      const o = new IntersectionObserver(entries => {
        for (const e of entries) {
          const id = ids.get(e.target);
          if (!id) continue;
          // half of the card, or (a card taller than the screen) half of the screen
          const half = e.intersectionRatio >= 0.5 || (!!e.rootBounds && e.intersectionRect.height >= e.rootBounds.height / 2);
          if (e.isIntersecting && half) tracker.show(id); else tracker.hide(id);
        }
      }, { threshold: [0, 0.25, 0.5, 0.75, 1] });
      io = o;
      els.forEach(el => o.observe(el));
      tracker.resume();
      const timer = setInterval(() => flush(false), FLUSH_MS);
      const onVisible = () => { if (document.visibilityState === 'hidden') { tracker.pause(); flush(true); } else tracker.resume(); };
      const onLeave = () => { tracker.pause(); flush(true); };
      document.addEventListener('visibilitychange', onVisible);
      window.addEventListener('pagehide', onLeave);
      return () => {
        clearInterval(timer);
        document.removeEventListener('visibilitychange', onVisible);
        window.removeEventListener('pagehide', onLeave);
        o.disconnect();
        io = null;
        tracker.pause();
        flush(false);
      };
    },
  };
}

/** `session` is the server's feed session of the personalized tab, or a random id for any other list; null = off */
function useImpressionLog(session: string | null): ImpressionLog | null {
  const log = useMemo(() => (session && typeof IntersectionObserver !== 'undefined' ? createImpressionLog(session) : null), [session]);
  useEffect(() => log?.start(), [log]);
  return log;
}

/* ---------- reactions ---------- */

interface ReactCounts { up: number; down: number; likes: number }
interface ReactMy { vote: -1 | 0 | 1; liked: boolean }

/** `readOnly` (the write kill switch): the counts without buttons */
function Reactions({ variant, counts, my, onReact, small, readOnly }: { variant: ReactionVariant; counts: ReactCounts; my: ReactMy; onReact: (a: ReactAction) => void; small?: boolean; readOnly?: boolean }) {
  const { tt } = useApp();
  const v = reactionView(variant, counts, my);
  const s = small ? 16 : 18;
  if (readOnly) {
    return v.kind === 'votes'
      ? <span className="sf-ro"><span className="visually-hidden">{tt('Рейтинг', 'Рейтинг')} </span><span className="sf-score num">{v.score}</span></span>
      : <span className="sf-ro"><Icon n="heart" s={s} /><span className="visually-hidden">{tt('Ұнатқандар', 'Нравится')}:</span> <span className="num">{v.likes}</span></span>;
  }
  if (v.kind === 'votes') {
    return (
      <span className="sf-votes" role="group" aria-label={tt('Дауыс беру', 'Голосование')}>
        <button type="button" className="sf-act sf-up" aria-pressed={v.vote === 1} aria-label={tt('Жоғары дауыс', 'Голос за')}
          onClick={() => onReact({ type: 'vote', value: nextVote(v.vote, 1) })}><Icon n="up" s={s} /></button>
        <span className="sf-score num" aria-label={tt(`Рейтинг ${v.score}`, `Рейтинг ${v.score}`)}>{v.score}</span>
        <button type="button" className="sf-act sf-down" aria-pressed={v.vote === -1} aria-label={tt('Төмен дауыс', 'Голос против')}
          onClick={() => onReact({ type: 'vote', value: nextVote(v.vote, -1) })}><Icon n="down" s={s} /></button>
      </span>
    );
  }
  return (
    <button type="button" className="sf-act sf-like" aria-pressed={v.liked} aria-label={tt(`Ұнату, ${v.likes}`, `Нравится, ${v.likes}`)}
      onClick={() => onReact({ type: 'like', liked: !v.liked })}><Icon n="heart" s={s} /> <span className="num">{v.likes}</span></button>
  );
}

type Patch<T> = (f: (x: T) => T) => void;

/** optimistic reaction on a post: the reducer at once, the server's answer over it, the old counts back on an error */
function usePostReact(post: SocialPost, patch: Patch<SocialPost>, variant: ReactionVariant | null) {
  const { lang, toast } = useApp();
  const need = useNeedAccount();
  const fail = useSocialFail();
  // one request per kind at a time; a tap while one is in flight is remembered (latest only) and sent after it,
  // so the server ends in the state of the last tap, and only the answer to the newest tap is applied
  const live = useRef({ patch, lang, toast, fail, variant });
  useEffect(() => { live.current = { patch, lang, toast, fail, variant }; });
  const queue = useRef<{ id: string; q: ReturnType<typeof createReactQueue<ReactAction, Awaited<ReturnType<typeof socialApi.vote>>, { counts: SocialPost['counts']; my: SocialPost['my'] }>> } | null>(null);
  return useCallback((a: ReactAction) => {
    if (!need()) return;
    if (queue.current?.id !== post.id) {
      queue.current = { id: post.id, q: createReactQueue<ReactAction, Awaited<ReturnType<typeof socialApi.vote>>, { counts: SocialPost['counts']; my: SocialPost['my'] }>(
        x => x.type === 'vote' ? socialApi.vote(post.id, x.value, live.current.lang)
          : x.type === 'like' ? socialApi.like(post.id, x.liked, live.current.lang) : socialApi.save(post.id, x.saved, live.current.lang),
        {
          done: (x, r, last) => {
            if (last && r && r.counts && r.my) live.current.patch(p => withReaction(p, r));
            trackSocial('social_react', live.current.variant, { kind: x.type });
          },
          fail: (_x, e, snap) => {
            live.current.patch(p => ({ ...p, counts: snap.counts, my: snap.my }));
            live.current.toast(live.current.fail(e, 'react'));
          },
        },
      ) };
    }
    patch(p => reactReducer(p, a));
    queue.current.q(a, { counts: post.counts, my: post.my });
  }, [need, post.id, post.counts, post.my, patch]);
}

function share(id: string, title: string, tt: Tt, toast: (m: string) => void) {
  const url = postUrl(id);
  if (typeof navigator !== 'undefined' && navigator.share) {
    track('share_click', { kind: 'social', id, channel: 'native' });
    navigator.share({ title: title + ' — SIVA', url }).catch(() => { /* cancelled */ });
  } else {
    track('share_click', { kind: 'social', id, channel: 'copy' });
    copyText(url, toast, tt);
  }
}

/* ---------- report and the item menu ---------- */

const REASON_TEXT: Record<ReportReason, [string, string]> = {
  spam: ['Спам не жарнама', 'Спам или реклама'],
  abuse: ['Қорлау, дөрекілік', 'Оскорбления, грубость'],
  bullying: ['Буллинг: біреуді әдейі қудалау', 'Травля: целенаправленные нападки на человека'],
  personal_data: ['Жеке дерек: телефон, ЖСН, мекенжай', 'Личные данные: телефон, ИИН, адрес'],
  self_harm: ['Өзіне зиян келтіру не дағдарыс белгісі', 'Признаки самоповреждения или кризиса'],
  scam: ['Алаяқтық не жалған мүмкіндік', 'Мошенничество или фейковая возможность'],
  cheating: ['Емтихан жауабы, академиялық алаяқтық', 'Ответы на экзамен, академическое мошенничество'],
  wrong: ['Қате не ескі ақпарат', 'Неверная или устаревшая информация'],
  other: ['Басқа себеп', 'Другая причина'],
};

/** after a «self-harm» report: the reporter sees whom to call. POST /report answers 204 without saying whether the item
    was hidden (a channel post never is, a report of a new account does not count, Deviation 30), so the card promises
    only the review. The heading takes the focus when the card replaces the form. */
function CrisisCard({ onClose }: { onClose: () => void }) {
  const { tt } = useApp();
  const head = useRef<HTMLHeadingElement>(null);
  useEffect(() => { head.current?.focus(); }, []);
  const lines: Record<(typeof KZ_HELPLINES)[number], [string, string]> = {
    '150': ['Балалар мен жасөспірімдерге арналған ұлттық сенім телефоны', 'Национальный телефон доверия для детей и молодёжи'],
    '111': ['Отбасы, әйелдер мен балалар мәселелері бойынша байланыс орталығы', 'Контакт-центр по вопросам семьи, женщин и детей'],
    '112': ['Төтенше жағдай: өмірге қауіп болса', 'Экстренная служба: если есть угроза жизни'],
  };
  return (
    <div className="form sf-crisis" aria-labelledby="sfCrisisH">
      <h2 id="sfCrisisH" ref={head} tabIndex={-1}>{tt('Шағымыңыз қабылданды', 'Ваша жалоба принята')}</h2>
      <p className="small">{tt('Модератор тез арада қарайды. Егер біреу қазір қауіпте болса, күтпеңіз — осы нөмірлерге хабарласыңыз:', 'Модератор скоро проверит запись. Если кому-то угрожает опасность прямо сейчас, не ждите — позвоните:')}</p>
      <ul className="sf-helplines">
        {KZ_HELPLINES.map(n => (
          <li key={n}><a className="sf-helpline" href={`tel:${n}`}><b className="num">{n}</b><span className="small">{tt(lines[n][0], lines[n][1])}</span></a></li>
        ))}
      </ul>
      <p className="tiny muted">{tt('Досыңызға жазып, жанында болыңыз. Модераторлар тәулік бойы кезекшілік етпейді.', 'Напишите другу и побудьте рядом. Модераторы не дежурят круглосуточно.')}</p>
      <button className="btn block" type="button" onClick={onClose}>{tt('Жабу', 'Закрыть')}</button>
    </div>
  );
}

function ReportSheet({ target, id }: { target: 'post' | 'comment'; id: string }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const fail = useSocialFail();
  const [reason, setReason] = useState<ReportReason | ''>('');
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [crisis, setCrisis] = useState(false);
  if (crisis) return <CrisisCard onClose={closeSheet} />;
  return (
    <form className="form" onSubmit={async e => {
      e.preventDefault();
      if (!reason || busy) return;
      setBusy(true); setErr('');
      try {
        await socialApi.report(target, id, reason, note.trim().slice(0, SOCIAL_LIMITS.note), lang);
        if (reason === 'self_harm') { setCrisis(true); return; }
        closeSheet();
        toast(tt('Шағымыңыз қабылданды. Нәтижесін хабарламамен айтамыз.', 'Жалоба принята. Результат сообщим в уведомлениях.'));
      } catch (e2) { setErr(fail(e2, 'report')); } finally { setBusy(false); }
    }}>
      <h2>{tt('Шағымдану', 'Пожаловаться')}</h2>
      <div className="sf-reasons" role="radiogroup" aria-label={tt('Себебі', 'Причина')}>
        {REPORT_REASONS.map(k => (
          <label key={k} className="check"><input type="radio" name="sfReason" value={k} checked={reason === k} onChange={() => setReason(k)} /><span>{tt(REASON_TEXT[k][0], REASON_TEXT[k][1])}</span></label>
        ))}
      </div>
      <div className="field"><label htmlFor="sfRepNote">{tt('Толығырақ (міндетті емес)', 'Подробнее (необязательно)')}</label>
        <textarea className="input" id="sfRepNote" maxLength={SOCIAL_LIMITS.note} value={note} onChange={e => setNote(e.target.value)} /></div>
      <p className="tiny muted">{tt('Шағымданушының аты авторға ешқашан айтылмайды.', 'Автор никогда не узнает, кто пожаловался.')}</p>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!reason || busy}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </form>
  );
}

/* ---------- rules, the moderation note and the appeal ---------- */

/** «Ағын ережелері»: linked from the composer and from the moderation note */
function FeedRules() {
  const { tt } = useApp();
  return (
    <details className="sf-rules">
      <summary>{tt('Ағын ережелері', 'Правила ленты')}</summary>
      <ul className="small">
        <li>{tt('Қорлау, біреуді әдейі қудалау (буллинг), қорқыту жоқ.', 'Без оскорблений, травли и угроз.')}</li>
        <li>{tt('Өзіңіздің де, басқаның да телефонын, ЖСН-ін, мекенжайын жарияламаңыз: мұндай жазба модераторға кетеді.', 'Не публикуйте телефоны, ИИН и адреса — ни свои, ни чужие: такая запись уходит модератору.')}</li>
        <li>{tt('Емтихан билеттері мен жауаптарын жарияламаңыз, сатпаңыз.', 'Не публикуйте и не продавайте экзаменационные билеты и ответы.')}</li>
        <li>{tt('Жарнама, спам, жалған вакансия мен «кепілді грант» жоқ.', 'Без рекламы, спама, фейковых вакансий и «гарантированных грантов».')}</li>
        <li>{tt('Пән мен шешімді сынауға болады, адамды аты-жөнімен қаралауға болмайды.', 'Критиковать предмет и решения можно, порочить людей по имени — нельзя.')}</li>
        <li>{tt('Жазба жасырылса не өшірілсе, себебін хабарламадан көресіз және бір рет қайта қарауды сұрай аласыз.', 'Если запись скрыта или удалена, вы увидите причину в уведомлении и сможете один раз попросить пересмотреть.')}</li>
        <li>{tt('Кірген студенттер сізді «Аты Т.» деп көреді, кірмегендер — «Студент». Модераторлар авторды біледі.', 'Вошедшие студенты видят вас как «Имя Ф.», невошедшие — «Студент». Модераторы знают автора.')}</li>
        <li>{tt('SIVA — студенттердің бейресми қосымшасы, университеттің ресми қосымшасы емес.', 'SIVA — неофициальное студенческое приложение, не официальное приложение университета.')}</li>
      </ul>
    </details>
  );
}

function AppealSheet({ target, id, onDone }: { target: 'post' | 'comment'; id: string; onDone: () => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const fail = useSocialFail();
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <form className="form" onSubmit={async e => {
      e.preventDefault();
      if (busy) return;
      setBusy(true); setErr('');
      try {
        await socialApi.appeal(target, id, note.trim().slice(0, SOCIAL_LIMITS.note), lang);
        onDone();
        closeSheet();
        toast(tt('Қайта қарау сұралды. Әкімші шешімін хабарламамен айтамыз.', 'Пересмотр запрошен. Решение администратора придёт в уведомлениях.'));
      } catch (e2) { setErr(fail(e2, 'report')); } finally { setBusy(false); }
    }}>
      <h2>{tt('Қайта қарауды сұрау', 'Попросить пересмотреть')}</h2>
      <p className="small muted">{tt('Әр шешімге бір рет. Неге қате деп ойлайсыз — қысқаша жазыңыз.', 'Один раз на решение. Коротко напишите, почему считаете его ошибкой.')}</p>
      <div className="field"><label htmlFor="sfAppealNote">{tt('Түсіндірме (міндетті емес)', 'Пояснение (необязательно)')}</label>
        <textarea className="input" id="sfAppealNote" maxLength={SOCIAL_LIMITS.note} value={note} onChange={e => setNote(e.target.value)} /></div>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={busy}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </form>
  );
}

/** the author's view of a held or removed item: why, and «Қайта қарауды сұрау» once */
function ModerationNote({ m, target, id, removed, onAppealed }: { m: SocialModeration; target: 'post' | 'comment'; id: string; removed: boolean; onAppealed: () => void }) {
  const { tt, openSheet } = useApp();
  const why = m.reason ? tt(REASON_TEXT[m.reason][0], REASON_TEXT[m.reason][1]) : '';
  const text = removed
    ? tt(`Модератор өшірді. Себебі: ${why || 'ереже бұзу'}.`, `Удалено модератором. Причина: ${why || 'нарушение правил'}.`)
    : m.hold === 'reports' ? tt(`Шағымдардан кейін уақытша жасырылды. Себебі: ${why}. Модератор қарайды.`, `Временно скрыто после жалоб. Причина: ${why}. Модератор проверит.`)
      : m.hold === 'trust' ? tt('Жаңа аккаунттың алғашқы жазбалары модератор тексергеннен кейін шығады.', 'Первые записи нового аккаунта выходят после проверки модератором.')
        : m.reason === 'personal_data' ? tt('Мәтінде телефон нөмірі не ЖСН бар сияқты. Модератор тексергенше мұны тек сіз көресіз.', 'Похоже, в тексте есть номер телефона или ИИН. Пока модератор не проверит, это видите только вы.')
          : tt('Мәтінді сүзгі ұстады. Модератор тексергенше мұны тек сіз көресіз.', 'Текст задержан фильтром. Пока модератор не проверит, это видите только вы.');
  return (
    <div className="note sf-modnote" role="note">
      <p className="small">{text}</p>
      {m.appeal === 'open' ? <p className="small muted">{tt('Қайта қарау сұралды. Әкімші шешімін хабарламамен айтамыз.', 'Пересмотр запрошен. Решение администратора придёт в уведомлениях.')}</p> : null}
      {m.appeal === 'upheld' ? <p className="small muted">{tt('Қайта қаралды: шешім өзгеріссіз қалды.', 'Пересмотрено: решение оставлено в силе.')}</p> : null}
      {m.can_appeal ? (
        <button type="button" className="btn secondary sf-appeal" onClick={() => openSheet(<AppealSheet target={target} id={id} onDone={onAppealed} />)}>
          {tt('Қайта қарауды сұрау', 'Попросить пересмотреть')}
        </button>
      ) : null}
      <FeedRules />
    </div>
  );
}

const appealed = (m: SocialModeration): SocialModeration => ({ ...m, appeal: 'open', can_appeal: false });

/** «⋯»: copy the link, «Қызық емес» (a post of the personalized tab), hide the author and report (others' items),
    delete (own items). «Қызық емес» only teaches «Сен үшін»; hiding the author removes them from every list. */
function ItemMenu({ target, id, mine, onDelete, mute, onHide }: {
  target: 'post' | 'comment'; id: string; mine: boolean; onDelete: () => void; mute?: { label: string; run: () => void }; onHide?: () => void;
}) {
  const { tt, toast, openSheet, closeSheet } = useApp();
  const need = useNeedAccount();
  return (
    <div className="sf-menu">
      <h2>{target === 'post' ? tt('Жазба', 'Запись') : tt('Пікір', 'Комментарий')}</h2>
      {target === 'post' ? (
        <button type="button" className="row" onClick={() => { closeSheet(); copyText(postUrl(id), toast, tt); }}>
          <span className="ico"><Icon n="link" /></span><span className="row-main"><span className="row-title">{tt('Сілтемені көшіру', 'Копировать ссылку')}</span></span>
        </button>
      ) : null}
      {onHide && !mine ? (
        <button type="button" className="row" onClick={() => { closeSheet(); onHide(); }}>
          <span className="ico"><Icon n="x" /></span><span className="row-main"><span className="row-title">{tt('Қызық емес', 'Не интересно')}</span>
            <span className="row-sub">{tt('Мұндай жазбалар азырақ ұсынылады', 'Такие записи будут предлагаться реже')}</span></span>
        </button>
      ) : null}
      {!mine && mute ? (
        <button type="button" className="row" onClick={() => { closeSheet(); mute.run(); }}>
          <span className="ico"><Icon n="hide" /></span><span className="row-main"><span className="row-title">{mute.label}</span></span>
        </button>
      ) : null}
      {!mine ? (
        <button type="button" className="row" onClick={() => { if (need()) openSheet(<ReportSheet target={target} id={id} />); }}>
          <span className="ico"><Icon n="flag" /></span><span className="row-main"><span className="row-title">{tt('Шағымдану', 'Пожаловаться')}</span></span>
        </button>
      ) : (
        <button type="button" className="row" onClick={() => openSheet(<ConfirmSheet msg={target === 'post' ? tt('Жазбаны өшіру керек пе?', 'Удалить запись?') : tt('Пікірді өшіру керек пе?', 'Удалить комментарий?')} yes={onDelete} />)}>
          <span className="ico bad"><Icon n="trash" /></span><span className="row-main"><span className="row-title">{tt('Өшіру', 'Удалить')}</span></span>
        </button>
      )}
    </div>
  );
}

/** hides the author of a post or a comment: the caller drops what it shows of them (`hidden`), the toast offers
    «Қайтару», which removes the mute and lets the caller put it back (`restored`) */
function useMute() {
  const { tt, lang, toast } = useApp();
  const need = useNeedAccount();
  const fail = useSocialFail();
  return useCallback(async (target: MuteTarget, channel: boolean, hidden: () => void, restored: () => void) => {
    if (!need()) return;
    let m: SocialMute;
    try { m = (await socialApi.mute(target, lang)).mute; } catch (e) { toast(fail(e, 'react')); return; }
    hidden();
    toast(channel ? tt('Арна жасырылды', 'Канал скрыт') : tt('Пайдаланушы жасырылды', 'Пользователь скрыт'), {
      label: tt('Қайтару', 'Вернуть'),
      run: () => { socialApi.unmute(m.id, lang).then(restored, e => toast(errText(e))); },
    });
  }, [need, lang, toast, tt, fail]);
}

/** «Тағы N арнада»: the other channels that posted the same opportunity, opened on demand */
function AlsoIn({ post }: { post: SocialPost }) {
  const { tt } = useApp();
  const [open, setOpen] = useState(false);
  const links = alsoInLinks(post);
  if (!links.length) return null;
  const listId = `sfa-${post.id}`;
  return (
    <div className="sf-also">
      <button type="button" className="link-btn sf-also-btn" aria-expanded={open} aria-controls={listId} onClick={() => setOpen(o => !o)}>
        <Icon n="layers" s={14} /> {tt(`Тағы ${links.length} арнада`, `Ещё в каналах: ${links.length}`)}
      </button>
      {open ? (
        <ul id={listId} className="sf-also-list tiny">
          {links.map(l => <li key={l.name}>{l.href ? <a href={l.href} target="_blank" rel={UGC_REL}>{l.name}</a> : <span>{l.name}</span>}</li>)}
        </ul>
      ) : null}
    </div>
  );
}

/* ---------- the post card ---------- */

function PostCard({ post, variant, patch, onTopic, detail, onDeleted, onMuted, onUnmuted, onHide, watch, onOpen }: {
  post: SocialPost; variant: ReactionVariant | null; patch: Patch<SocialPost>; onTopic?: (slug: string) => void; detail?: boolean; onDeleted: () => void;
  onMuted?: () => void; onUnmuted?: () => void;
  /** «Қызық емес» (the personalized tab) */
  onHide?: () => void;
  /** the impression log: the card's element, and «the student opened it» */
  watch?: (el: HTMLElement | null) => void; onOpen?: () => void;
}) {
  const { tt, lang, toast, openSheet, go } = useApp();
  const why = detail ? '' : whyText(post.why, lang);
  const muteAuthor = useMute();
  const channel = post.author.type === 'channel';
  const mute = {
    label: channel ? tt('Бұл арнаны жасыру', 'Скрыть канал') : tt('Бұл пайдаланушыны жасыру', 'Скрыть пользователя'),
    run: () => void muteAuthor({ post_id: post.id }, channel, () => onMuted?.(), () => onUnmuted?.()),
  };
  const topicTitle = useTopicTitle();
  const react = usePostReact(post, patch, variant);
  const open = () => go('feed:' + post.id);
  const titleText = post.title || '';
  const del = async () => {
    try { await socialApi.remove(post.id, lang); toast(tt('Жазба өшірілді', 'Запись удалена')); onDeleted(); } catch (e) { toast(errText(e)); }
  };
  const headId = `sfp-${post.id}`;
  const topicTag = (where: string) => (onTopic
    ? <button type="button" className={`sf-topic ${where}`} onClick={() => onTopic(post.topic.slug)}>{topicTitle(post.topic)}</button>
    : <span className={`sf-topic ${where}`}>{topicTitle(post.topic)}</span>);
  const linkHref = post.link ? safeHref(post.link.url) : null;
  const sourceHref = post.kind === 'channel' ? safeHref(post.source_url) : null;
  // a pending or hidden post takes no reactions (the server refuses them); the write kill switch shows the counts only
  const live = post.status === 'published';
  const writable = useConfigState().config.socialWrite;
  return (
    <article ref={watch} className={`sf-card${detail ? ' detail' : ''}`} aria-labelledby={titleText ? headId : undefined} aria-label={titleText ? undefined : post.author.name}
      // «opened» for the impression log: the post page, «толығырақ» or the post's link
      onClickCapture={onOpen ? e => { if ((e.target as HTMLElement).closest?.('.sf-title a, .sf-time, .sf-more, .sf-open, .sf-linkcard')) onOpen(); } : undefined}>
      {/* the feed: the avatar in its own column, the post beside it (Threads); the post page: the avatar in the header row */}
      {detail ? null : <div className="sf-side"><Avatar a={post.author} /></div>}
      <div className="sf-main">
        {why ? <p className="tiny muted sf-why"><Icon n="spark" s={12} /> {tt(`Неге көрсетілді: ${why}`, `Почему показано: ${why}`)}</p> : null}
        <header className="sf-head">
          {detail ? <Avatar a={post.author} /> : null}
          <span className="sf-meta">
            <AuthorName a={post.author} />
            {/* «name › topic» on one line from 640px; a phone moves the topic under the title (topicTag below) */}
            <span className="sf-chev sf-wide" aria-hidden="true"><Icon n="chev" s={12} /></span>
            {topicTag('sf-wide')}
            <span className="sf-dot" aria-hidden="true">·</span>
            {detail ? <span className="sf-time"><Ago iso={post.created_at} /></span> : <ViewLink to={'feed:' + post.id} className="sf-time"><Ago iso={post.created_at} /></ViewLink>}
          </span>
          <button type="button" className="sf-act sf-dots" aria-label={tt('Тағы әрекеттер', 'Ещё действия')} aria-haspopup="dialog"
            onClick={() => openSheet(<ItemMenu target="post" id={post.id} mine={post.my.is_author} onDelete={del} mute={mute} onHide={onHide} />)}><Icon n="more" s={18} /></button>
        </header>
        {titleText ? (detail
          ? <h1 id={headId} className="sf-title">{titleText}</h1>
          : <h2 id={headId} className="sf-title"><ViewLink to={'feed:' + post.id}>{titleText}</ViewLink></h2>) : null}
        {/* the topic as a flair (phones), the moderation state and the deadline as plain small labels */}
        {(
          <div className="sf-flags">
            {topicTag('sf-narrow')}
            {post.status === 'pending' ? <span className="badge b-sun">{tt('Модерацияда', 'На модерации')}</span> : null}
            {post.status === 'removed' ? <span className="badge b-bad">{tt('Жасырылған', 'Скрыто')}</span> : null}
            <Deadline ymd={post.deadline} />
          </div>
        )}
        {post.moderation && post.my.is_author ? (
          <ModerationNote m={post.moderation} target="post" id={post.id} removed={post.status === 'removed'}
            onAppealed={() => patch(p => (p.moderation ? { ...p, moderation: appealed(p.moderation) } : p))} />
        ) : null}
        <Body text={post.body} clamp={!detail} />
        <Images post={post} />
        <PollBlock post={post} patch={patch} variant={variant} />
        {post.link && linkHref ? (
          <a className="sf-linkcard" href={linkHref} target="_blank" rel={UGC_REL}>
            <span className="sf-linkcard-ico" aria-hidden="true"><Icon n="link" s={16} /></span>
            <span className="sf-linkcard-main"><span className="tiny muted">{post.link.domain || shortUrl(linkHref)}</span><b>{post.link.title || shortUrl(linkHref)}</b></span>
            <Icon n="ext" s={16} />
          </a>
        ) : null}
        {sourceHref || alsoInLinks(post).length ? (
          <div className="sf-origin">
            {sourceHref ? <p className="tiny muted sf-source">{tt('Дереккөз', 'Источник')}: <a href={sourceHref} target="_blank" rel={UGC_REL}>{shortUrl(sourceHref)}</a></p> : null}
            <AlsoIn post={post} />
          </div>
        ) : null}
        <div className="sf-actions">
          {variant && live ? <Reactions variant={variant} counts={post.counts} my={post.my} onReact={react} readOnly={!writable} /> : null}
          <button type="button" className="sf-act sf-open" aria-label={tt(`Пікірлер, ${post.counts.comments}`, `Комментарии, ${post.counts.comments}`)}
            onClick={() => { if (detail) document.getElementById('sfCommentBox')?.focus(); else open(); }}>
            <Icon n="chat" s={18} /> <span className="num">{post.counts.comments}</span>
          </button>
          <button type="button" className="sf-act" aria-label={tt('Бөлісу', 'Поделиться')} onClick={() => share(post.id, titleText || post.author.name, tt, toast)}><Icon n="share" s={18} /></button>
          <span className="sf-gap" />
          {live ? (
            <button type="button" className="sf-act sf-save" aria-pressed={post.my.saved} aria-label={post.my.saved ? tt('Сақталғаннан алу', 'Убрать из сохранённых') : tt('Сақтау', 'Сохранить')}
              onClick={() => react({ type: 'save', saved: !post.my.saved })}><Icon n="bookmark" s={18} /></button>
          ) : null}
        </div>
      </div>
    </article>
  );
}

/* ---------- feed ---------- */

/** `personalized`: the answer of the «Сен үшін» tab said so (false = the plain feed: personalization is switched off);
    `session`: the id the impressions of this list are logged under (the server's for a personalized ranking) */
const NONE: ReadonlySet<string> = new Set();
interface ListState { key: string; posts: SocialPost[]; next: string | null; err: string; off: boolean; personalized: boolean; session: string | null }

function Feed({ topics: initial, uid }: { topics: SocialTopic[]; uid: number }) {
  const { tt, lang, openSheet, toast } = useApp();
  const acc = useAccount();
  // SOCIAL_WRITE_ENABLED=false (the kill switch): reading only, no composer
  const writable = useConfigState().config.socialWrite;
  const need = useNeedAccount();
  const topicTitle = useTopicTitle();
  const [topics, setTopics] = useState(initial);
  const rec = useRec(uid);
  // «Сен үшін» is where a signed-in student starts; everyone else starts in the common feed
  const [picked, setTopic] = useState<FeedTopic | null>(null);
  const topic: FeedTopic = picked === 'foryou' && !rec ? 'all' : picked ?? (rec ? 'foryou' : 'all');
  const forYou = topic === 'foryou';
  // posts the student marked «Қызық емес» in this list: a line with «Қайтару» stays in their place (another list, a
  // reload or another tab starts clean: the marks belong to the list they were made in)
  const [hiddenIn, setHidden] = useState<{ key: string; ids: ReadonlySet<string> }>(() => ({ key: '', ids: new Set() }));
  const [sort, setSort] = useState<FeedSort>('hot');
  const [period, setPeriod] = useState<FeedPeriod>('week');
  const [rev, setRev] = useState(0);
  const [st, setSt] = useState<ListState | null>(null);
  const [busy, setBusy] = useState(false);
  // after a failed page the list stops loading by itself; «Тағы көрсету» tries again
  const [paused, setPaused] = useState(false);
  const busyRef = useRef(false);
  const variant = useVariant();
  const viewed = useRef(false);
  const key = JSON.stringify([topic, sort, sort === 'top' ? period : '', rev]);
  const hidden: ReadonlySet<string> = hiddenIn.key === key ? hiddenIn.ids : NONE;

  useEffect(() => {
    const ac = new AbortController();
    socialApi.feed({ topic, sort, period }, lang, ac.signal).then(
      r => {
        rememberVariant(r.reaction_variant);
        const personalized = topic === 'foryou' && r.personalized === true;
        setSt({ key, posts: Array.isArray(r.posts) ? r.posts : [], next: r.next_cursor ?? null, err: '', off: false, personalized,
          session: rec ? (personalized && r.session_id ? r.session_id : topic === 'foryou' ? null : viewSessionId()) : null });
        setPaused(false);
        if (!viewed.current) { viewed.current = true; trackSocial('social_feed_view', r.reaction_variant, { topic, sort }); }
      },
      e => {
        if (ac.signal.aborted) return;
        // a 404 of the personalized tab (FEATURE_SOCIAL_REC turned off meanwhile) is not the feed being off: the common feed
        if (topic === 'foryou' && isOff(e)) { setTopic('all'); return; }
        setSt({ key, posts: [], next: null, err: errText(e), off: isOff(e), personalized: false, session: null });
      },
    );
    return () => ac.abort();
  }, [key, topic, sort, period, lang, rec]);

  const cur = st?.key === key ? st : null;
  const log = useImpressionLog(cur?.session ?? null);
  const posts = cur?.posts ?? [];
  const next = cur?.next ?? null;
  // the latest values for the observer's callback, so the observer is not re-created on every state change
  const page = useRef({ next, topic, sort, period, lang, key });
  useEffect(() => { page.current = { next, topic, sort, period, lang, key }; });
  const loadMore = useCallback(async () => {
    const q = page.current;
    if (!q.next || busyRef.current) return;
    busyRef.current = true;
    setBusy(true);
    try {
      const r = await socialApi.feed({ topic: q.topic, sort: q.sort, period: q.period, cursor: q.next }, q.lang);
      rememberVariant(r.reaction_variant);
      setSt(s => (s && s.key === q.key ? { ...s, posts: mergePage(s.posts, r.posts ?? []), next: r.next_cursor ?? null } : s));
    } catch (e) {
      setPaused(true);
      toast(errText(e));
    } finally { busyRef.current = false; setBusy(false); }
  }, [toast]);

  // the next page loads when the end of the list comes into view; the button stays for keyboards, old browsers and
  // after an error (the observer is off then, so a failing page is not asked for again and again)
  const sentinel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = sentinel.current;
    if (!el || !next || paused || typeof IntersectionObserver === 'undefined') return;
    const io = new IntersectionObserver(es => { if (es.some(x => x.isIntersecting)) void loadMore(); }, { rootMargin: '400px 0px' });
    io.observe(el);
    return () => io.disconnect();
  }, [next, paused, loadMore]);

  const patchPost = (id: string): Patch<SocialPost> => f => setSt(s => (s ? { ...s, posts: s.posts.map(p => (p.id === id ? f(p) : p)) } : s));
  const dropPost = (id: string) => setSt(s => (s ? { ...s, posts: s.posts.filter(p => p.id !== id) } : s));
  // a muted author leaves the list at once; «Қайтару» puts the posts back where they were (pages loaded since stay)
  // (only into the list they were taken from: after a switch of the tab or the sort the undo restores nothing here)
  const beforeMute = useRef<{ key: string; posts: SocialPost[] } | null>(null);
  const muted = (p: SocialPost) => setSt(s => { if (!s) return s; beforeMute.current = { key: s.key, posts: s.posts }; return { ...s, posts: withoutAuthor(s.posts, p) }; });
  const unmuted = () => {
    const before = beforeMute.current;
    beforeMute.current = null;
    if (before) setSt(s => (s && s.key === before.key ? { ...s, posts: mergePage(before.posts, s.posts) } : s));
  };
  const openMutes = () => { if (need()) openSheet(<MutesSheet onChange={() => setRev(x => x + 1)} />); };
  const setHide = async (id: string, on: boolean) => {
    const mark = (v: boolean) => setHidden(h => {
      // an answer that comes back after the student moved to another list changes nothing there
      if (page.current.key !== key) return h;
      const n = new Set(h.key === key ? h.ids : NONE);
      if (v) n.add(id); else n.delete(id);
      return { key, ids: n };
    });
    mark(on);
    try { await socialApi.hide(id, on, lang); } catch (e) { mark(!on); toast(errText(e)); }
  };
  const compose = () => {
    if (!need()) return;
    openSheet(<Composer topics={topics} topic={topic !== 'all' && topic !== 'following' && topic !== 'foryou' ? topic : ''} variant={variant}
      onCreated={p => setSt(s => (s ? { ...s, posts: [p, ...s.posts.filter(x => x.id !== p.id)] } : s))} />);
  };
  const pickTopic = (t: FeedTopic) => {
    if (t === 'following' && !need()) return;
    setTopic(t);
  };
  const cTopic = topics.find(x => x.slug === topic) ?? null;
  const follow = async (t: SocialTopic) => {
    if (!need()) return;
    const on = !t.followed;
    const set = (v: boolean) => {
      const n = topics.map(x => (x.slug === t.slug ? { ...x, followed: v } : x));
      setTopics(n);
      setProbeTopics(uid, n);
    };
    set(on);
    try { const r = await socialApi.follow(t.slug, on, lang); set(!!r.followed); if (topic === 'following') setRev(x => x + 1); }
    catch (e) { set(!on); toast(errText(e)); }
  };

  if (cur?.off) return <NotFound />;
  const mutesBtn = uid > 0 ? (
    <button type="button" className="sf-act sf-mutes-btn" aria-haspopup="dialog" aria-label={tt('Жасырылғандар', 'Скрытые')} title={tt('Жасырылғандар', 'Скрытые')} onClick={openMutes}><Icon n="hide" s={18} /></button>
  ) : null;
  const meName = acc.user?.name?.trim() || '';
  return (
    <>
      {/* the feed's own header: «Сен үшін / Ортақ / Жазылғандар» tabs stay at the top while the list scrolls (Threads) */}
      <div className="sf-bar">
        <div className="sf-tabs" role="group" aria-label={tt('Лента', 'Лента')}>
          {rec ? <button className="sf-tab" type="button" aria-pressed={forYou} onClick={() => pickTopic('foryou')}>{tt('Сен үшін', 'Для вас')}</button> : null}
          <button className="sf-tab" type="button" aria-pressed={topic === 'all'} onClick={() => pickTopic('all')}>{tt('Ортақ', 'Общая')}</button>
          <button className="sf-tab" type="button" aria-pressed={topic === 'following'} onClick={() => pickTopic('following')}>{tt('Жазылғандар', 'Подписки')}</button>
        </div>
      </div>
      <div className="sf-chips" role="group" aria-label={tt('Тақырыптар', 'Темы')}>
        {topics.map(t => <button key={t.slug} className="sf-chip" type="button" aria-pressed={topic === t.slug} onClick={() => pickTopic(t.slug)}><span>{topicTitle(t)}</span></button>)}
      </div>
      {writable ? (
        // «what's new?»: the composer's entry as a row of the feed, with the student's own avatar
        <button className="sf-entry" type="button" aria-label={tt('Пост жазу', 'Написать пост')} onClick={compose}>
          {meName
            ? <Avatar a={{ type: 'user', name: meName, handle: null, avatar_url: null, verified: false }} />
            : <span className="sf-ava anon" aria-hidden="true"><Icon n="user" s={20} /></span>}
          <span className="sf-entry-ph" aria-hidden="true">{tt('Ойыңызбен бөлісіңіз…', 'Поделитесь мыслью…')}</span>
          <span className="sf-entry-btn" aria-hidden="true">{tt('Пост жазу', 'Написать пост')}</span>
        </button>
      ) : <p className="note sf-paused" role="status">{tt('Ағынға жазу уақытша тоқтатылды. Оқуға болады — сәлден соң қайта келіңіз.', 'Публикация в ленте временно приостановлена. Читать можно — загляните чуть позже.')}</p>}
      {cTopic ? (
        <div className="sf-topicbar" role="group" aria-label={topicTitle(cTopic)}>
          <span className={`sf-ava ch t${avaTone(cTopic.slug)}`} aria-hidden="true">{topicTitle(cTopic).match(/[\p{L}\p{N}]/u)?.[0]?.toUpperCase() ?? '#'}</span>
          <span className="sf-topicbar-main"><b>{topicTitle(cTopic)}</b><span className="tiny muted">{tt(`${cTopic.post_count} жазба`, `Записей: ${cTopic.post_count}`)}</span></span>
          <button type="button" className={`btn ${cTopic.followed ? 'ghost' : ''} sf-follow`} aria-pressed={cTopic.followed} onClick={() => void follow(cTopic)}>
            {cTopic.followed ? <><Icon n="check" s={16} /> {tt('Жазылдыңыз', 'Вы подписаны')}</> : <><Icon n="plus" s={16} /> {tt('Жазылу', 'Подписаться')}</>}
          </button>
        </div>
      ) : null}
      {forYou ? (
        // the server orders this tab: no sort controls (the hidden-authors list is still at hand). With personalization
        // switched off it is the plain feed, and says so
        <>
          {mutesBtn ? <div className="sf-tools sf-foryoubar"><span className="tiny muted sf-tools-note">{tt('Сізге ұсынылғандар', 'Рекомендовано вам')}</span>{mutesBtn}</div> : null}
          {cur && !cur.err && !cur.personalized ? (
            <p className="note sf-recoff">{tt('Жекелендірілген ұсыныстар өшірулі, сондықтан мұнда жалпы лента көрсетіледі.', 'Персональные рекомендации выключены, поэтому здесь показана общая лента.')}{' '}
              <ViewLink to="settings?s=privacy">{tt('Баптауларда қосу', 'Включить в настройках')}</ViewLink></p>
          ) : null}
        </>
      ) : (
        <div className="sf-tools">
          <Seg filter className="sf-sort" label={tt('Сұрыптау', 'Сортировка')} cur={sort} onPick={k => setSort(k as FeedSort)}
            items={[['hot', tt('Ыстық', 'Горячее')], ['new', tt('Жаңа', 'Новое')], ['top', tt('Үздік', 'Лучшее')]]} />
          {sort === 'top' ? (
            <select className="input sf-period" aria-label={tt('Кезең', 'Период')} value={period} onChange={e => setPeriod(e.target.value as FeedPeriod)}>
              <option value="day">{tt('Тәулік', 'Сутки')}</option>
              <option value="week">{tt('Апта', 'Неделя')}</option>
              <option value="month">{tt('Ай', 'Месяц')}</option>
              <option value="all">{tt('Барлық уақыт', 'Всё время')}</option>
            </select>
          ) : null}
          <span className="sf-gap" />
          {mutesBtn}
        </div>
      )}
      {!cur ? <Skeleton /> : cur.err ? <ErrorState kind="" err={cur.err} retry={() => setRev(x => x + 1)} /> : posts.length ? (
        <div className="sf-list" aria-label={tt('Жазбалар', 'Записи')}>
          {posts.map(p => cur.personalized && hidden.has(p.id) ? (
            <div key={p.id} className="sf-hidden" role="status">
              <span className="small muted">{tt('Жазба жасырылды. Мұндайлар азырақ ұсынылады.', 'Запись скрыта. Такие будут предлагаться реже.')}</span>
              <button type="button" className="link-btn" onClick={() => void setHide(p.id, false)}>{tt('Қайтару', 'Вернуть')}</button>
            </div>
          ) : (
            <PostCard key={p.id} post={p} variant={variant} patch={patchPost(p.id)} onTopic={pickTopic} onDeleted={() => dropPost(p.id)}
              onMuted={() => muted(p)} onUnmuted={unmuted}
              watch={log?.watch(p.id)} onOpen={log ? () => log.opened(p.id) : undefined}
              onHide={cur.personalized ? () => void setHide(p.id, true) : undefined} />
          ))}
        </div>
      ) : (
        <div className="empty sf-empty"><span className="sf-empty-ico" aria-hidden="true"><Icon n="chat" s={24} /></span>
          <b>{topic === 'following' ? tt('Жазылған тақырыптарда әзірге жазба жоқ.', 'В ваших подписках пока нет записей.') : tt('Әзірге жазба жоқ. Бірінші болып жазыңыз.', 'Пока нет записей. Напишите первым.')}</b>
          {topic === 'following' ? <span className="small muted">{tt('Тақырыпты ашып, «Жазылу» батырмасын басыңыз.', 'Откройте тему и нажмите «Подписаться».')}</span> : null}
          {writable ? <button className="btn secondary" type="button" onClick={compose}>{tt('Пост жазу', 'Написать пост')}</button> : null}</div>
      )}
      {cur?.next ? (
        <>
          <div ref={sentinel} className="sf-sentinel" aria-hidden="true" />
          <button className="btn ghost block sf-more-btn" type="button" disabled={busy} onClick={() => { setPaused(false); void loadMore(); }}>{busy ? tt('Жүктеліп жатыр…', 'Загрузка…') : tt('Тағы көрсету', 'Показать ещё')}</button>
        </>
      ) : null}
      {writable ? <button className="sf-fab" type="button" aria-label={tt('Пост жазу', 'Написать пост')} onClick={compose}><Icon n="edit" s={22} /></button> : null}
    </>
  );
}

/* ---------- hidden authors (sheet) ---------- */

/** «Жасырылғандар»: the channels and students the viewer hid, each with «Қайтару» */
function MutesSheet({ onChange }: { onChange: () => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const [list, setList] = useState<SocialMute[] | null>(null);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState('');
  const [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    socialApi.mutes(lang).then(r => { if (live) { setList(Array.isArray(r.mutes) ? r.mutes : []); setErr(''); } }, e => { if (live) setErr(errText(e)); });
    return () => { live = false; };
  }, [lang, rev]);
  const restore = async (m: SocialMute) => {
    if (busy) return;
    setBusy(m.id);
    try {
      await socialApi.unmute(m.id, lang);
      setList(l => (l ? l.filter(x => x.id !== m.id) : l));
      onChange();
      toast(tt(`${m.name} қайтарылды`, `${m.name}: снова в ленте`));
    } catch (e) { toast(errText(e)); } finally { setBusy(''); }
  };
  return (
    <div className="sf-menu sf-mutes">
      <h2>{tt('Жасырылғандар', 'Скрытые')}</h2>
      <p className="small muted">{tt('Бұл арналар мен пайдаланушылардың жазбалары сіздің лентаңызда көрсетілмейді.', 'Записи этих каналов и пользователей не показываются в вашей ленте.')}</p>
      {err && !list ? <ErrorState kind="" err={err} retry={() => setRev(x => x + 1)} /> : !list ? <Loading /> : list.length ? (
        <ul className="sf-mutes-list">
          {list.map(m => (
            <li key={m.id} className="sf-mute">
              <Avatar a={{ type: m.type, name: m.name, handle: m.handle, avatar_url: m.avatar_url, verified: false }} small />
              <span className="sf-mute-main"><b>{m.name}</b><span className="tiny muted">{m.type === 'channel' ? tt('Арна', 'Канал') : tt('Пайдаланушы', 'Пользователь')}</span></span>
              <button type="button" className="btn ghost sf-mute-undo" disabled={busy === m.id} onClick={() => void restore(m)}
                aria-label={tt(`${m.name} — қайтару`, `${m.name} — вернуть`)}>{tt('Қайтару', 'Вернуть')}</button>
            </li>
          ))}
        </ul>
      ) : <p className="small muted">{tt('Жасырылған арна не пайдаланушы жоқ. Оны жазбаның ⋯ мәзірінен жасауға болады.', 'Скрытых каналов и пользователей нет. Скрыть можно в меню ⋯ у записи.')}</p>}
      <button className="btn block secondary" type="button" onClick={closeSheet}>{tt('Жабу', 'Закрыть')}</button>
    </div>
  );
}

/* ---------- composer (sheet) ---------- */

interface Pic { id: string; preview: string }

function Composer({ topics, topic, variant, onCreated }: { topics: SocialTopic[]; topic: string; variant: ReactionVariant | null; onCreated: (p: SocialPost) => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const topicTitle = useTopicTitle();
  const fail = useSocialFail();
  const blank: PostDraft = { topic, title: '', body: '', link: '', poll: false, options: ['', ''], days: 3 };
  const [d, setD] = useState<PostDraft>(blank);
  const [pics, setPics] = useState<Pic[]>([]);
  const [up, setUp] = useState(0);
  const [tried, setTried] = useState(false);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState(false);
  const [me, setMe] = useState<SocialMe | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const draft = useDraft('social.post', d, setD);
  useEffect(() => { let live = true; socialApi.me(lang).then(m => { if (live) setMe(m); }, () => undefined); return () => { live = false; }; }, [lang]);
  const lock = trustLock(me);
  // links and images are locked separately (me.limits.links / .images). A link restored from a draft while links are
  // locked stays visible and editable, so it can be cleared, but it is neither checked nor sent
  const linkLocked = !!lock?.links;
  const imagesLocked = !!lock?.images;
  const sendable: PostDraft = linkLocked ? { ...d, link: '' } : d;
  const picsRef = useRef(pics);
  useEffect(() => { picsRef.current = pics; }, [pics]);
  useEffect(() => () => picsRef.current.forEach(p => URL.revokeObjectURL(p.preview)), []);
  const set = (p: Partial<PostDraft>) => setD(x => ({ ...x, ...p }));
  const issues = draftIssues(sendable, pics.length, up);
  const show = (k: string) => issues.includes(k as never) && (tried || (k === 'link' && !!d.link.trim()) || (k === 'body_long') || (k === 'title') || (k === 'poll_long') || (k === 'poll_dup'));
  const n = Array.from(d.body.trim()).length;
  const opts = pollInputs(d);
  const focusLater = (id: string) => requestAnimationFrame(() => document.getElementById(id)?.focus());
  const setOpt = (i: number, v: string) => set({ options: opts.map((o, j) => (j === i ? v : o)) });
  const dayLabel = (n: PollDays) => (n === 1 ? tt('1 күн', '1 день') : n === 3 ? tt('3 күн', '3 дня') : tt('7 күн', '7 дней'));

  const pick = async (files: FileList | null) => {
    if (!files) return;
    setErr('');
    for (const file of Array.from(files).slice(0, SOCIAL_LIMITS.images - pics.length - up)) {
      if (!imageTypeOk(file.type) && !file.type.startsWith('image/')) { setErr(tt('Тек JPEG, PNG не WebP сурет', 'Только изображения JPEG, PNG или WebP')); continue; }
      setUp(x => x + 1);
      try {
        const blob = await shrinkPhoto(file);
        const r = await socialApi.upload(blob, 'photo.jpg', lang);
        setPics(ps => (ps.length < SOCIAL_LIMITS.images ? [...ps, { id: r.id, preview: URL.createObjectURL(blob) }] : ps));
      } catch (e) { setErr(fail(e, 'image', tt('Сурет жүктелмеді', 'Изображение не загрузилось'))); } finally { setUp(x => x - 1); }
    }
    if (fileRef.current) fileRef.current.value = '';
  };

  if (pending) {
    return (
      <div className="form sf-pending" role="status">
        <h2>{tt('Жазба модерацияда', 'Запись на модерации')}</h2>
        <p className="small">{tt('Модератор тексерген соң жазбаңыз лентада бәріне көрінеді. Әзірге оны тек сіз көресіз.', 'После проверки модератором запись появится в ленте для всех. Пока её видите только вы.')}</p>
        <button className="btn block" type="button" onClick={closeSheet}>{tt('Түсінікті', 'Понятно')}</button>
      </div>
    );
  }
  return (
    <form className="form sf-composer" noValidate onSubmit={async e => {
      e.preventDefault();
      setTried(true);
      if (issues.length || busy) return;
      setBusy(true); setErr('');
      try {
        const r = await socialApi.create(draftBody(sendable, imagesLocked ? [] : pics.map(p => p.id)), lang);
        draft.clear();
        onCreated(r.post);
        trackSocial('social_post_create', variant, {});
        if (r.post.status === 'pending') setPending(true);
        else { closeSheet(); toast(tt('Жарияланды', 'Опубликовано')); }
      } catch (e2) { setErr(fail(e2, 'post')); } finally { setBusy(false); }
    }}>
      <h2>{tt('Жаңа пост', 'Новый пост')}</h2>
      <div className="field"><label htmlFor="sfTopic">{tt('Тақырып', 'Тема')}</label>
        <select className="input" id="sfTopic" value={d.topic} onChange={e => set({ topic: e.target.value })} aria-invalid={show('topic')} aria-describedby={show('topic') ? 'sfTopicErr' : undefined}>
          <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
          {topics.map(t => <option key={t.slug} value={t.slug}>{topicTitle(t)}</option>)}
        </select>
        {show('topic') ? <span id="sfTopicErr" className="small urgent" role="alert">{tt('Тақырыпты таңдаңыз', 'Выберите тему')}</span> : null}</div>
      <div className="field"><label htmlFor="sfTitle">{tt('Тақырыбы (міндетті емес)', 'Заголовок (необязательно)')}</label>
        <input className="input" id="sfTitle" value={d.title} maxLength={SOCIAL_LIMITS.title + 20} onChange={e => set({ title: e.target.value })} />
        {show('title') ? <span className="small urgent" role="alert">{tt(`Тақырыбы ${SOCIAL_LIMITS.title} таңбадан аспасын`, `Заголовок не длиннее ${SOCIAL_LIMITS.title} символов`)}</span> : null}</div>
      <div className="field"><label htmlFor="sfBody">{tt('Мәтін', 'Текст')}</label>
        <textarea className="input" id="sfBody" rows={6} value={d.body} maxLength={SOCIAL_LIMITS.body + 100} onChange={e => set({ body: e.target.value })}
          aria-invalid={show('body_short') || show('body_long')} aria-describedby="sfBodyCount" />
        <span id="sfBodyCount" className={`tiny num ${n > SOCIAL_LIMITS.body ? 'urgent' : 'muted'}`}>{n} / {SOCIAL_LIMITS.body}</span>
        {show('body_short') ? <span className="small urgent" role="alert">{tt(`Мәтін кемінде ${SOCIAL_LIMITS.bodyMin} таңба болсын`, `Текст не короче ${SOCIAL_LIMITS.bodyMin} символов`)}</span> : null}
        {show('body_long') ? <span className="small urgent" role="alert">{tt(`Мәтін ${SOCIAL_LIMITS.body} таңбадан аспасын`, `Текст не длиннее ${SOCIAL_LIMITS.body} символов`)}</span> : null}</div>
      {lock ? (
        <p className="small sf-lock" role="note">{lock.demoted
          ? (lock.links && lock.images ? tt(`Модератор жазбаңызды өшіргендіктен ${lock.days} күн ішінде сілтеме мен сурет қосуға болмайды.`, `Модератор удалил вашу запись, поэтому ещё ${lock.days} дн. нельзя добавлять ссылки и изображения.`)
            : lock.links ? tt(`Модератор жазбаңызды өшіргендіктен ${lock.days} күн ішінде сілтеме қосуға болмайды.`, `Модератор удалил вашу запись, поэтому ещё ${lock.days} дн. нельзя добавлять ссылки.`)
              : tt(`Модератор жазбаңызды өшіргендіктен ${lock.days} күн ішінде сурет қосуға болмайды.`, `Модератор удалил вашу запись, поэтому ещё ${lock.days} дн. нельзя добавлять изображения.`))
          : (lock.links && lock.images ? tt(`Жаңа аккаунтта сілтеме мен сурет жоқ. Ашылады: ${lock.days} күннен және ${lock.comments} пікір жариялағаннан кейін.`, `В новом аккаунте нет ссылок и изображений. Откроется через ${lock.days} дн. и после ${lock.comments} опубликованных комментариев.`)
            : lock.links ? tt(`Жаңа аккаунтта сілтеме жоқ. Ашылады: ${lock.days} күннен және ${lock.comments} пікір жариялағаннан кейін.`, `В новом аккаунте нет ссылок. Откроются через ${lock.days} дн. и после ${lock.comments} опубликованных комментариев.`)
              : tt(`Жаңа аккаунтта сурет жоқ. Ашылады: ${lock.days} күннен және ${lock.comments} пікір жариялағаннан кейін.`, `В новом аккаунте нет изображений. Откроются через ${lock.days} дн. и после ${lock.comments} опубликованных комментариев.`))}</p>
      ) : null}
      <div className="field"><label htmlFor="sfLink">{tt('Сілтеме (міндетті емес)', 'Ссылка (необязательно)')}</label>
        <input className="input" id="sfLink" type="url" inputMode="url" placeholder="https://" value={d.link} disabled={linkLocked && !d.link} onChange={e => set({ link: e.target.value })}
          aria-invalid={show('link')} aria-describedby={linkLocked && d.link ? 'sfLinkLocked' : undefined} />
        {linkLocked && d.link ? <span id="sfLinkLocked" className="small muted">{tt('Сілтеме жарияланбайды: оны өшіре аласыз.', 'Ссылка не будет опубликована: её можно стереть.')}</span> : null}
        {show('link') ? <span className="small urgent" role="alert">{tt('Сілтеме https:// деп басталып, кодталған түрі 500 таңбадан аспауы керек (кирилл әріптері ұзартады)', 'Ссылка должна начинаться с https://, а в закодированном виде быть не длиннее 500 символов (кириллица удлиняет)')}</span> : null}</div>
      <div className="field"><span className="lbl">{tt(`Суреттер (${SOCIAL_LIMITS.images}-ке дейін)`, `Изображения (до ${SOCIAL_LIMITS.images})`)}</span>
        <div className="sf-thumbs">
          {pics.map((p, i) => (
            <span key={p.id} className="sf-thumb">
              {/* eslint-disable-next-line @next/next/no-img-element -- a blob: preview */}
              <img src={p.preview} alt={tt(`${i + 1}-сурет`, `Изображение ${i + 1}`)} />
              <button type="button" className="sf-x" aria-label={tt(`${i + 1}-суретті алып тастау`, `Убрать изображение ${i + 1}`)}
                onClick={() => { URL.revokeObjectURL(p.preview); setPics(ps => ps.filter(x => x.id !== p.id)); }}><Icon n="x" s={14} /></button></span>
          ))}
          {pics.length + up < SOCIAL_LIMITS.images && !imagesLocked ? (
            <label className="sf-thumb sf-add"><Icon n="image" s={22} /><span className="tiny">{up ? tt('Жүктелуде…', 'Загрузка…') : tt('Қосу', 'Добавить')}</span>
              <input ref={fileRef} type="file" accept="image/jpeg,image/png,image/webp" multiple className="visually-hidden" onChange={e => void pick(e.target.files)} /></label>
          ) : null}
        </div></div>
      {d.poll ? (
        <fieldset className="sf-poll-edit">
          <legend>{tt('Сауалнама', 'Опрос')}</legend>
          {opts.map((o, i) => (
            <div key={i} className="sf-poll-in">
              <label className="visually-hidden" htmlFor={`sfOpt${i}`}>{tt(`${i + 1}-нұсқа`, `Вариант ${i + 1}`)}</label>
              <input className="input" id={`sfOpt${i}`} value={o} maxLength={SOCIAL_LIMITS.pollOption + 20} placeholder={tt(`${i + 1}-нұсқа`, `Вариант ${i + 1}`)}
                onChange={e => setOpt(i, e.target.value)} aria-invalid={Array.from(o.trim()).length > SOCIAL_LIMITS.pollOption} />
              {opts.length > SOCIAL_LIMITS.pollMin ? (
                <button type="button" className="sf-act" aria-label={tt(`${i + 1}-нұсқаны алып тастау`, `Убрать вариант ${i + 1}`)}
                  onClick={() => { set({ options: opts.filter((_, j) => j !== i) }); focusLater(`sfOpt${Math.max(0, i - 1)}`); }}><Icon n="x" s={16} /></button>
              ) : null}
            </div>
          ))}
          {opts.length < SOCIAL_LIMITS.pollMax ? (
            <button type="button" className="btn ghost sf-poll-add" onClick={() => { set({ options: [...opts, ''] }); focusLater(`sfOpt${opts.length}`); }}>
              <Icon n="plus" s={16} /> {tt('Нұсқа қосу', 'Добавить вариант')}
            </button>
          ) : null}
          <div className="field"><label htmlFor="sfPollDays">{tt('Ұзақтығы', 'Длительность')}</label>
            <select className="input" id="sfPollDays" value={pollDays(d)} onChange={e => set({ days: Number(e.target.value) })}>
              {POLL_DAYS.map(k => <option key={k} value={k}>{dayLabel(k)}</option>)}
            </select></div>
          {show('poll_few') ? <span className="small urgent" role="alert">{tt('Кемінде екі нұсқа жазыңыз', 'Заполните хотя бы два варианта')}</span> : null}
          {show('poll_long') ? <span className="small urgent" role="alert">{tt(`Әр нұсқа ${SOCIAL_LIMITS.pollOption} таңбадан аспасын`, `Каждый вариант не длиннее ${SOCIAL_LIMITS.pollOption} символов`)}</span> : null}
          {show('poll_dup') ? <span className="small urgent" role="alert">{tt('Нұсқалар қайталанбасын', 'Варианты не должны повторяться')}</span> : null}
          <p className="tiny muted">{tt('Әр студент бір рет дауыс береді, дауысты өзгертуге болмайды. Нәтижені дауыс бергендер мен сіз көресіз.', 'Каждый студент голосует один раз, без изменения голоса. Результаты видят проголосовавшие и вы.')}</p>
          <button type="button" className="link-btn sf-poll-off" onClick={() => { set({ poll: false }); focusLater('sfPollToggle'); }}>{tt('Сауалнаманы алып тастау', 'Убрать опрос')}</button>
        </fieldset>
      ) : (
        <button type="button" id="sfPollToggle" className="btn ghost sf-poll-toggle" onClick={() => { set({ poll: true }); focusLater('sfOpt0'); }}>
          <Icon n="chart" s={18} /> {tt('Сауалнама қосу', 'Добавить опрос')}
        </button>
      )}
      <p className="tiny muted">{tt('Жеке деректер, қорлау, жарнама жоқ. Кейбір жазбалар модерациядан кейін шығады.', 'Без личных данных, оскорблений и рекламы. Некоторые записи выходят после модерации.')}</p>
      <FeedRules />
      {me ? (
        <p className="small sf-quota" role="status">{tt(`Бүгін қалды: ${me.limits.posts_left} / ${me.limits.posts_per_day} пост`, `Сегодня осталось: ${me.limits.posts_left} из ${me.limits.posts_per_day} постов`)}
          {me.posts_held ? ' ' + tt('Алғашқы жазбалар модератор тексергеннен кейін шығады.', 'Первые записи выходят после проверки модератором.') : ''}</p>
      ) : null}
      <DraftNote d={draft} onDiscard={() => setD(blank)} />
      <ErrorLine err={err} />
      <button className="btn block" type="submit" disabled={busy || up > 0 || (me !== null && me.limits.posts_left < 1)}>{tt('Жариялау', 'Опубликовать')}</button>
    </form>
  );
}

/* ---------- post page ---------- */

function PostPage({ id }: { id: string }) {
  const { tt, lang, go } = useApp();
  const acc = useAccount();
  const rec = useRec(acc.loaded ? acc.user?.id ?? 0 : 0);
  const [post, setPost] = useState<SocialPost | null>(null);
  const [state, setState] = useState<{ err: string; off: boolean } | null>(null);
  const [rev, setRev] = useState(0);
  // the post's own answer carries the variant; until it arrives, the one this tab already knows
  const known = useVariant();
  const [own, setOwn] = useState<ReactionVariant | null>(null);
  const variant = own ?? known;
  const opened = useRef(false);
  const vRef = useRef(variant);
  useEffect(() => { vRef.current = variant; }, [variant]);

  useEffect(() => {
    let live = true;
    socialApi.post(id, lang).then(
      r => {
        if (!live) return;
        rememberVariant(r.reaction_variant);
        setOwn(isVariant(r.reaction_variant) ? r.reaction_variant : null);
        setPost(r.post); setState({ err: '', off: false });
      },
      e => { if (live) setState({ err: errText(e), off: isOff(e) }); },
    );
    return () => { live = false; };
  }, [id, lang, rev]);

  // «social_post_open» once the post and the variant are known; «social_dwell» with the time spent on the page
  useEffect(() => {
    if (!post || !variant || opened.current) return;
    opened.current = true;
    trackSocial('social_post_open', variant, { id: post.id });
  }, [post, variant]);
  // for the personalized tab: «this post was opened» (the server ignores it with personalization off)
  const logged = useRef(false);
  useEffect(() => {
    if (!post || !rec || logged.current || post.my.is_author || post.status !== 'published') return;
    logged.current = true;
    sendImpressions(viewSessionId(), [{ post_id: post.id, dwell_ms: 0, opened: true }], false, 'post');
  }, [post, rec]);
  useEffect(() => {
    const start = Date.now();
    let sent = false;
    const send = () => {
      if (sent) return;
      sent = true;
      const ms = Math.min(Date.now() - start, 3_600_000);
      // without a known variant the time is not counted (it would belong to neither arm of the experiment)
      if (ms >= 1000) trackSocial('social_dwell', vRef.current, { ms });
    };
    const onHide = () => { if (document.visibilityState === 'hidden') send(); };
    document.addEventListener('visibilitychange', onHide);
    window.addEventListener('pagehide', send);
    return () => { document.removeEventListener('visibilitychange', onHide); window.removeEventListener('pagehide', send); send(); };
  }, [id]);

  const patch = useCallback<Patch<SocialPost>>(f => setPost(p => (p ? f(p) : p)), []);
  if (state?.off) return <NotFound />;
  if (state?.err && !post) return <ErrorState kind="" err={state.err} retry={() => setRev(x => x + 1)} />;
  if (!post) return <Skeleton rows={1} />;
  return (
    <>
      <PostCard post={post} variant={variant} patch={patch} detail onDeleted={() => go('feed', { replace: true })} />
      <Comments post={post} variant={variant} onCount={d => patch(p => ({ ...p, counts: { ...p.counts, comments: Math.max(0, p.counts.comments + d) } }))} />
      <p className="tiny muted sf-foot">{tt('Пікір жазу үшін кіру керек. Қорлау мен спамға шағымданыңыз.', 'Чтобы комментировать, нужно войти. На оскорбления и спам жалуйтесь.')}</p>
    </>
  );
}

/* ---------- comments ---------- */

function Comments({ post, variant, onCount }: { post: SocialPost; variant: ReactionVariant | null; onCount: (d: number) => void }) {
  const { tt, lang } = useApp();
  const writable = useConfigState().config.socialWrite;
  const [sort, setSort] = useState<CommentSort>('top');
  const [list, setList] = useState<{ key: string; items: SocialComment[]; err: string } | null>(null);
  const [rev, setRev] = useState(0);
  const key = `${post.id}|${sort}|${rev}`;
  useEffect(() => {
    let live = true;
    socialApi.comments(post.id, sort, lang).then(
      r => { if (live) { rememberVariant(r.reaction_variant); setList({ key, items: Array.isArray(r.comments) ? r.comments : [], err: '' }); } },
      e => { if (live) setList({ key, items: [], err: errText(e) }); },
    );
    return () => { live = false; };
  }, [key, post.id, sort, lang]);
  const cur = list?.key === key ? list : null;
  const items = useMemo(() => cur?.items ?? [], [cur]);
  const tree = useMemo(() => buildTree(items), [items]);
  const patchComment = useCallback((id: string, f: (c: SocialComment) => SocialComment) => setList(l => (l ? { ...l, items: l.items.map(c => (c.id === id ? f(c) : c)) } : l)), []);
  const added = useCallback((c: SocialComment) => {
    setList(l => (l ? { ...l, items: [...l.items, c] } : l));
    // the post's counter counts published comments only (a held one waits for the moderator)
    if (c.status === 'published') onCount(1);
    trackSocial('social_comment', variant, {});
  }, [onCount, variant]);
  const reload = () => setRev(x => x + 1);
  // the reply notification's link /feed?id=<post>#c-<comment>: once the list is in, that comment is marked, scrolled to
  // and focused (once per page; a comment that is gone or hidden is simply not found). The mark comes from the list
  // itself, before any element is looked up, so a muted author's comment renders expanded with its id first.
  // (This screen renders only in the browser: the probe is 'unknown' while prerendering.)
  const [target] = useState(() => (typeof window === 'undefined' ? null : anchoredComment(window.location.hash)));
  const hl = target && cur && !cur.err && cur.items.some(c => c.id === target) ? target : null;
  const anchored = useRef(false);
  useEffect(() => {
    if (anchored.current || !hl) return;
    const raf = requestAnimationFrame(() => {
      anchored.current = true;
      const el = document.getElementById(commentDomId(hl));
      if (!el) return;
      el.scrollIntoView({ block: 'center' });
      el.focus({ preventScroll: true });
    });
    return () => cancelAnimationFrame(raf);
  }, [hl]);
  // a deleted published comment leaves the post's counter (a «[deleted]» placeholder kept for its replies too)
  const removed = (c: SocialComment) => { if (c.status === 'published') onCount(-1); reload(); };
  return (
    <section className="sf-comments" aria-labelledby="sfComH">
      <div className="sf-com-head">
        <h2 id="sfComH">{tt(`Пікірлер (${post.counts.comments})`, `Комментарии (${post.counts.comments})`)}</h2>
        <Seg filter className="sf-sort" label={tt('Пікірлерді сұрыптау', 'Сортировка комментариев')} cur={sort} onPick={k => setSort(k as CommentSort)}
          items={[['top', tt('Үздік', 'Лучшие')], ['new', tt('Жаңа', 'Новые')]]} />
      </div>
      {post.status === 'published' && writable ? <CommentBox postId={post.id} parentId={null} onDone={added} root /> : null}
      {!cur ? <Skeleton small /> : cur.err ? <ErrorState kind="" err={cur.err} retry={reload} /> : tree.length ? (
        <div className="sf-thread">{tree.map(n => <CommentItem key={n.c.id} n={n} post={post} variant={variant} patch={patchComment} onAdded={added} onRemoved={removed} onMuteChange={reload} hl={hl} />)}</div>
      ) : <p className="small muted">{tt('Әзірге пікір жоқ. Бірінші болып жазыңыз.', 'Пока нет комментариев. Напишите первым.')}</p>}
    </section>
  );
}

function CommentBox({ postId, parentId, onDone, root, onCancel }: { postId: string; parentId: string | null; onDone: (c: SocialComment) => void; root?: boolean; onCancel?: () => void }) {
  const { tt, lang } = useApp();
  const acc = useAccount();
  const meName = acc.user?.name?.trim() || '';
  const need = useNeedAccount();
  const fail = useSocialFail();
  const [body, setBody] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const n = Array.from(body.trim()).length;
  const id = root ? 'sfCommentBox' : `sfReply-${parentId}`;
  return (
    <form className={`sf-cbox${root ? ' root' : ''}`} onSubmit={async e => {
      e.preventDefault();
      if (busy || n < 1 || n > SOCIAL_LIMITS.comment) return;
      if (!need()) return;
      setBusy(true); setErr('');
      try { const r = await socialApi.comment(postId, body.trim(), parentId, lang); setBody(''); onDone(r.comment); onCancel?.(); }
      catch (e2) { setErr(fail(e2, 'comment')); } finally { setBusy(false); }
    }}>
      {root ? (meName
        ? <Avatar a={{ type: 'user', name: meName, handle: null, avatar_url: null, verified: false }} small />
        : <span className="sf-ava sm anon" aria-hidden="true"><Icon n="user" s={16} /></span>) : null}
      <label className="visually-hidden" htmlFor={id}>{root ? tt('Пікір жазу', 'Написать комментарий') : tt('Жауап жазу', 'Написать ответ')}</label>
      <textarea className="input" id={id} rows={2} maxLength={SOCIAL_LIMITS.comment} value={body} autoFocus={!root}
        placeholder={root ? tt('Пікір жазу…', 'Написать комментарий…') : tt('Жауап жазу…', 'Написать ответ…')} onChange={e => setBody(e.target.value)} />
      <ErrorLine err={err} />
      <div className="sf-cbox-row">
        {onCancel ? <button className="btn ghost" type="button" onClick={onCancel}>{tt('Бас тарту', 'Отмена')}</button> : null}
        <button className="btn" type="submit" disabled={busy || n < 1}>{root ? tt('Жіберу', 'Отправить') : tt('Жауап беру', 'Ответить')}</button>
      </div>
    </form>
  );
}

function CommentItem({ n, post, variant, patch, onAdded, onRemoved, onMuteChange, hl }: {
  n: CommentNode; post: SocialPost; variant: ReactionVariant | null; patch: (id: string, f: (c: SocialComment) => SocialComment) => void;
  onAdded: (c: SocialComment) => void; onRemoved: (c: SocialComment) => void; onMuteChange: () => void; hl: string | null;
}) {
  const { tt, lang, toast, openSheet } = useApp();
  const writable = useConfigState().config.socialWrite;
  const muteAuthor = useMute();
  // a muted student's comment is collapsed until the reader opens it
  const [shown, setShown] = useState(false);
  const need = useNeedAccount();
  const fail = useSocialFail();
  const replyBtn = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(true);
  const [replying, setReplying] = useState(false);
  const c = n.c;
  const deleted = isDeletedComment(c);
  const replies = countReplies(n);
  const live = useRef({ patch, lang, toast, fail, variant });
  useEffect(() => { live.current = { patch, lang, toast, fail, variant }; });
  // same serialization as usePostReact: one request per kind in flight, the latest tap sent after it
  const queue = useRef<{ id: string; q: ReturnType<typeof createReactQueue<ReactAction, Awaited<ReturnType<typeof socialApi.commentVote>>, { counts: SocialComment['counts']; my: SocialComment['my'] }>> } | null>(null);
  const react = (a: ReactAction) => {
    if (a.type === 'save' || !need()) return;
    if (queue.current?.id !== c.id) {
      queue.current = { id: c.id, q: createReactQueue<ReactAction, Awaited<ReturnType<typeof socialApi.commentVote>>, { counts: SocialComment['counts']; my: SocialComment['my'] }>(
        x => x.type === 'vote' ? socialApi.commentVote(c.id, x.value, live.current.lang) : socialApi.commentLike(c.id, x.type === 'like' ? x.liked : false, live.current.lang),
        {
          done: (x, r, last) => {
            if (last && r && r.counts && r.my) live.current.patch(c.id, y => withReaction(y, r));
            trackSocial('social_react', live.current.variant, { kind: 'comment_' + x.type });
          },
          fail: (_x, e, snap) => {
            live.current.patch(c.id, y => ({ ...y, counts: snap.counts, my: snap.my }));
            live.current.toast(live.current.fail(e, 'react'));
          },
        },
      ) };
    }
    patch(c.id, x => reactReducer(x, a));
    queue.current.q(a, { counts: c.counts, my: c.my });
  };
  const del = async () => {
    try { await socialApi.removeComment(c.id, lang); toast(tt('Пікір өшірілді', 'Комментарий удалён')); onRemoved(c); } catch (e) { toast(errText(e)); }
  };
  const closeReply = () => { setReplying(false); requestAnimationFrame(() => replyBtn.current?.focus()); };
  const mute = { label: tt('Бұл пайдаланушыны жасыру', 'Скрыть пользователя'), run: () => void muteAuthor({ comment_id: c.id }, false, onMuteChange, onMuteChange) };
  // the replies hang off a guide line under the avatar (Threads' thread line, Reddit's tree); the round button on the
  // line folds them away and then reads «N жауапты көрсету»
  const children = n.children.length ? (
    <>
      <button type="button" className="link-btn sf-toggle" aria-expanded={open} onClick={() => setOpen(o => !o)}>
        <span className="sf-toggle-ico" aria-hidden="true">{open ? '−' : '+'}</span>
        <span className="sf-toggle-t">{open ? tt(`Жауаптарды жасыру (${replies})`, `Скрыть ответы (${replies})`) : tt(`${replies} жауапты көрсету`, `Показать ответы (${replies})`)}</span>
      </button>
      {open ? <div className="sf-children" role="group" aria-label={tt('Жауаптар', 'Ответы')}>{n.children.map(k => <CommentItem key={k.c.id} n={k} post={post} variant={variant} patch={patch} onAdded={onAdded} onRemoved={onRemoved} onMuteChange={onMuteChange} hl={hl} />)}</div> : null}
    </>
  ) : null;
  const cls = `sf-comment d${n.depth}${n.children.length ? (open ? ' kids' : ' kids shut') : ''}`;
  // a comment opened from a notification link is shown even when its author is muted
  if (c.muted && !shown && hl !== c.id) {
    return (
      <div className={cls}>
        <div className="sf-muted">
          <span className="sf-ava sm gone" aria-hidden="true"><Icon n="hide" s={14} /></span>
          <span className="small muted">{tt('Жасырылған пайдаланушы', 'Скрытый пользователь')}</span>
          <button type="button" className="link-btn sf-muted-show" aria-expanded={false} onClick={() => setShown(true)}>{tt('Көрсету', 'Показать')}</button>
        </div>
        {children}
      </div>
    );
  }
  return (
    <div className={cls}>
      <article id={commentDomId(c.id)} tabIndex={-1} className={`sf-c${hl === c.id ? ' sf-hl' : ''}`} aria-label={tt(`${c.author.name} пікірі`, `Комментарий: ${c.author.name}`)}>
        <Avatar a={c.author} small />
        <div className="sf-cmain">
          <header className="sf-chead">
            <AuthorName a={c.author} />
            <span className="sf-dot" aria-hidden="true">·</span>
            <span className="sf-time"><Ago iso={c.created_at} /></span>
            {c.status === 'pending' ? <span className="badge b-sun">{tt('Модерацияда', 'На модерации')}</span> : null}
            {c.status === 'removed' && !deleted ? <span className="badge b-bad">{tt('Өшірілген', 'Удалён')}</span> : null}
          </header>
          {c.moderation && c.my.is_author ? (
            <ModerationNote m={c.moderation} target="comment" id={c.id} removed={c.status === 'removed'}
              onAppealed={() => patch(c.id, x => (x.moderation ? { ...x, moderation: appealed(x.moderation) } : x))} />
          ) : null}
          {deleted ? <p className="small muted sf-cbody">{tt('Пікір өшірілді', 'Комментарий удалён')}</p> : <p className="sf-cbody"><Linked text={c.body} /></p>}
          {!deleted ? (
            <div className="sf-actions sm">
              {variant ? <Reactions small variant={variant} counts={c.counts} my={c.my} onReact={a => void react(a)} readOnly={!writable} /> : null}
              {post.status === 'published' && c.status === 'published' && writable ? (
                <button ref={replyBtn} type="button" className="sf-act" aria-expanded={replying} aria-label={tt('Жауап беру', 'Ответить')} onClick={() => { if (need()) setReplying(r => !r); }}>
                  <Icon n="reply" s={16} /> <span className="sf-act-t">{tt('Жауап', 'Ответ')}</span>
                </button>
              ) : null}
              <button type="button" className="sf-act sf-dots" aria-label={tt('Пікір әрекеттері', 'Действия с комментарием')} aria-haspopup="dialog"
                onClick={() => openSheet(<ItemMenu target="comment" id={c.id} mine={c.my.is_author} onDelete={del} mute={c.muted ? undefined : mute} />)}><Icon n="more" s={16} /></button>
            </div>
          ) : null}
          {replying ? <CommentBox postId={post.id} parentId={c.id} onDone={onAdded} onCancel={closeReply} /> : null}
        </div>
      </article>
      {children}
    </div>
  );
}
