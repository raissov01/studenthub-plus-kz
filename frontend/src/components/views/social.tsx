'use client';
/* «Студент ағыны» (/feed, docs/api/social.md): a Reddit + Threads style feed of channel posts (grants, internships,
   events mirrored from the feeds pipeline) and students' own posts. /feed the feed (Ортақ · Жазылғандар · topic chips,
   Ыстық / Жаңа / Үздік with a period, cursor pages loaded on scroll), /feed?id=<uuid> a post with its threaded comments.
   Reactions follow the viewer's A/B variant from the feed answer: «votes» ▲ score ▼ or «likes» ♥ count. Every change
   is optimistic (lib/social.ts reactReducer) and rolled back on an error. Reading is open; writing asks to sign in.
   The feature has no config switch: a 404 from the API means it is off, and the screen is the neutral not-found one. */
import './social.css';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useApp, copyText } from '@/components/app';
import { ConfirmSheet, Icon, Seg, ViewLink } from '@/components/ui';
import { ErrorLine, ErrorState, errText, Loading, NotFound, useNeedAccount } from '@/components/views/common';
import { useQueryId } from '@/components/views/subjects';
import { DraftNote } from '@/components/draft-note';
import { useDraft } from '@/lib/draft';
import { shrinkPhoto } from '@/lib/market';
import { pathOf } from '@/lib/routes';
import { withShareRef, track } from '@/features/analytics/track';
import {
  isOff, rememberVariant, setProbeTopics, socialApi, trackSocial, useSocial, useVariant,
} from '@/lib/social-api';
import {
  buildTree, countReplies, deadlineDays, draftBody, draftIssues, imageTypeOk, isDeletedComment, mergePage, needsClamp, nextVote, ownMedia,
  reactReducer, reactionView, relTime, shortUrl, SOCIAL_LIMITS, splitLinks, withReaction,
  type CommentNode, type CommentSort, type FeedPeriod, type FeedSort, type FeedTopic, type PostDraft, type ReactAction, type ReactionVariant,
  type ReportReason, type SocialAuthor, type SocialComment, type SocialPost, type SocialTopic, type SocialTopicRef,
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

function Avatar({ a, small }: { a: SocialAuthor; small?: boolean }) {
  const src = ownMedia(a.avatar_url, origin());
  const letter = Array.from(a.name.trim())[0]?.toUpperCase() ?? '?';
  return src
    // eslint-disable-next-line @next/next/no-img-element -- an API file (images: unoptimized)
    ? <img className={`sf-ava${small ? ' sm' : ''}`} src={src} alt="" width={small ? 28 : 36} height={small ? 28 : 36} />
    : <span className={`sf-ava${small ? ' sm' : ''}${a.type === 'channel' ? ' ch' : ''}`} aria-hidden="true">{letter}</span>;
}

function AuthorName({ a }: { a: SocialAuthor }) {
  const { tt } = useApp();
  return (
    <span className="sf-name">
      <b>{a.name}</b>
      {a.verified ? <span className="sf-verified" role="img" aria-label={tt('Расталған арна', 'Проверенный канал')} title={tt('Расталған арна', 'Проверенный канал')}><Icon n="badge" s={14} /></span> : null}
    </span>
  );
}

/** plain text with clickable links */
function Linked({ text }: { text: string }) {
  return <>{splitLinks(text).map((s, i) => s.t === 'link'
    ? <a key={i} href={s.href} target="_blank" rel="noopener nofollow ugc">{s.v}</a>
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
        <a key={i} href={im.src!} target="_blank" rel="noopener">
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
    <span className={`badge sf-deadline${d <= 3 ? ' soon' : ''}`}>
      <Icon n="clock" s={12} /> {d === 0 ? tt(`Мерзімі бүгін, ${date}`, `Срок сегодня, ${date}`) : tt(`Мерзімі ${date}, ${d} күн қалды`, `Срок ${date}, осталось ${d} дн.`)}
    </span>
  );
}

/* ---------- reactions ---------- */

interface ReactCounts { up: number; down: number; likes: number }
interface ReactMy { vote: -1 | 0 | 1; liked: boolean }

function Reactions({ variant, counts, my, onReact, small }: { variant: ReactionVariant; counts: ReactCounts; my: ReactMy; onReact: (a: ReactAction) => void; small?: boolean }) {
  const { tt } = useApp();
  const v = reactionView(variant, counts, my);
  const s = small ? 16 : 18;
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
  return useCallback(async (a: ReactAction) => {
    if (!need()) return;
    const prev = { counts: post.counts, my: post.my };
    patch(p => reactReducer(p, a));
    try {
      const r = a.type === 'vote' ? await socialApi.vote(post.id, a.value, lang)
        : a.type === 'like' ? await socialApi.like(post.id, a.liked, lang) : await socialApi.save(post.id, a.saved, lang);
      if (r && r.counts && r.my) patch(p => withReaction(p, r));
      trackSocial('social_react', variant, { kind: a.type });
    } catch (e) {
      patch(p => ({ ...p, counts: prev.counts, my: prev.my }));
      toast(errText(e));
    }
  }, [need, post.id, post.counts, post.my, patch, lang, toast, variant]);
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

const REASONS: [ReportReason, string, string][] = [
  ['spam', 'Спам не жарнама', 'Спам или реклама'],
  ['abuse', 'Қорлау, дөрекілік', 'Оскорбления, грубость'],
  ['wrong', 'Қате не ескі ақпарат', 'Неверная или устаревшая информация'],
  ['other', 'Басқа себеп', 'Другая причина'],
];

function ReportSheet({ target, id }: { target: 'post' | 'comment'; id: string }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const [reason, setReason] = useState<ReportReason | ''>('');
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <form className="form" onSubmit={async e => {
      e.preventDefault();
      if (!reason || busy) return;
      setBusy(true); setErr('');
      try {
        await socialApi.report(target, id, reason, note.trim().slice(0, SOCIAL_LIMITS.note), lang);
        closeSheet();
        toast(tt('Шағым жіберілді. Рақмет!', 'Жалоба отправлена. Спасибо!'));
      } catch (e2) { setErr(errText(e2)); } finally { setBusy(false); }
    }}>
      <h2>{tt('Шағымдану', 'Пожаловаться')}</h2>
      <div className="sf-reasons" role="radiogroup" aria-label={tt('Себебі', 'Причина')}>
        {REASONS.map(([k, kk, ru]) => (
          <label key={k} className="check"><input type="radio" name="sfReason" value={k} checked={reason === k} onChange={() => setReason(k)} /><span>{tt(kk, ru)}</span></label>
        ))}
      </div>
      <div className="field"><label htmlFor="sfRepNote">{tt('Толығырақ (міндетті емес)', 'Подробнее (необязательно)')}</label>
        <textarea className="input" id="sfRepNote" maxLength={SOCIAL_LIMITS.note} value={note} onChange={e => setNote(e.target.value)} /></div>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!reason || busy}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </form>
  );
}

/** «⋯»: copy the link, report (others' items), delete (own items) */
function ItemMenu({ target, id, mine, onDelete }: { target: 'post' | 'comment'; id: string; mine: boolean; onDelete: () => void }) {
  const { tt, toast, openSheet, closeSheet } = useApp();
  const need = useNeedAccount();
  return (
    <div className="sf-menu" role="menu" aria-label={tt('Әрекеттер', 'Действия')}>
      <h2>{target === 'post' ? tt('Жазба', 'Запись') : tt('Пікір', 'Комментарий')}</h2>
      {target === 'post' ? (
        <button type="button" role="menuitem" className="row" onClick={() => { closeSheet(); copyText(postUrl(id), toast, tt); }}>
          <span className="ico"><Icon n="link" /></span><span className="row-main"><span className="row-title">{tt('Сілтемені көшіру', 'Копировать ссылку')}</span></span>
        </button>
      ) : null}
      {!mine ? (
        <button type="button" role="menuitem" className="row" onClick={() => { if (need()) openSheet(<ReportSheet target={target} id={id} />); }}>
          <span className="ico"><Icon n="flag" /></span><span className="row-main"><span className="row-title">{tt('Шағымдану', 'Пожаловаться')}</span></span>
        </button>
      ) : (
        <button type="button" role="menuitem" className="row" onClick={() => openSheet(<ConfirmSheet msg={target === 'post' ? tt('Жазбаны өшіру керек пе?', 'Удалить запись?') : tt('Пікірді өшіру керек пе?', 'Удалить комментарий?')} yes={onDelete} />)}>
          <span className="ico bad"><Icon n="trash" /></span><span className="row-main"><span className="row-title">{tt('Өшіру', 'Удалить')}</span></span>
        </button>
      )}
    </div>
  );
}

/* ---------- the post card ---------- */

function PostCard({ post, variant, patch, onTopic, detail, onDeleted }: {
  post: SocialPost; variant: ReactionVariant | null; patch: Patch<SocialPost>; onTopic?: (slug: string) => void; detail?: boolean; onDeleted: () => void;
}) {
  const { tt, lang, toast, openSheet, go } = useApp();
  const topicTitle = useTopicTitle();
  const react = usePostReact(post, patch, variant);
  const open = () => go('feed:' + post.id);
  const titleText = post.title || '';
  const del = async () => {
    try { await socialApi.remove(post.id, lang); toast(tt('Жазба өшірілді', 'Запись удалена')); onDeleted(); } catch (e) { toast(errText(e)); }
  };
  const headId = `sfp-${post.id}`;
  return (
    <article className={`sf-card${detail ? ' detail' : ''}`} aria-labelledby={titleText ? headId : undefined} aria-label={titleText ? undefined : post.author.name}>
      <header className="sf-head">
        <Avatar a={post.author} />
        <div className="sf-meta">
          <AuthorName a={post.author} />
          <span className="sf-sub tiny muted">
            {onTopic
              ? <button type="button" className="sf-topic" onClick={() => onTopic(post.topic.slug)}>{topicTitle(post.topic)}</button>
              : <span className="sf-topic">{topicTitle(post.topic)}</span>}
            <span aria-hidden="true">·</span>
            {detail ? <Ago iso={post.created_at} /> : <ViewLink to={'feed:' + post.id} className="sf-time"><Ago iso={post.created_at} /></ViewLink>}
          </span>
        </div>
        <button type="button" className="sf-act sf-dots" aria-label={tt('Тағы әрекеттер', 'Ещё действия')} aria-haspopup="menu"
          onClick={() => openSheet(<ItemMenu target="post" id={post.id} mine={post.my.is_author} onDelete={del} />)}><Icon n="more" s={18} /></button>
      </header>
      {post.status !== 'published' || post.deadline ? (
        <div className="badges">
          {post.status === 'pending' ? <span className="badge b-sun">{tt('Модерацияда', 'На модерации')}</span> : null}
          {post.status === 'removed' ? <span className="badge b-bad">{tt('Жасырылған', 'Скрыто')}</span> : null}
          <Deadline ymd={post.deadline} />
        </div>
      ) : null}
      {titleText ? (detail
        ? <h1 id={headId} className="sf-title">{titleText}</h1>
        : <h2 id={headId} className="sf-title"><ViewLink to={'feed:' + post.id}>{titleText}</ViewLink></h2>) : null}
      <Body text={post.body} clamp={!detail} />
      <Images post={post} />
      {post.link ? (
        <a className="sf-linkcard" href={post.link.url} target="_blank" rel="noopener nofollow ugc">
          <span className="sf-linkcard-main"><span className="tiny muted">{post.link.domain || shortUrl(post.link.url)}</span><b>{post.link.title || shortUrl(post.link.url)}</b></span>
          <Icon n="ext" s={16} />
        </a>
      ) : null}
      {post.kind === 'channel' && post.source_url ? (
        <p className="tiny muted sf-source">{tt('Дереккөз', 'Источник')}: <a href={post.source_url} target="_blank" rel="noopener nofollow">{shortUrl(post.source_url)}</a></p>
      ) : null}
      <div className="sf-actions">
        {variant ? <Reactions variant={variant} counts={post.counts} my={post.my} onReact={react} /> : null}
        <button type="button" className="sf-act" aria-label={tt(`Пікірлер, ${post.counts.comments}`, `Комментарии, ${post.counts.comments}`)}
          onClick={() => { if (detail) document.getElementById('sfCommentBox')?.focus(); else open(); }}>
          <Icon n="chat" s={18} /> <span className="num">{post.counts.comments}</span>
        </button>
        <span className="sf-gap" />
        <button type="button" className="sf-act sf-save" aria-pressed={post.my.saved} aria-label={post.my.saved ? tt('Сақталғаннан алу', 'Убрать из сохранённых') : tt('Сақтау', 'Сохранить')}
          onClick={() => react({ type: 'save', saved: !post.my.saved })}><Icon n="bookmark" s={18} /></button>
        <button type="button" className="sf-act" aria-label={tt('Бөлісу', 'Поделиться')} onClick={() => share(post.id, titleText || post.author.name, tt, toast)}><Icon n="share" s={18} /></button>
      </div>
    </article>
  );
}

/* ---------- feed ---------- */

interface ListState { key: string; posts: SocialPost[]; next: string | null; err: string; off: boolean }

function Feed({ topics: initial, uid }: { topics: SocialTopic[]; uid: number }) {
  const { tt, lang, openSheet, toast } = useApp();
  const need = useNeedAccount();
  const topicTitle = useTopicTitle();
  const [topics, setTopics] = useState(initial);
  const [topic, setTopic] = useState<FeedTopic>('all');
  const [sort, setSort] = useState<FeedSort>('hot');
  const [period, setPeriod] = useState<FeedPeriod>('week');
  const [rev, setRev] = useState(0);
  const [st, setSt] = useState<ListState | null>(null);
  const [busy, setBusy] = useState(false);
  const variant = useVariant(lang);
  const viewed = useRef(false);
  const key = JSON.stringify([topic, sort, sort === 'top' ? period : '', rev]);

  useEffect(() => {
    const ac = new AbortController();
    socialApi.feed({ topic, sort, period }, lang, ac.signal).then(
      r => {
        rememberVariant(r.reaction_variant);
        setSt({ key, posts: Array.isArray(r.posts) ? r.posts : [], next: r.next_cursor ?? null, err: '', off: false });
        if (!viewed.current) { viewed.current = true; trackSocial('social_feed_view', r.reaction_variant); }
      },
      e => { if (!ac.signal.aborted) setSt({ key, posts: [], next: null, err: errText(e), off: isOff(e) }); },
    );
    return () => ac.abort();
  }, [key, topic, sort, period, lang]);

  const cur = st?.key === key ? st : null;
  const posts = cur?.posts ?? [];
  const next = cur?.next ?? null;
  const loadMore = useCallback(async () => {
    if (!next || busy) return;
    setBusy(true);
    try {
      const r = await socialApi.feed({ topic, sort, period, cursor: next }, lang);
      rememberVariant(r.reaction_variant);
      setSt(s => (s && s.key === key ? { ...s, posts: mergePage(s.posts, r.posts ?? []), next: r.next_cursor ?? null } : s));
    } catch (e) { toast(errText(e)); } finally { setBusy(false); }
  }, [next, busy, topic, sort, period, lang, key, toast]);

  // the next page loads when the end of the list comes into view; the button stays for keyboards and old browsers
  const sentinel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = sentinel.current;
    if (!el || !next || typeof IntersectionObserver === 'undefined') return;
    const io = new IntersectionObserver(es => { if (es.some(x => x.isIntersecting)) void loadMore(); }, { rootMargin: '400px 0px' });
    io.observe(el);
    return () => io.disconnect();
  }, [next, loadMore]);

  const patchPost = (id: string): Patch<SocialPost> => f => setSt(s => (s ? { ...s, posts: s.posts.map(p => (p.id === id ? f(p) : p)) } : s));
  const dropPost = (id: string) => setSt(s => (s ? { ...s, posts: s.posts.filter(p => p.id !== id) } : s));
  const compose = () => {
    if (!need()) return;
    openSheet(<Composer topics={topics} topic={topic !== 'all' && topic !== 'following' ? topic : ''} variant={variant}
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
    const set = (v: boolean) => setTopics(ts => { const n = ts.map(x => (x.slug === t.slug ? { ...x, followed: v } : x)); setProbeTopics(uid, n); return n; });
    set(on);
    try { const r = await socialApi.follow(t.slug, on, lang); set(!!r.followed); if (topic === 'following') setRev(x => x + 1); }
    catch (e) { set(!on); toast(errText(e)); }
  };

  if (cur?.off) return <NotFound />;
  return (
    <>
      <button className="btn block sf-compose" type="button" onClick={compose}><Icon n="edit" s={18} /> {tt('Пост жазу', 'Написать пост')}</button>
      <div className="chips sf-chips" role="group" aria-label={tt('Тақырыптар', 'Темы')}>
        <button className="chip" type="button" aria-pressed={topic === 'all'} onClick={() => pickTopic('all')}>{tt('Ортақ', 'Общая')}</button>
        <button className="chip" type="button" aria-pressed={topic === 'following'} onClick={() => pickTopic('following')}>{tt('Жазылғандар', 'Подписки')}</button>
        {topics.map(t => <button key={t.slug} className="chip" type="button" aria-pressed={topic === t.slug} onClick={() => pickTopic(t.slug)}>{topicTitle(t)}</button>)}
      </div>
      <div className="sf-sortbar">
        <Seg filter label={tt('Сұрыптау', 'Сортировка')} cur={sort} onPick={k => setSort(k as FeedSort)}
          items={[['hot', tt('Ыстық', 'Горячее')], ['new', tt('Жаңа', 'Новое')], ['top', tt('Үздік', 'Лучшее')]]} />
        {sort === 'top' ? (
          <select className="input sf-period" aria-label={tt('Кезең', 'Период')} value={period} onChange={e => setPeriod(e.target.value as FeedPeriod)}>
            <option value="day">{tt('Тәулік', 'Сутки')}</option>
            <option value="week">{tt('Апта', 'Неделя')}</option>
            <option value="month">{tt('Ай', 'Месяц')}</option>
            <option value="all">{tt('Барлық уақыт', 'Всё время')}</option>
          </select>
        ) : null}
      </div>
      {cTopic ? (
        <div className="sf-topicbar" role="group" aria-label={topicTitle(cTopic)}>
          <span className="sf-topicbar-main"><b>{topicTitle(cTopic)}</b><span className="tiny muted">{tt(`${cTopic.post_count} жазба`, `Записей: ${cTopic.post_count}`)}</span></span>
          <button type="button" className={`btn ${cTopic.followed ? 'ghost' : 'secondary'} sf-follow`} aria-pressed={cTopic.followed} onClick={() => void follow(cTopic)}>
            {cTopic.followed ? <><Icon n="check" s={16} /> {tt('Жазылдыңыз', 'Вы подписаны')}</> : <><Icon n="plus" s={16} /> {tt('Жазылу', 'Подписаться')}</>}
          </button>
        </div>
      ) : null}
      {!cur ? <Loading /> : cur.err ? <ErrorState kind="" err={cur.err} retry={() => setRev(x => x + 1)} /> : posts.length ? (
        <div className="sf-list" aria-label={tt('Жазбалар', 'Записи')}>
          {posts.map(p => <PostCard key={p.id} post={p} variant={variant} patch={patchPost(p.id)} onTopic={pickTopic} onDeleted={() => dropPost(p.id)} />)}
        </div>
      ) : (
        <div className="empty"><Icon n="chat" s={28} /><span>{topic === 'following' ? tt('Жазылған тақырыптарда әзірге жазба жоқ.', 'В ваших подписках пока нет записей.') : tt('Әзірге жазба жоқ. Бірінші болып жазыңыз.', 'Пока нет записей. Напишите первым.')}</span>
          <button className="btn secondary" type="button" onClick={compose}>{tt('Пост жазу', 'Написать пост')}</button></div>
      )}
      {cur?.next ? (
        <>
          <div ref={sentinel} className="sf-sentinel" aria-hidden="true" />
          <button className="btn ghost block" type="button" disabled={busy} onClick={() => void loadMore()}>{busy ? tt('Жүктеліп жатыр…', 'Загрузка…') : tt('Тағы көрсету', 'Показать ещё')}</button>
        </>
      ) : null}
    </>
  );
}

/* ---------- composer (sheet) ---------- */

interface Pic { id: string; preview: string }

function Composer({ topics, topic, variant, onCreated }: { topics: SocialTopic[]; topic: string; variant: ReactionVariant | null; onCreated: (p: SocialPost) => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const topicTitle = useTopicTitle();
  const blank: PostDraft = { topic, title: '', body: '', link: '' };
  const [d, setD] = useState<PostDraft>(blank);
  const [pics, setPics] = useState<Pic[]>([]);
  const [up, setUp] = useState(0);
  const [tried, setTried] = useState(false);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const draft = useDraft('social.post', d, setD);
  const picsRef = useRef(pics);
  useEffect(() => { picsRef.current = pics; }, [pics]);
  useEffect(() => () => picsRef.current.forEach(p => URL.revokeObjectURL(p.preview)), []);
  const set = (p: Partial<PostDraft>) => setD(x => ({ ...x, ...p }));
  const issues = draftIssues(d, pics.length, up);
  const show = (k: string) => issues.includes(k as never) && (tried || (k === 'link' && !!d.link.trim()) || (k === 'body_long') || (k === 'title'));
  const n = Array.from(d.body.trim()).length;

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
      } catch (e) { setErr(errText(e, tt('Сурет жүктелмеді', 'Изображение не загрузилось'))); } finally { setUp(x => x - 1); }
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
        const r = await socialApi.create(draftBody(d, pics.map(p => p.id)), lang);
        draft.clear();
        onCreated(r.post);
        trackSocial('social_post_create', variant, { kind: r.post.status });
        if (r.post.status === 'pending') setPending(true);
        else { closeSheet(); toast(tt('Жарияланды', 'Опубликовано')); }
      } catch (e2) { setErr(errText(e2)); } finally { setBusy(false); }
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
      <div className="field"><label htmlFor="sfLink">{tt('Сілтеме (міндетті емес)', 'Ссылка (необязательно)')}</label>
        <input className="input" id="sfLink" type="url" inputMode="url" placeholder="https://" value={d.link} onChange={e => set({ link: e.target.value })} aria-invalid={show('link')} />
        {show('link') ? <span className="small urgent" role="alert">{tt('Сілтеме https:// деп басталуы керек', 'Ссылка должна начинаться с https://')}</span> : null}</div>
      <div className="field"><span className="lbl">{tt(`Суреттер (${SOCIAL_LIMITS.images}-ке дейін)`, `Изображения (до ${SOCIAL_LIMITS.images})`)}</span>
        <div className="sf-thumbs">
          {pics.map((p, i) => (
            <span key={p.id} className="sf-thumb">
              {/* eslint-disable-next-line @next/next/no-img-element -- a blob: preview */}
              <img src={p.preview} alt={tt(`${i + 1}-сурет`, `Изображение ${i + 1}`)} />
              <button type="button" className="sf-x" aria-label={tt(`${i + 1}-суретті алып тастау`, `Убрать изображение ${i + 1}`)}
                onClick={() => { URL.revokeObjectURL(p.preview); setPics(ps => ps.filter(x => x.id !== p.id)); }}><Icon n="x" s={14} /></button></span>
          ))}
          {pics.length + up < SOCIAL_LIMITS.images ? (
            <label className="sf-thumb sf-add"><Icon n="image" s={22} /><span className="tiny">{up ? tt('Жүктелуде…', 'Загрузка…') : tt('Қосу', 'Добавить')}</span>
              <input ref={fileRef} type="file" accept="image/jpeg,image/png,image/webp" multiple className="visually-hidden" onChange={e => void pick(e.target.files)} /></label>
          ) : null}
        </div></div>
      <p className="tiny muted">{tt('Жеке деректер, қорлау, жарнама жоқ. Күніне 5 постқа дейін. Кейбір жазбалар модерациядан кейін шығады.', 'Без личных данных, оскорблений и рекламы. До 5 постов в день. Некоторые записи выходят после модерации.')}</p>
      <DraftNote d={draft} onDiscard={() => setD(blank)} />
      <ErrorLine err={err} />
      <button className="btn block" type="submit" disabled={busy || up > 0}>{tt('Жариялау', 'Опубликовать')}</button>
    </form>
  );
}

/* ---------- post page ---------- */

function PostPage({ id }: { id: string }) {
  const { tt, lang, go } = useApp();
  const [post, setPost] = useState<SocialPost | null>(null);
  const [state, setState] = useState<{ err: string; off: boolean } | null>(null);
  const [rev, setRev] = useState(0);
  const known = useVariant(lang);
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
        if (r.reaction_variant) { rememberVariant(r.reaction_variant); setOwn(r.reaction_variant); }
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
    trackSocial('social_post_open', variant, { kind: post.kind });
  }, [post, variant]);
  useEffect(() => {
    const start = Date.now();
    let sent = false;
    const send = () => {
      if (sent) return;
      sent = true;
      const ms = Math.min(Date.now() - start, 3_600_000);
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
  if (!post) return <Loading />;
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
  const [sort, setSort] = useState<CommentSort>('top');
  const [list, setList] = useState<{ key: string; items: SocialComment[]; err: string } | null>(null);
  const [rev, setRev] = useState(0);
  const key = `${post.id}|${sort}|${rev}`;
  useEffect(() => {
    let live = true;
    socialApi.comments(post.id, sort, lang).then(
      r => { if (live) { if (r.reaction_variant) rememberVariant(r.reaction_variant); setList({ key, items: Array.isArray(r.comments) ? r.comments : [], err: '' }); } },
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
    onCount(1);
    trackSocial('social_comment', variant, { kind: c.parent_id ? 'reply' : 'top' });
  }, [onCount, variant]);
  const reload = () => setRev(x => x + 1);
  return (
    <section className="sf-comments" aria-labelledby="sfComH">
      <div className="sf-com-head">
        <h2 id="sfComH">{tt(`Пікірлер (${post.counts.comments})`, `Комментарии (${post.counts.comments})`)}</h2>
        <Seg filter label={tt('Пікірлерді сұрыптау', 'Сортировка комментариев')} cur={sort} onPick={k => setSort(k as CommentSort)}
          items={[['top', tt('Үздік', 'Лучшие')], ['new', tt('Жаңа', 'Новые')]]} />
      </div>
      {post.status === 'published' ? <CommentBox postId={post.id} parentId={null} onDone={added} root /> : null}
      {!cur ? <Loading /> : cur.err ? <ErrorState kind="" err={cur.err} retry={reload} /> : tree.length ? (
        <div className="sf-thread">{tree.map(n => <CommentItem key={n.c.id} n={n} post={post} variant={variant} patch={patchComment} onAdded={added} onReload={reload} />)}</div>
      ) : <p className="small muted">{tt('Әзірге пікір жоқ. Бірінші болып жазыңыз.', 'Пока нет комментариев. Напишите первым.')}</p>}
    </section>
  );
}

function CommentBox({ postId, parentId, onDone, root, onCancel }: { postId: string; parentId: string | null; onDone: (c: SocialComment) => void; root?: boolean; onCancel?: () => void }) {
  const { tt, lang } = useApp();
  const need = useNeedAccount();
  const [body, setBody] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const n = Array.from(body.trim()).length;
  const id = root ? 'sfCommentBox' : `sfReply-${parentId}`;
  return (
    <form className="sf-cbox" onSubmit={async e => {
      e.preventDefault();
      if (busy || n < 1 || n > SOCIAL_LIMITS.comment) return;
      if (!need()) return;
      setBusy(true); setErr('');
      try { const r = await socialApi.comment(postId, body.trim(), parentId, lang); setBody(''); onDone(r.comment); onCancel?.(); }
      catch (e2) { setErr(errText(e2)); } finally { setBusy(false); }
    }}>
      <label className="visually-hidden" htmlFor={id}>{root ? tt('Пікір жазу', 'Написать комментарий') : tt('Жауап жазу', 'Написать ответ')}</label>
      <textarea className="input" id={id} rows={root ? 2 : 2} maxLength={SOCIAL_LIMITS.comment} value={body} autoFocus={!root}
        placeholder={root ? tt('Пікір жазу…', 'Написать комментарий…') : tt('Жауап жазу…', 'Написать ответ…')} onFocus={() => { if (root) need(); }} onChange={e => setBody(e.target.value)} />
      <ErrorLine err={err} />
      <div className="sf-cbox-row">
        {onCancel ? <button className="btn ghost" type="button" onClick={onCancel}>{tt('Бас тарту', 'Отмена')}</button> : null}
        <button className="btn" type="submit" disabled={busy || n < 1}>{root ? tt('Жіберу', 'Отправить') : tt('Жауап беру', 'Ответить')}</button>
      </div>
    </form>
  );
}

function CommentItem({ n, post, variant, patch, onAdded, onReload }: {
  n: CommentNode; post: SocialPost; variant: ReactionVariant | null; patch: (id: string, f: (c: SocialComment) => SocialComment) => void;
  onAdded: (c: SocialComment) => void; onReload: () => void;
}) {
  const { tt, lang, toast, openSheet } = useApp();
  const need = useNeedAccount();
  const [open, setOpen] = useState(true);
  const [replying, setReplying] = useState(false);
  const c = n.c;
  const deleted = isDeletedComment(c);
  const replies = countReplies(n);
  const react = async (a: ReactAction) => {
    if (a.type === 'save' || !need()) return;
    const prev = { counts: c.counts, my: c.my };
    patch(c.id, x => reactReducer(x, a));
    try {
      const r = a.type === 'vote' ? await socialApi.commentVote(c.id, a.value, lang) : await socialApi.commentLike(c.id, a.liked, lang);
      if (r && r.counts && r.my) patch(c.id, x => withReaction(x, r));
      trackSocial('social_react', variant, { kind: 'comment_' + a.type });
    } catch (e) { patch(c.id, x => ({ ...x, counts: prev.counts, my: prev.my })); toast(errText(e)); }
  };
  const del = async () => {
    try { await socialApi.removeComment(c.id, lang); toast(tt('Пікір өшірілді', 'Комментарий удалён')); onReload(); } catch (e) { toast(errText(e)); }
  };
  return (
    <div className={`sf-comment d${n.depth}`}>
      <article aria-label={tt(`${c.author.name} пікірі`, `Комментарий: ${c.author.name}`)}>
        <header className="sf-chead">
          <Avatar a={c.author} small />
          <AuthorName a={c.author} />
          <span className="tiny muted"><Ago iso={c.created_at} /></span>
          {c.status === 'pending' ? <span className="badge b-sun">{tt('Модерацияда', 'На модерации')}</span> : null}
        </header>
        {deleted ? <p className="small muted sf-cbody">{tt('Пікір өшірілді', 'Комментарий удалён')}</p> : <p className="sf-cbody"><Linked text={c.body} /></p>}
        {!deleted ? (
          <div className="sf-actions sm">
            {variant ? <Reactions small variant={variant} counts={c.counts} my={c.my} onReact={a => void react(a)} /> : null}
            {post.status === 'published' ? (
              <button type="button" className="sf-act" aria-expanded={replying} aria-label={tt('Жауап беру', 'Ответить')} onClick={() => { if (need()) setReplying(r => !r); }}>
                <Icon n="reply" s={16} /> <span className="sf-act-t">{tt('Жауап', 'Ответ')}</span>
              </button>
            ) : null}
            <button type="button" className="sf-act sf-dots" aria-label={tt('Пікір әрекеттері', 'Действия с комментарием')} aria-haspopup="menu"
              onClick={() => openSheet(<ItemMenu target="comment" id={c.id} mine={c.my.is_author} onDelete={del} />)}><Icon n="more" s={16} /></button>
          </div>
        ) : null}
        {replying ? <CommentBox postId={post.id} parentId={c.id} onDone={onAdded} onCancel={() => setReplying(false)} /> : null}
      </article>
      {n.children.length ? (
        <>
          <button type="button" className="link-btn sf-toggle" aria-expanded={open} onClick={() => setOpen(o => !o)}>
            {open ? tt(`Жауаптарды жасыру (${replies})`, `Скрыть ответы (${replies})`) : tt(`${replies} жауапты көрсету`, `Показать ответы (${replies})`)}
          </button>
          {open ? <div className="sf-children" role="group" aria-label={tt('Жауаптар', 'Ответы')}>{n.children.map(k => <CommentItem key={k.c.id} n={k} post={post} variant={variant} patch={patch} onAdded={onAdded} onReload={onReload} />)}</div> : null}
        </>
      ) : null}
    </div>
  );
}

