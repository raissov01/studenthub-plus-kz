'use client';
/* «Университет жаңалықтары» (FEATURE_CAMPUS, was «Кампус сұрақтары»): a closed feed of one university. /campus the feed (topic chips with counts,
   new / top, the post of the day pinned on top), /campus?id=t:<topic> a topic, /campus?id=<n> a post with its answers
   or poll. Reading needs an account with that university; writing, answering and voting need a confirmed student
   status (the server decides). «Anonymous» hides the author from other students only: moderators always see it.
   No private messages. The composer is a sheet. */
import { useDraft } from '@/lib/draft';
import { DraftNote } from '@/components/draft-note';
import { useState } from 'react';
import { useApp } from '@/components/app';
import { DeskDetail, DeskList } from '@/components/desk';
import { Chip, ConfirmSheet, Empty, Icon, Row, SectionHead } from '@/components/ui';
import { agoDays, ErrorLine, errText, Feature, hasAccount, Loading, NotFound, SignInCard, useLoad } from '@/components/views/common';
import { ReportLink } from '@/components/views/community-ui';
import { OfficialAnnouncements } from '@/components/views/jobs-b2b';
import { useQueryId } from '@/components/views/subjects';
import { api, useAccount } from '@/lib/account';
import {
  CAMPUS_LIMITS, CAMPUS_TOPICS, draftBody, draftIssues, draftProblem, KIND_LABEL, parseCampusRoute, pollClosed, pollPercent, pollShowsResults,
  TOPIC_LABEL, type CampusAnswer, type CampusDetail, type CampusDraft, type CampusFeed, type CampusKind, type CampusMe, type CampusPoll,
  type CampusPost, type CampusTopic,
} from '@/lib/campusfeed';
import { useDesktop } from '@/lib/desktop';

export function CampusScreen() {
  return <Feature name="campus"><Gate /></Feature>;
}

const daysAgo = (iso: string) => Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 86_400_000));

function Gate() {
  const { tt, go } = useApp();
  const acc = useAccount();
  const r = parseCampusRoute(useQueryId());
  const me = useLoad<CampusMe>(hasAccount(acc) ? '/api/campus/me' : null);
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return <SignInCard text={tt('Кампус сұрақтары тек өз университетіңіздің студенттеріне ашық. Оқу үшін кіріңіз.', 'Вопросы кампуса открыты только студентам вашего университета. Чтобы читать, войдите.')} />;
  if (me.err) return <ErrorLine err={me.err} />;
  if (!me.data) return <Loading />;
  if (!me.data.member || me.data.block === 'no_university') {
    return (
      <div className="card">
        <p className="small">{tt('Кампус сұрақтарын оқу үшін профильде университетіңізді көрсетіңіз.', 'Чтобы читать вопросы кампуса, укажите университет в профиле.')}</p>
        <button className="btn block" type="button" onClick={() => go('edit')}>{tt('Профильді толтыру', 'Заполнить профиль')}</button>
      </div>
    );
  }
  if (r.kind === 'bad') return <NotFound />;
  if (r.kind === 'post') return <PostView id={r.id} me={me.data} />;
  return <><OfficialAnnouncements /><FeedView me={me.data} initialTopic={r.topic} reloadMe={me.reload} /></>;
}

/* ---------- small pieces ---------- */

function useAuthorName() {
  const { tt } = useApp();
  return (x: { anonymous: boolean; author: { name: string } | null; authorId?: number }) =>
    (x.author?.name ?? (x.anonymous ? tt('Аноним студент', 'Анонимный студент') : tt('Студент', 'Студент'))) + (x.authorId ? ` · id ${x.authorId}` : '');
}

/** why this student cannot write (null = can) */
function WriteNote({ me }: { me: CampusMe }) {
  const { tt } = useApp();
  if (me.canPost) return null;
  return (
    <p className="note cf-verify" role="status">
      {me.block === 'blocked' ? tt('Аккаунтыңыз шектелген: жазу уақытша жабық.', 'Ваш аккаунт ограничен: писать временно нельзя.')
        : tt('Жазу үшін студент мәртебесін растаңыз. Оқуға болады.', 'Чтобы писать, подтвердите статус студента. Читать можно.')}
    </p>
  );
}

function PrivacyNote() {
  const { tt } = useApp();
  return (
    <p className="tiny muted cf-privacy">{tt('Лента тек сіздің университетіңіздің студенттеріне көрінеді. «Аноним» басқа студенттерден атыңызды жасырады, бірақ автор сақталады және модераторларға көрінеді. Жеке хат жоқ.',
      'Лента видна только студентам вашего университета. «Аноним» скрывает имя от других студентов, но автор сохраняется и виден модераторам. Личных сообщений нет.')}</p>
  );
}

function RulesList() {
  const { tt } = useApp();
  return (
    <ul className="cf-rules small">
      <li>{tt('Жеке басқа тиісетін сөз, қорлау жоқ.', 'Без оскорблений и переходов на личности.')}</li>
      <li>{tt('Жеке адамдардың атын, телефонын, мекенжайын жарияламаңыз.', 'Не публикуйте имена, телефоны и адреса частных лиц.')}</li>
      <li>{tt('Біреудің жеке деректерін ашуға болмайды.', 'Нельзя раскрывать чужие личные данные.')}</li>
      <li>{tt('Емтихан жауаптарын сатуға не сатып алуға болмайды.', 'Нельзя продавать или покупать ответы на экзамены.')}</li>
      <li>{tt('Оқытушылар туралы — тек сабақ беру туралы пікір.', 'О преподавателях — только отзыв о преподавании.')}</li>
    </ul>
  );
}

function TeachersNote() {
  const { tt } = useApp();
  return <p className="note">{tt('Оқытушы туралы тек сабақ беру сапасын жазыңыз: түсіндіру, бағалау, кесте. Жеке өмірі мен сырт келбеті туралы жазбаларды модераторлар жасырады.',
    'О преподавателе пишите только о преподавании: объяснения, оценивание, расписание. Посты о личной жизни и внешности модераторы скрывают.')}</p>;
}

function Warn({ code }: { code: string }) {
  const { tt } = useApp();
  if (code === 'profanity') return <p className="small urgent" role="alert">{tt('Әдепсіз сөздерді алып тастаңыз.', 'Уберите нецензурные слова.')}</p>;
  if (code === 'has_contact') return <p className="small urgent" role="alert">{tt('Телефон, @username, email не сілтеме жазбаңыз.', 'Не пишите телефон, @username, email или ссылку.')}</p>;
  return null;
}

function VoteButton({ kind, id, score, voted, disabled, onDone }: { kind: 'post' | 'answer'; id: number; score: number; voted: boolean; disabled: boolean; onDone: () => void }) {
  const { tt, lang, toast } = useApp();
  const [busy, setBusy] = useState(false);
  return (
    <button className="cm-vote" type="button" aria-pressed={voted} disabled={disabled || busy}
      aria-label={tt(`Пайдалы, ${score} дауыс`, `Полезно, голосов: ${score}`)}
      onClick={async () => {
        setBusy(true);
        try { await api('/api/campus/vote', { method: 'POST', body: { kind, id, up: !voted }, lang }); onDone(); } catch (e) { toast(errText(e)); } finally { setBusy(false); }
      }}>
      <Icon n="check" s={16} /> <span className="num">{score}</span>
    </button>
  );
}

function postSub(p: CampusPost, tt: (kk: string, ru: string) => string, name: string) {
  return [tt(...KIND_LABEL[p.kind]), tt(...TOPIC_LABEL[p.topic]), name, tt(`${p.answers} жауап`, `ответов: ${p.answers}`), agoDays(daysAgo(p.createdAt), tt)].join(' · ');
}

function PostRow({ p }: { p: CampusPost }) {
  const { tt } = useApp();
  const name = useAuthorName();
  return (
    <Row go={'campus:' + p.id} icon={p.kind === 'poll' ? 'survey' : p.kind === 'discussion' ? 'chat' : 'qa'} title={p.title} sub={postSub(p, tt, name(p))}
      end={<span className="badge b-line num" aria-label={tt(`${p.score} дауыс`, `голосов: ${p.score}`)}><Icon n="check" s={12} /> {p.score}</span>} />
  );
}

/* ---------- feed ---------- */

function FeedView({ me, initialTopic, reloadMe }: { me: CampusMe; initialTopic: CampusTopic | ''; reloadMe: () => void }) {
  const { tt, openSheet } = useApp();
  const desktop = useDesktop();
  const [topic, setTopic] = useState<CampusTopic | ''>(initialTopic);
  const [sort, setSort] = useState<'new' | 'top'>('new');
  const [more, setMore] = useState<{ key: string; posts: CampusPost[]; next: number | undefined } | null>(null);
  const [busy, setBusy] = useState(false);
  const qs = new URLSearchParams();
  if (topic) qs.set('topic', topic);
  if (sort === 'top') qs.set('sort', 'top');
  const path = '/api/campus/posts' + (qs.toString() ? '?' + qs.toString() : '');
  const { data, err, reload } = useLoad<CampusFeed>(path);
  const extra = more?.key === path ? more : null;
  const next = extra ? extra.next : sort === 'top' ? data?.nextPage : data?.nextBefore;
  const pinned = !topic && data?.pinned ? data.pinned : null;
  const list = [...(data?.posts ?? []), ...(extra?.posts ?? [])].filter(p => p.id !== pinned?.id);
  const compose = () => openSheet(<Composer me={me} topic={topic} onDone={() => { reload(); reloadMe(); }} />);
  const loadMore = async () => {
    if (next === undefined || busy) return;
    setBusy(true);
    try {
      const q = new URLSearchParams(qs);
      q.set(sort === 'top' ? 'page' : 'before', String(next));
      const r = await api<CampusFeed>('/api/campus/posts?' + q.toString());
      setMore({ key: path, posts: [...(extra?.posts ?? []), ...r.posts], next: sort === 'top' ? r.nextPage : r.nextBefore });
    } catch { /* the button stays; a retry is one tap */ } finally { setBusy(false); }
  };
  const counts = data?.topics ?? {};
  const filters = (
    <>
      {me.canPost ? <button className="btn block" type="button" onClick={compose}><Icon n="plus" s={18} /> {tt('Сұрақ қою', 'Задать вопрос')}</button> : <WriteNote me={me} />}
      <div className={`chips${desktop ? ' wrap' : ''}`} role="group" aria-label={tt('Тақырыптар', 'Темы')}>
        <Chip pressed={!topic} onClick={() => setTopic('')}>{tt('Барлығы', 'Все')} <span className="num">{data?.total ?? ''}</span></Chip>
        {CAMPUS_TOPICS.map(t => (
          <Chip key={t} pressed={topic === t} onClick={() => setTopic(t)}>{tt(...TOPIC_LABEL[t])} <span className="num">{counts[t] ?? 0}</span></Chip>
        ))}
      </div>
      <div className="chips" role="group" aria-label={tt('Сұрыптау', 'Сортировка')}>
        <Chip pressed={sort === 'new'} onClick={() => setSort('new')}>{tt('Жаңалары', 'Новые')}</Chip>
        <Chip pressed={sort === 'top'} onClick={() => setSort('top')}>{tt('Үздіктері', 'Лучшие')}</Chip>
      </div>
    </>
  );
  const results = (
    <>
      <ErrorLine err={err} />
      {pinned ? (
        <section className="card cf-pinned" aria-label={tt('Күн посты', 'Пост дня')}>
          <span className="eyebrow"><Icon n="pin" s={14} /> {tt('Күн посты', 'Пост дня')}</span>
          <div className="group"><PostRow p={pinned} /></div>
        </section>
      ) : null}
      {!data && !err ? <Loading /> : list.length ? (
        <div className="group" aria-label={tt('Жазбалар', 'Записи')}>{list.map(p => <PostRow key={p.id} p={p} />)}</div>
      ) : data && !pinned ? (
        <Empty icon="users" action={me.canPost ? <button className="btn secondary" type="button" onClick={compose}>{tt('Бірінші сұрақты қою', 'Задать первый вопрос')}</button> : undefined}>
          {topic ? tt('Бұл тақырыпта әзірге жазба жоқ.', 'В этой теме пока нет записей.')
            : tt('Әзірге ешкім сұрамады. Жатақхана, кесте, асхана туралы бірінші болып сұраңыз.', 'Пока никто не спрашивал. Спросите первым — про общежитие, расписание, столовую.')}
        </Empty>
      ) : null}
      {next !== undefined && list.length ? <button className="btn ghost block" type="button" disabled={busy} onClick={loadMore}>{tt('Тағы көрсету', 'Показать ещё')}</button> : null}
    </>
  );
  if (desktop) return <DeskList label={tt('Сүзгілер', 'Фильтры')} filters={<>{filters}<PrivacyNote /></>}>{results}</DeskList>;
  return <>{filters}{results}<PrivacyNote /></>;
}

/* ---------- composer (sheet) ---------- */

function Composer({ me, topic, onDone }: { me: CampusMe; topic: CampusTopic | ''; onDone: () => void }) {
  const { tt, lang, go } = useApp();
  const blank: CampusDraft = { kind: 'question', topic, title: '', body: '', anonymous: false, options: ['', ''], days: 3, rules: false };
  const [d, setD] = useState<CampusDraft>(blank);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const draft = useDraft('campus.post', d, setD);
  const issues = draftIssues(d, me.rulesAccepted);
  const problem = draftProblem([d.title, d.body, ...(d.kind === 'poll' ? d.options : [])].join('\n'));
  const set = (p: Partial<CampusDraft>) => setD(x => ({ ...x, ...p }));
  const titleLen = Array.from(d.title.trim()).length;
  return (
    <form className="form" onSubmit={async e => {
      e.preventDefault();
      if (issues.length || busy) return;
      setBusy(true); setErr('');
      try {
        const r = await api<{ post: CampusPost }>('/api/campus/posts', { method: 'POST', body: draftBody(d), lang });
        draft.clear();
        onDone();
        go('campus:' + r.post.id);
      } catch (e2) { setErr(errText(e2)); } finally { setBusy(false); }
    }}>
      <h2>{tt('Жаңа жазба', 'Новая запись')}</h2>
      <div className="chips wrap" role="group" aria-label={tt('Түрі', 'Тип')}>
        {(['question', 'discussion', 'poll'] as CampusKind[]).map(k => <Chip key={k} pressed={d.kind === k} onClick={() => set({ kind: k })}>{tt(...KIND_LABEL[k])}</Chip>)}
      </div>
      <div className="field"><label htmlFor="cfTopic">{tt('Тақырып', 'Тема')}</label>
        <select className="input" id="cfTopic" value={d.topic} onChange={e => set({ topic: e.target.value as CampusTopic | '' })}>
          <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
          {CAMPUS_TOPICS.map(t => <option key={t} value={t}>{tt(...TOPIC_LABEL[t])}</option>)}
        </select></div>
      {d.topic === 'teachers' ? <TeachersNote /> : null}
      <div className="field"><label htmlFor="cfTitle">{d.kind === 'poll' ? tt('Сауалнама сұрағы', 'Вопрос опроса') : tt('Тақырыбы', 'Заголовок')}</label>
        <input className="input" id="cfTitle" maxLength={CAMPUS_LIMITS.title} value={d.title} onChange={e => set({ title: e.target.value })}
          placeholder={tt('Мысалы: Жатақханада ыстық су қашан қосылады?', 'Например: когда в общежитии включат горячую воду?')} />
        <span className="tiny muted num">{titleLen} / {CAMPUS_LIMITS.title}</span></div>
      <div className="field"><label htmlFor="cfBody">{tt('Толығырақ (міндетті емес)', 'Подробнее (необязательно)')}</label>
        <textarea className="input" id="cfBody" rows={4} maxLength={CAMPUS_LIMITS.body} value={d.body} onChange={e => set({ body: e.target.value })} /></div>
      {d.kind === 'poll' ? (
        <fieldset className="cm-fieldset">
          <legend>{tt('Жауап нұсқалары (2–6)', 'Варианты ответа (2–6)')}</legend>
          {d.options.map((o, i) => (
            <div key={i} className="cf-opt-edit">
              <input className="input" aria-label={tt(`${i + 1}-нұсқа`, `Вариант ${i + 1}`)} maxLength={CAMPUS_LIMITS.option} value={o}
                onChange={e => set({ options: d.options.map((x, k) => (k === i ? e.target.value : x)) })} />
              {d.options.length > CAMPUS_LIMITS.minOptions ? (
                <button className="btn ghost" type="button" aria-label={tt(`${i + 1}-нұсқаны өшіру`, `Удалить вариант ${i + 1}`)}
                  onClick={() => set({ options: d.options.filter((_, k) => k !== i) })}><Icon n="x" s={16} /></button>
              ) : null}
            </div>
          ))}
          {d.options.length < CAMPUS_LIMITS.maxOptions ? <button className="link-btn" type="button" style={{ alignSelf: 'flex-start' }} onClick={() => set({ options: [...d.options, ''] })}>+ {tt('Нұсқа қосу', 'Добавить вариант')}</button> : null}
          <div className="field"><label htmlFor="cfDays">{tt('Неше күн ашық тұрады', 'Сколько дней открыт')}</label>
            <select className="input" id="cfDays" value={d.days} onChange={e => set({ days: +e.target.value })}>
              {[1, 2, 3, 5, 7, 14].map(n => <option key={n} value={n}>{tt(`${n} күн`, `${n} дн.`)}</option>)}
            </select></div>
        </fieldset>
      ) : null}
      <label className="check"><input type="checkbox" checked={d.anonymous} onChange={e => set({ anonymous: e.target.checked })} />
        <span>{tt('Аноним жариялау', 'Опубликовать анонимно')}</span></label>
      {d.anonymous ? <p className="tiny muted">{tt('Басқа студенттерге «Аноним студент» болып көрінесіз. Модераторлар авторды көреді.', 'Другие студенты увидят «Анонимный студент». Модераторы видят автора.')}</p> : null}
      {!me.rulesAccepted ? (
        <div className="card cm-rule cf-rulecard" role="group" aria-labelledby="cfRulesH">
          <b id="cfRulesH">{tt('Кампус ережелері', 'Правила кампуса')}</b>
          <RulesList />
          <label className="check"><input type="checkbox" checked={d.rules} onChange={e => set({ rules: e.target.checked })} />
            <span>{tt('Ережелермен келісемін', 'Согласен с правилами')}</span></label>
        </div>
      ) : null}
      <Warn code={problem} />
      <DraftNote d={draft} onDiscard={() => setD(blank)} />
      <ErrorLine err={err} />
      <button className="btn block" type="submit" disabled={!!issues.length || busy}>{tt('Жариялау', 'Опубликовать')}</button>
      <p className="tiny muted">{tt(`Күніне ${me.limits.postsPerDay} жазбаға дейін.`, `До ${me.limits.postsPerDay} записей в день.`)}</p>
    </form>
  );
}

/* ---------- post ---------- */

function PollBlock({ post, poll, canVote, onVoted }: { post: CampusPost; poll: CampusPoll; canVote: boolean; onVoted: (p: CampusPoll) => void }) {
  const { tt, lang, toast, I } = useApp();
  const [busy, setBusy] = useState(false);
  const closed = pollClosed(poll);
  const results = pollShowsResults(poll) || closed;
  return (
    <div className="cf-poll" role="group" aria-label={tt('Сауалнама', 'Опрос')}>
      {results ? poll.options.map(o => {
        const pct = pollPercent(o.votes, poll.total);
        return (
          <div key={o.idx} className={`cf-opt${poll.myVote === o.idx ? ' mine' : ''}`}>
            <div className="cf-opt-head"><span>{o.label}{poll.myVote === o.idx ? ` · ${tt('сіздің таңдауыңыз', 'ваш выбор')}` : ''}</span><span className="num">{pct}%</span></div>
            <div className="cf-bar" aria-hidden="true"><span style={{ width: pct + '%' }} /></div>
          </div>
        );
      }) : poll.options.map(o => (
        <button key={o.idx} className="btn secondary block cf-opt-btn" type="button" disabled={!canVote || busy || closed}
          onClick={async () => {
            setBusy(true);
            try { const r = await api<{ poll: CampusPoll }>(`/api/campus/posts/${post.id}/poll`, { method: 'POST', body: { option: o.idx }, lang }); onVoted(r.poll); }
            catch (e) { toast(errText(e)); } finally { setBusy(false); }
          }}>{o.label}</button>
      ))}
      <span className="tiny muted">
        {closed ? tt('Сауалнама жабылды', 'Опрос закрыт') : tt(`${I.fDate(new Date(poll.closesAt))} дейін ашық`, `Открыт до ${I.fDate(new Date(poll.closesAt))}`)}
        {results && poll.total !== null ? ' · ' + tt(`${poll.total} дауыс`, `голосов: ${poll.total}`) : ''}
      </span>
    </div>
  );
}

function AnswerCard({ a, post, me, reload }: { a: CampusAnswer; post: CampusPost; me: CampusMe; reload: () => void }) {
  const { tt, lang, toast, openSheet } = useApp();
  const name = useAuthorName();
  const best = async (answerId: number | null) => {
    try {
      await api(`/api/campus/posts/${post.id}/best`, { method: 'POST', body: { answerId }, lang });
      toast(answerId ? tt('Үздік жауап белгіленді', 'Лучший ответ отмечен') : tt('Белгі алынды', 'Отметка снята')); reload();
    } catch (e) { toast(errText(e)); }
  };
  return (
    <article className={`card cm-answer${a.best ? ' accepted' : ''}`} aria-label={a.best ? tt('Үздік жауап', 'Лучший ответ') : tt('Жауап', 'Ответ')}>
      {a.best || a.editedByMod ? (
        <span className="badges">
          {a.best ? <span className="badge b-ok"><Icon n="check" s={14} /> {tt('Үздік жауап', 'Лучший ответ')}</span> : null}
          {a.editedByMod ? <span className="badge b-line">{tt('Модератор өңдеді', 'Изменено модератором')}</span> : null}
        </span>
      ) : null}
      <p className="cm-body">{a.body}</p>
      <div className="cm-meta"><span>{name(a)}</span><span>{agoDays(daysAgo(a.createdAt), tt)}</span></div>
      <div className="btn-row">
        <VoteButton kind="answer" id={a.id} score={a.score} voted={a.voted} disabled={a.mine || !me.canPost} onDone={reload} />
        {post.mine && post.kind === 'question' && post.status === 'active' && !a.mine ? (a.best
          ? <button className="btn ghost" type="button" onClick={() => best(null)}>{tt('Белгіні алу', 'Снять отметку')}</button>
          : <button className="btn secondary" type="button" onClick={() => best(a.id)}>{tt('Үздік жауап', 'Лучший ответ')}</button>) : null}
        {a.mine ? <button className="btn ghost" type="button" onClick={() => openSheet(<ConfirmSheet msg={tt('Жауапты өшіру керек пе?', 'Удалить ответ?')} yes={async () => {
          try { await api(`/api/campus/answers/${a.id}`, { method: 'DELETE', lang }); reload(); } catch (e) { toast(errText(e)); }
        }} />)}>{tt('Өшіру', 'Удалить')}</button> : null}
      </div>
      {!a.mine ? <ReportLink kind="campus_answer" id={a.id} /> : null}
    </article>
  );
}

function AnswerForm({ post, me, done }: { post: CampusPost; me: CampusMe; done: () => void }) {
  const { tt, lang } = useApp();
  const [body, setBody] = useState('');
  const [anon, setAnon] = useState(false);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const draft = useDraft('campus.answer.' + post.id, body, setBody);
  if (!me.canPost) return <WriteNote me={me} />;
  const n = Array.from(body.trim()).length;
  const problem = draftProblem(body);
  return (
    <form className="form card" onSubmit={async e => {
      e.preventDefault();
      if (busy || n < CAMPUS_LIMITS.minAnswer || problem) return;
      setBusy(true); setErr('');
      try { await api(`/api/campus/posts/${post.id}/answers`, { method: 'POST', body: { body: body.trim(), anonymous: anon }, lang }); draft.clear(); setBody(''); done(); }
      catch (e2) { setErr(errText(e2)); } finally { setBusy(false); }
    }}>
      <div className="field"><label htmlFor="cfAnswer">{post.kind === 'question' ? tt('Сіздің жауабыңыз', 'Ваш ответ') : tt('Пікіріңіз', 'Ваш комментарий')}</label>
        <textarea className="input" id="cfAnswer" rows={3} maxLength={CAMPUS_LIMITS.answer} value={body} onChange={e => setBody(e.target.value)} /></div>
      <label className="check"><input type="checkbox" checked={anon} onChange={e => setAnon(e.target.checked)} />
        <span>{tt('Аноним жауап беру', 'Ответить анонимно')}</span></label>
      {anon ? <p className="tiny muted">{tt('Басқа студенттерге «Аноним студент» болып көрінесіз. Модераторлар авторды көреді.', 'Другие студенты увидят «Анонимный студент». Модераторы видят автора.')}</p> : null}
      <Warn code={problem} />
      <DraftNote d={draft} onDiscard={() => setBody('')} />
      <ErrorLine err={err} />
      <button className="btn" type="submit" disabled={busy || n < CAMPUS_LIMITS.minAnswer || !!problem}>{tt('Жіберу', 'Отправить')}</button>
    </form>
  );
}

function PostView({ id, me }: { id: number; me: CampusMe }) {
  const { tt, go, lang, toast, openSheet } = useApp();
  const desktop = useDesktop();
  const name = useAuthorName();
  const { data, err, code, reload } = useLoad<CampusDetail>(`/api/campus/posts/${id}`);
  const [poll, setPoll] = useState<{ id: number; poll: CampusPoll } | null>(null);
  if (code === 'not_found') return <NotFound />;
  if (err) return <ErrorLine err={err} />;
  if (!data) return <Loading />;
  const p = data.post;
  const shownPoll = poll?.id === p.id ? poll.poll : p.poll;
  const main = (
    <>
      <article className="card" aria-labelledby="cfTitleH">
        <div className="badges">
          <span className="badge b-sky">{tt(...KIND_LABEL[p.kind])}</span>
          <button className="badge b-line cf-topic" type="button" onClick={() => go('campus:t:' + p.topic)}>{tt(...TOPIC_LABEL[p.topic])}</button>
          {p.editedByMod ? <span className="badge b-line">{tt('Модератор өңдеді', 'Изменено модератором')}</span> : null}
          {p.status === 'hidden' ? <span className="badge b-line">{tt('Жасырылған', 'Скрыто')}</span> : null}
        </div>
        <h1 id="cfTitleH" className="subj-title">{p.title}</h1>
        {p.body ? <p className="cm-body">{p.body}</p> : null}
        {shownPoll ? <PollBlock post={p} poll={shownPoll} canVote={me.canPost} onVoted={x => { setPoll({ id: p.id, poll: x }); }} /> : null}
        <div className="cm-meta"><span>{name(p)}</span><span>{agoDays(daysAgo(p.createdAt), tt)}</span></div>
        <div className="btn-row">
          <VoteButton kind="post" id={p.id} score={p.score} voted={p.voted} disabled={p.mine || !me.canPost} onDone={reload} />
          {p.mine ? <button className="btn ghost" type="button" onClick={() => openSheet(<ConfirmSheet msg={tt('Жазбаны өшіру керек пе?', 'Удалить запись?')} yes={async () => {
            try { await api(`/api/campus/posts/${p.id}`, { method: 'DELETE', lang }); go('campus', { replace: true }); } catch (e) { toast(errText(e)); }
          }} />)}>{tt('Өшіру', 'Удалить')}</button> : null}
        </div>
        {!p.mine ? <ReportLink kind="campus_post" id={p.id} /> : null}
      </article>
      <SectionHead title={p.kind === 'question' ? tt(`Жауаптар (${data.answers.length})`, `Ответы (${data.answers.length})`) : tt(`Пікірлер (${data.answers.length})`, `Комментарии (${data.answers.length})`)} />
      {data.answers.length ? data.answers.map(a => <AnswerCard key={a.id} a={a} post={p} me={me} reload={reload} />)
        : <p className="small muted">{tt('Әзірге жауап жоқ. Бірінші болып жазыңыз.', 'Пока нет ответов. Напишите первым.')}</p>}
      {p.status === 'active' ? <AnswerForm post={p} me={me} done={reload} /> : null}
      {desktop ? null : <PrivacyNote />}
    </>
  );
  if (!desktop) return main;
  return (
    <DeskDetail label={tt('Жазба туралы', 'О записи')} main={main} rail={<>
      <div className="group">
        <Row icon="users" title={tt('Университет жаңалықтары', 'Новости университета')} sub={tt(...TOPIC_LABEL[p.topic])} onClick={() => go('campus:t:' + p.topic)} />
        <Row icon="clock" title={agoDays(daysAgo(p.createdAt), tt)} sub={name(p)} chev={false} />
      </div>
      <div className="card"><b>{tt('Кампус ережелері', 'Правила кампуса')}</b><RulesList /></div>
      <PrivacyNote />
    </>} />
  );
}

/* ---------- entry points ---------- */

/** home: one compact card while the feed has fresh posts (FEATURE_CAMPUS, signed in with a university) */
export function CampusShortcut({ on }: { on: boolean }) {
  const { tt } = useApp();
  const acc = useAccount();
  const me = useLoad<CampusMe>(on && hasAccount(acc) ? '/api/campus/me' : null);
  if (!on || !me.data?.member || !me.data.recent) return null;
  const pin = me.data.pinned;
  return (
    <div className="group" id="campusShortcut">
      <Row go={pin ? 'campus:' + pin.id : 'campus'} icon="users" title={tt('Университет жаңалықтары', 'Новости университета')}
        sub={pin ? tt(`Күн посты: ${pin.title}`, `Пост дня: ${pin.title}`) : tt(`Аптада ${me.data.recent} жаңа жазба`, `Новых записей за неделю: ${me.data.recent}`)} />
    </div>
  );
}
