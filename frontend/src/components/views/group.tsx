'use client';
/* «Менің тобым» (/group, FEATURE_GROUPS): create a study group (the creator is its starosta) or join one by code / link
   (/group?join=CODE, also the bot's /start group_CODE), and the group page (/group?id=<id>): the week timetable with
   numerator / denominator weeks, the starosta's tools (add a class, repeat it on other days, paste a table, import the own
   device timetable, change or cancel a class for one day, edit / remove a class with an alert to members), announcements,
   members and hand-over. API: docs/groups.md; pure logic: lib/groups.ts; the shared copy for home and the calendar:
   lib/groupstore.ts. */
import { useState } from 'react';
import { copyText, useApp } from '@/components/app';
import { ConfirmSheet, Empty, Icon, Row, SectionHead, UniversitySelect } from '@/components/ui';
import { ErrorLine, ErrorState, errText, Feature, Loading, NotFound, SavedNote, SignInCard, hasAccount, useLoad, useQueryParam } from '@/components/views/common';
import { useQueryId } from '@/components/views/subjects';
import { api, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import {
  fromManual, groupDay, joinLinks, KINDS, occurs, PARITIES, parsePaste, pollInput, pollShare, repeatOn, weekParity, ymdOf,
  type Broadcast, type EntryIn, type Group, type GroupDetail, type GroupEntry, type Kind, type Parity, type PollIn, type VerifyQueue,
} from '@/lib/groups';
import { reloadGroups, useMyGroups } from '@/lib/groupstore';

type TT = (kk: string, ru: string) => string;
const DAYS = [0, 1, 2, 3, 4, 5, 6];

export const kindLabel = (k: Kind | string, tt: TT) =>
  k === 'practice' ? tt('Практика', 'Практика') : k === 'lab' ? tt('Зертханалық', 'Лабораторная') : tt('Дәріс', 'Лекция');
export const parityLabel = (p: Parity | string, tt: TT) =>
  p === 'num' ? tt('Алым апта', 'Числитель') : p === 'den' ? tt('Бөлім апта', 'Знаменатель') : tt('Әр апта', 'Каждую неделю');

/** the /timetable screen's link to the group: the student's groups, or how to join one */
export function GroupCard() {
  const { tt, go } = useApp();
  const on = !!useConfig().features.groups;
  const acc = useAccount();
  const mine = useMyGroups();
  if (!on || !hasAccount(acc)) return null;
  const own = (mine?.groups ?? []).filter(g => g.role !== 'official'); // the official timetable has its own card (official-tt.tsx)
  if (own.length) {
    return (
      <section className="section" id="ttGroups">
        <SectionHead title={tt('Топ кестесі', 'Расписание группы')} />
        <div className="group">
          {own.map(g => <Row key={g.id} go={'group:' + g.id} icon="users" title={g.name}
            sub={g.role === 'starosta' ? tt('Сіз старостасыз — кестені осында өзгертесіз', 'Вы староста — расписание меняется здесь') : tt('Топ сабақтары басты бетте және күнтізбеде', 'Пары группы — на главной и в календаре')} />)}
        </div>
      </section>
    );
  }
  return (
    <div className="card" id="ttGroupInvite">
      <span className="row-title">{tt('Топ кестесі', 'Расписание группы')}</span>
      <span className="row-sub">{tt('Староста кестені бір рет енгізеді — бүкіл топ көреді, өзгеріс болса хабарлама келеді.', 'Староста вносит расписание один раз — его видит вся группа, об изменениях приходит уведомление.')}</span>
      <button className="btn ghost" type="button" id="ttGroupOpen" onClick={() => go('group')}><Icon n="users" s={18} /> {tt('Топқа қосылу не топ құру', 'Вступить в группу или создать')}</button>
    </div>
  );
}

export function GroupScreen() {
  const id = useQueryId();
  return <Feature name="groups">{id && /^\d+$/.test(id) ? <Signed><GroupPage id={id} /></Signed> : id ? <NotFound /> : <Signed><GroupHome /></Signed>}</Feature>;
}

function Signed({ children }: { children: React.ReactNode }) {
  const { tt } = useApp();
  const acc = useAccount();
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return <SignInCard text={tt('Топқа қосылу үшін аккаунтқа кіріңіз.', 'Чтобы вступить в группу, войдите в аккаунт.')} />;
  return <>{children}</>;
}

/* ---------- no group chosen: join, create, my groups ---------- */
function GroupHome() {
  const { tt, lang, go, toast } = useApp();
  const acc = useAccount();
  const mine = useMyGroups();
  const joinParam = useQueryParam('join') ?? '';
  const [code, setCode] = useState(joinParam);
  const [uni, setUni] = useState(acc.user?.university ?? '');
  const [name, setName] = useState('');
  const [start, setStart] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [cerr, setCerr] = useState('');
  const join = async () => {
    if (busy || !code.trim()) return;
    setBusy(true); setErr('');
    try {
      const r = await api<{ group: Group }>('/api/groups/join', { method: 'POST', body: { code }, lang });
      await reloadGroups();
      toast(tt(`«${r.group.name}» тобына қосылдыңыз`, `Вы вступили в группу «${r.group.name}»`));
      go('group:' + r.group.id, { replace: true });
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  const create = async () => {
    if (busy) return;
    setBusy(true); setCerr('');
    try {
      const r = await api<{ group: Group }>('/api/groups', { method: 'POST', body: { university: uni, name, semester_start: start }, lang });
      await reloadGroups();
      toast(tt('Топ құрылды. Енді кестені қосыңыз.', 'Группа создана. Теперь добавьте расписание.'));
      go('group:' + r.group.id);
    } catch (e) { setCerr(errText(e)); } finally { setBusy(false); }
  };
  return (
    <>
      {mine?.groups.some(g => g.role !== 'official') ? (
        <section className="section" id="myGroups">
          <SectionHead title={tt('Менің топтарым', 'Мои группы')} />
          <div className="group">{mine.groups.filter(g => g.role !== 'official').map(g => <Row key={g.id} go={'group:' + g.id} icon="users" title={g.name}
            sub={`${g.university} · ${g.role === 'starosta' ? tt('сіз старостасыз', 'вы староста') : tt(`${g.members} қатысушы`, `${g.members} участников`)}`} />)}</div>
        </section>
      ) : null}
      <form className="card form" id="groupJoin" onSubmit={e => { e.preventDefault(); void join(); }}>
        <h2>{tt('Топқа қосылу', 'Вступить в группу')}</h2>
        <div className="field"><label htmlFor="gjCode">{tt('Топ коды', 'Код группы')}</label>
          <input className="input" id="gjCode" autoComplete="off" autoCapitalize="characters" maxLength={80} value={code} placeholder="ABCD-EFGH" onChange={e => { setCode(e.target.value); setErr(''); }} /></div>
        <p className="tiny muted">{tt('Кодты не сілтемені старостадан сұраңыз.', 'Код или ссылку спросите у старосты.')}</p>
        <ErrorLine err={err} />
        <button className="btn" type="submit" disabled={busy || !code.trim()}><Icon n="users" s={18} /> {tt('Қосылу', 'Вступить')}</button>
      </form>
      <form className="card form" id="groupCreate" onSubmit={e => { e.preventDefault(); void create(); }}>
        <h2>{tt('Топ құру (староста)', 'Создать группу (староста)')}</h2>
        <div className="field"><label htmlFor="gcUni">{tt('Университет', 'Университет')}</label>
          <UniversitySelect id="gcUni" value={uni} onChange={setUni} required /></div>
        <div className="field"><label htmlFor="gcName">{tt('Топ атауы', 'Название группы')}</label>
          <input className="input" id="gcName" required minLength={2} maxLength={40} autoComplete="off" value={name} placeholder="ВТ-21-1" onChange={e => { setName(e.target.value); setCerr(''); }} /></div>
        <div className="field"><label htmlFor="gcStart">{tt('Семестр басталған күн', 'Дата начала семестра')} <span className="cal-opt">{tt('алым/бөлім аптасы үшін', 'для числителя/знаменателя')}</span></label>
          <input className="input" id="gcStart" type="date" value={start} onChange={e => setStart(e.target.value)} /></div>
        <ErrorLine err={cerr} />
        <button className="btn ghost" type="submit" disabled={busy || name.trim().length < 2 || uni.trim().length < 2}><Icon n="plus" s={18} /> {tt('Топ құру', 'Создать группу')}</button>
      </form>
    </>
  );
}

/* ---------- one group ---------- */
function GroupPage({ id }: { id: string }) {
  const { tt, lang, go, toast, openSheet, closeSheet, S } = useApp();
  const cfg = useConfig();
  const q = useLoad<GroupDetail>(`/api/groups/${id}`);
  const [edit, setEdit] = useState<GroupEntry | null>(null);
  if (q.code === 'not_found') return <NotFound />;
  if (q.err && !q.data) return <ErrorState kind={q.kind} err={q.err} retry={q.reload} />;
  if (!q.data) return <Loading />;
  const d = q.data;
  const g = d.group;
  const star = g.role === 'starosta';
  const refresh = () => { q.reload(); void reloadGroups(); };
  const call = async (path: string, method: string, body?: unknown, done?: string) => {
    try {
      await api(`/api/groups/${g.id}${path}`, { method, body, lang });
      if (done) toast(done);
      closeSheet();
      refresh();
      return true;
    } catch (e) { toast(errText(e)); return false; }
  };
  const today = ymdOf(new Date());
  const parity = g.semester_start ? weekParity(g.semester_start, today) : null;
  const links = joinLinks(g.join_code, typeof window === 'undefined' ? '' : window.location.origin, cfg.botUsername);
  const mineView = { groups: [g], entries: d.entries, overrides: d.overrides, broadcasts: d.broadcasts, today };
  const todays = groupDay(mineView, today);
  const dayName = (wd: number) => tt(['Дүйсенбі', 'Сейсенбі', 'Сәрсенбі', 'Бейсенбі', 'Жұма', 'Сенбі', 'Жексенбі'][wd], ['Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье'][wd]);
  const entryName = (e: GroupEntry) => `${dayName(e.wd)} ${e.t} ${e.subject}`;

  return (
    <>
      <SavedNote at={q.savedAt} />
      <section className="card" id="groupHead">
        <h2>{g.name}</h2>
        <p className="row-sub">{g.university} · {tt(`${g.members} қатысушы`, `${g.members} участников`)}{star ? ' · ' + tt('сіз старостасыз', 'вы староста') : ''}</p>
        <p id="groupParity">{parity ? <span className="badge b-ok">{tt('Бұл апта: ', 'Эта неделя: ') + parityLabel(parity, tt).toLowerCase()}</span>
          : <span className="badge b-line">{tt('Семестр басы белгісіз: алым/бөлім сабақтары әр апта көрінеді', 'Начало семестра не указано: пары числителя и знаменателя видны каждую неделю')}</span>}</p>
        <div className="field"><span className="tiny muted">{tt('Қосылу коды', 'Код для вступления')}</span> <b className="num" id="groupCode">{g.join_code}</b></div>
        <div className="btn-row">
          <button className="btn ghost" type="button" onClick={() => copyText(links.web, toast, tt)}><Icon n="copy" s={18} /> {tt('Сілтемені көшіру', 'Скопировать ссылку')}</button>
          {links.tg ? <button className="btn ghost" type="button" onClick={() => copyText(links.tg!, toast, tt)}><Icon n="send" s={18} /> {tt('Telegram сілтемесі', 'Ссылка для Telegram')}</button> : null}
          {star ? <button className="btn ghost" type="button" id="groupNewCode" onClick={() => openSheet(<ConfirmSheet msg={tt('Жаңа код жасау керек пе? Ескі код пен сілтеме жұмыс істемей қалады; қатысушылар топта қалады.', 'Создать новый код? Старый код и ссылка перестанут работать; участники останутся в группе.')}
            yesLabel={tt('Жаңа код', 'Новый код')} yes={() => void call('/code', 'POST', undefined, tt('Жаңа код жасалды', 'Новый код создан'))} />)}><Icon n="sync" s={18} /> {tt('Жаңа код', 'Новый код')}</button> : null}
        </div>
      </section>

      {todays.some(o => o.changed) ? (
        <section className="section" id="groupToday">
          <SectionHead title={tt('Бүгінгі өзгерістер', 'Изменения сегодня')} />
          {todays.filter(o => o.changed).map(o => (
            <p key={o.id} className="card tt-change" role="status">{o.cancelled ? tt(`${o.t} «${o.subject}» болмайды`, `${o.t} «${o.subject}» отменена`)
              : tt(`${o.t} «${o.subject}»: аудитория ${o.room || '—'}`, `${o.t} «${o.subject}»: аудитория ${o.room || '—'}`)}{o.note ? ` — ${o.note}` : ''}</p>
          ))}
        </section>
      ) : null}

      <section className="section" id="groupWeek">
        <SectionHead title={tt('Топ кестесі', 'Расписание группы')} />
        {d.entries.length ? DAYS.filter(wd => d.entries.some(e => e.wd === wd)).map(wd => (
          <div key={wd} className="section" aria-label={dayName(wd)}>
            <h3 className="tiny muted">{dayName(wd)}</h3>
            <ul className="group">
              {d.entries.filter(e => e.wd === wd).map(e => (
                <li key={e.id} className="row tt-row" data-entry={e.id}>
                  <span className="up-when"><b className="num">{e.t}</b><span className="num">{e.end}</span></span>
                  <span className="row-main"><span className="row-title">{e.subject}</span>
                    <span className="row-sub">{[kindLabel(e.kind, tt), e.room ? tt('аудитория', 'аудитория') + ' ' + e.room : '', e.teacher, e.parity !== 'every' ? parityLabel(e.parity, tt) : ''].filter(Boolean).join(', ')}</span></span>
                  {star ? (
                    <>
                      <button className="icon-btn" type="button" onClick={() => openSheet(<OverrideSheet g={g} e={e} overrides={d.overrides} onSave={(date, body) => call(`/entries/${e.id}/overrides/${date}`, 'PUT', body, tt('Топқа хабарланды', 'Группа уведомлена'))}
                        onRevert={date => call(`/entries/${e.id}/overrides/${date}`, 'DELETE', undefined, tt('Өзгеріс алынды', 'Изменение отменено'))} />)}
                        aria-label={tt('Бір күнге өзгерту: ', 'Изменить на один день: ') + e.subject}><Icon n="calendar" s={20} /></button>
                      <button className="icon-btn" type="button" onClick={() => openSheet(<RepeatSheet e={e} dayName={dayName} onSave={days => call('/entries', 'POST', { entries: repeatOn(e, days) }, tt('Сабақ көшірілді', 'Пара скопирована'))} />)}
                        aria-label={tt('Басқа күндерге көшіру: ', 'Скопировать на другие дни: ') + e.subject}><Icon n="copy" s={20} /></button>
                      <button className="icon-btn" type="button" onClick={() => setEdit(e)} aria-label={tt('Өзгерту: ', 'Изменить: ') + e.subject}><Icon n="edit" s={20} /></button>
                      <button className="icon-btn" type="button" onClick={() => openSheet(<ConfirmSheet msg={tt(`«${entryName(e)}» кестеден алынсын ба? Топқа хабарлама барады.`, `Убрать «${entryName(e)}» из расписания? Группа получит уведомление.`)}
                        yesLabel={tt('Алып тастау', 'Убрать')} yes={() => void call(`/entries/${e.id}`, 'DELETE', undefined, tt('Сабақ алынды', 'Пара убрана'))} />)}
                        aria-label={tt('Өшіру: ', 'Удалить: ') + e.subject}><Icon n="trash" s={20} /></button>
                    </>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
        )) : <Empty icon="timetable">{star ? tt('Кесте әлі бос. Төменнен сабақ қосыңыз не кестені Excel-ден қойыңыз.', 'Расписание пока пустое. Добавьте пары ниже или вставьте таблицу из Excel.') : tt('Староста кестені әлі қоспады.', 'Староста ещё не добавил расписание.')}</Empty>}
      </section>

      {star ? (
        <>
          <EntryForm key={edit?.id ?? 'new'} edit={edit} dayName={dayName} onDone={() => setEdit(null)}
            onSave={(body, notify) => (edit ? call(`/entries/${edit.id}`, 'PATCH', { ...body, notify }, notify ? tt('Сақталды, топқа хабарланды', 'Сохранено, группа уведомлена') : tt('Сақталды', 'Сохранено'))
              : call('/entries', 'POST', { entries: [body] }, tt('Сабақ қосылды', 'Пара добавлена')))} />
          <PasteImport onSave={rows => call('/entries', 'POST', { entries: rows }, tt(`${rows.length} сабақ қосылды`, `Добавлено пар: ${rows.length}`))} />
          {S.timetable.length ? (
            <button className="btn ghost block" type="button" id="groupImportOwn" onClick={() => openSheet(<ConfirmSheet
              msg={tt(`Өз кестеңіздегі ${S.timetable.length} сабақ топқа қосылсын ба? Бүкіл топ көреді.`, `Добавить ${S.timetable.length} пар из вашего расписания в группу? Их увидит вся группа.`)}
              yesLabel={tt('Қосу', 'Добавить')} yes={() => void call('/entries', 'POST', { entries: fromManual(S.timetable) }, tt('Өз кестеңіз топқа қосылды', 'Ваше расписание добавлено в группу'))} />)}>
              <Icon n="sync" s={18} /> {tt('Өз кестемді топқа қосу', 'Перенести моё расписание в группу')}
            </button>
          ) : null}
          <SemesterForm g={g} onSave={v => call('', 'PATCH', { semester_start: v }, tt('Сақталды', 'Сохранено'))} />
        </>
      ) : null}

      <section className="section" id="groupNews">
        <SectionHead title={tt('Старостаның хабарламалары', 'Объявления старосты')} />
        {star ? <BroadcastForm today={today} onSave={body => call('/broadcasts', 'POST', body, tt('Хабарлама жіберілді', 'Объявление отправлено'))} /> : null}
        {d.broadcasts.length ? (
          <ul className="group">{d.broadcasts.map(b => (
            <li key={b.id} className="row"><span className="row-main"><span className="row-title" style={{ whiteSpace: 'pre-wrap' }}>{b.body}</span>
              <span className="row-sub">{[b.due_date ? tt('мерзімі ', 'срок ') + b.due_date.split('-').reverse().join('.') : '', new Date(b.created_at).toLocaleDateString(lang === 'kk' ? 'kk-KZ' : lang)].filter(Boolean).join(' · ')}</span>
              {b.link_url && /^https:\/\//.test(b.link_url) ? <a className="link-btn" href={b.link_url} target="_blank" rel="noopener noreferrer">{b.link_url}</a> : null}
              {b.poll ? <PollBox b={b} gid={g.id} onVoted={refresh} /> : null}</span></li>
          ))}</ul>
        ) : <p className="tiny muted">{tt('Әзірге хабарлама жоқ. Топ чаты Telegram-да қалады; мұнда тек старостаның маңызды хабарлары.', 'Объявлений пока нет. Чат группы остаётся в Telegram; здесь только важные объявления старосты.')}</p>}
      </section>

      {star && cfg.features.verify ? <VerifyRequests gid={g.id} /> : null}

      {star && d.members ? (
        <section className="section" id="groupMembers">
          <SectionHead title={tt(`Қатысушылар (${d.members.length})`, `Участники (${d.members.length})`)} />
          <ul className="group">{d.members.map(m => (
            <li key={m.user_id} className="row"><span className="row-main"><span className="row-title">{m.name || (m.username ? '@' + m.username : tt('Студент', 'Студент'))}</span>
              <span className="row-sub">{m.role === 'starosta' ? tt('Староста', 'Староста') : tt('Қатысушы', 'Участник')}</span></span>
              {m.role === 'member' ? (
                <>
                  <button className="icon-btn" type="button" aria-label={tt('Старосталықты беру: ', 'Передать роль старосты: ') + (m.name ?? '')}
                    onClick={() => openSheet(<ConfirmSheet msg={tt('Старосталық осы адамға берілсін бе? Сіз қатардағы қатысушы боласыз.', 'Передать роль старосты этому человеку? Вы станете обычным участником.')}
                      yesLabel={tt('Беру', 'Передать')} yes={() => void call('/starosta', 'POST', { user_id: m.user_id }, tt('Старосталық берілді', 'Роль старосты передана'))} />)}><Icon n="award" s={20} /></button>
                  <button className="icon-btn" type="button" aria-label={tt('Топтан шығару: ', 'Исключить: ') + (m.name ?? '')}
                    onClick={() => openSheet(<ConfirmSheet msg={tt('Бұл адам топтан шығарылсын ба?', 'Исключить этого человека из группы?')} yesLabel={tt('Шығару', 'Исключить')}
                      yes={() => void call(`/members/${m.user_id}`, 'DELETE', undefined, tt('Шығарылды', 'Исключён'))} />)}><Icon n="x" s={20} /></button>
                </>
              ) : null}
            </li>
          ))}</ul>
        </section>
      ) : null}

      <button className="btn ghost block" type="button" id="groupLeave" onClick={() => openSheet(<ConfirmSheet
        msg={star && g.members > 1 ? tt('Алдымен старосталықты басқа қатысушыға беріңіз.', 'Сначала передайте роль старосты другому участнику.') : tt('Топтан шығу керек пе? Топ кестесі сіздің бетіңізден кетеді.', 'Выйти из группы? Расписание группы исчезнет у вас.')}
        yesLabel={tt('Шығу', 'Выйти')} yes={() => { void call('/leave', 'POST', undefined, tt('Топтан шықтыңыз', 'Вы вышли из группы')).then(ok => { if (ok) go('group', { replace: true }); }); }} />)}>
        <Icon n="logout" s={18} /> {tt('Топтан шығу', 'Выйти из группы')}
      </button>
    </>
  );
}

function EntryForm({ edit, dayName, onSave, onDone }: { edit: GroupEntry | null; dayName: (wd: number) => string; onSave: (e: EntryIn, notify: boolean) => Promise<boolean>; onDone: () => void }) {
  const { tt } = useApp();
  const [f, setF] = useState<EntryIn>(edit ? { wd: edit.wd, t: edit.t, end: edit.end, subject: edit.subject, room: edit.room, teacher: edit.teacher, kind: edit.kind, parity: edit.parity }
    : { wd: 0, t: '', end: '', subject: '', room: '', teacher: '', kind: 'lecture', parity: 'every' });
  const [notify, setNotify] = useState(true);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<EntryIn>) => { setF({ ...f, ...p }); setErr(''); };
  return (
    <form className="card form" id="groupEntryForm" noValidate onSubmit={async e => {
      e.preventDefault();
      if (!f.subject.trim()) { setErr(tt('Пән атауын жазыңыз.', 'Укажите название предмета.')); return; }
      if (!f.t || !f.end || f.end <= f.t) { setErr(tt('Басталуы мен аяқталуын көрсетіңіз; аяқталуы кейін болуы керек.', 'Укажите начало и конец; конец должен быть позже.')); return; }
      setBusy(true);
      const ok = await onSave({ ...f, subject: f.subject.trim(), room: f.room.trim(), teacher: f.teacher.trim() }, notify);
      setBusy(false);
      if (ok) { if (edit) onDone(); else setF({ ...f, subject: '', room: '', teacher: '', t: '', end: '' }); }
    }}>
      <h2>{edit ? tt('Сабақты өзгерту', 'Изменить пару') : tt('Сабақ қосу', 'Добавить пару')}</h2>
      <div className="field"><label htmlFor="geSubject">{tt('Пән', 'Предмет')}</label>
        <input className="input" id="geSubject" maxLength={120} autoComplete="off" value={f.subject} onChange={e => set({ subject: e.target.value })} /></div>
      <div className="cal-form-row">
        <div className="field"><label htmlFor="geDay">{tt('Апта күні', 'День недели')}</label>
          <select className="input" id="geDay" value={f.wd} onChange={e => set({ wd: Number(e.target.value) })}>{DAYS.map(d => <option key={d} value={d}>{dayName(d)}</option>)}</select></div>
        <div className="field"><label htmlFor="geParity">{tt('Апта', 'Неделя')}</label>
          <select className="input" id="geParity" value={f.parity} onChange={e => set({ parity: e.target.value as Parity })}>{PARITIES.map(p => <option key={p} value={p}>{parityLabel(p, tt)}</option>)}</select></div>
      </div>
      <div className="cal-form-row cal-time-row">
        <div className="field"><label htmlFor="geStart">{tt('Басталуы', 'Начало')}</label><input className="input" id="geStart" type="time" value={f.t} onChange={e => set({ t: e.target.value })} /></div>
        <div className="field"><label htmlFor="geEnd">{tt('Аяқталуы', 'Окончание')}</label><input className="input" id="geEnd" type="time" value={f.end} onChange={e => set({ end: e.target.value })} /></div>
      </div>
      <div className="cal-form-row">
        <div className="field"><label htmlFor="geRoom">{tt('Аудитория', 'Аудитория')}</label><input className="input" id="geRoom" maxLength={40} autoComplete="off" value={f.room} onChange={e => set({ room: e.target.value })} /></div>
        <div className="field"><label htmlFor="geKind">{tt('Түрі', 'Тип')}</label>
          <select className="input" id="geKind" value={f.kind} onChange={e => set({ kind: e.target.value as Kind })}>{KINDS.map(k => <option key={k} value={k}>{kindLabel(k, tt)}</option>)}</select></div>
      </div>
      <div className="field"><label htmlFor="geTeacher">{tt('Оқытушы', 'Преподаватель')} <span className="cal-opt">{tt('міндетті емес', 'необязательно')}</span></label>
        <input className="input" id="geTeacher" maxLength={80} autoComplete="off" value={f.teacher} onChange={e => set({ teacher: e.target.value })} /></div>
      {edit ? <label className="check"><input type="checkbox" checked={notify} onChange={e => setNotify(e.target.checked)} /> {tt('Топқа хабарлау', 'Уведомить группу')}</label> : null}
      {err ? <p className="field-err" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn" type="submit" disabled={busy}><Icon n={edit ? 'check' : 'plus'} s={18} /> {edit ? tt('Сақтау', 'Сохранить') : tt('Қосу', 'Добавить')}</button>
        {edit ? <button className="btn ghost" type="button" onClick={onDone}>{tt('Болдырмау', 'Отмена')}</button> : null}
      </div>
    </form>
  );
}

function PasteImport({ onSave }: { onSave: (rows: EntryIn[]) => Promise<boolean> }) {
  const { tt } = useApp();
  const [text, setText] = useState('');
  const parsed = parsePaste(text);
  return (
    <details className="card" id="groupPaste">
      <summary className="link-btn">{tt('Кестені Excel / Google Sheets-тен қою', 'Вставить расписание из Excel / Google Sheets')}</summary>
      <p className="tiny muted">{tt('Әр жол — бір сабақ: күн, уақыт (08:00-09:20), пән, аудитория, оқытушы, түрі, апта (алым/бөлім). Бағандар Tab, «;» не «,» арқылы.', 'Каждая строка — одна пара: день, время (08:00-09:20), предмет, аудитория, преподаватель, тип, неделя (числ./знам.). Столбцы через Tab, «;» или «,».')}</p>
      <label className="sr-only" htmlFor="gpText">{tt('Кесте мәтіні', 'Текст расписания')}</label>
      <textarea className="input" id="gpText" rows={6} maxLength={20000} value={text} onChange={e => setText(e.target.value)} placeholder={'Дүйсенбі\t08:00-09:20\tМатематика\t305\tАхметов А.\tДәріс'} />
      {text.trim() ? <p className="tiny" id="gpPreview">{tt(`Оқылды: ${parsed.rows.length} сабақ`, `Распознано пар: ${parsed.rows.length}`)}{parsed.errors.length ? tt(`; оқылмаған жолдар: ${parsed.errors.join(', ')}`, `; не распознаны строки: ${parsed.errors.join(', ')}`) : ''}</p> : null}
      <button className="btn ghost" type="button" disabled={!parsed.rows.length} onClick={async () => { if (await onSave(parsed.rows)) setText(''); }}><Icon n="plus" s={18} /> {tt('Кестеге қосу', 'Добавить в расписание')}</button>
    </details>
  );
}

function SemesterForm({ g, onSave }: { g: Group; onSave: (v: string) => Promise<boolean> }) {
  const { tt } = useApp();
  const [v, setV] = useState(g.semester_start ?? '');
  return (
    <form className="card form" id="groupSemester" onSubmit={e => { e.preventDefault(); void onSave(v); }}>
      <div className="field"><label htmlFor="gsStart">{tt('Семестр басталған күн (алым аптасы)', 'Начало семестра (неделя-числитель)')}</label>
        <input className="input" id="gsStart" type="date" value={v} onChange={e => setV(e.target.value)} /></div>
      <button className="btn ghost" type="submit"><Icon n="check" s={18} /> {tt('Сақтау', 'Сохранить')}</button>
    </form>
  );
}

function BroadcastForm({ today, onSave }: { today: string; onSave: (b: { body: string; due_date: string; link_url: string; poll?: PollIn }) => Promise<boolean> }) {
  const { tt } = useApp();
  const [body, setBody] = useState('');
  const [due, setDue] = useState('');
  const [link, setLink] = useState('');
  const [busy, setBusy] = useState(false);
  const [withPoll, setWithPoll] = useState(false);
  const [question, setQuestion] = useState('');
  const [options, setOptions] = useState(['', '']);
  const [closes, setCloses] = useState('');
  const [err, setErr] = useState('');
  const closesOn = closes || addYmd(today, 3);
  const reset = () => { setBody(''); setDue(''); setLink(''); setWithPoll(false); setQuestion(''); setOptions(['', '']); setCloses(''); };
  return (
    <form className="card form" id="groupBroadcast" onSubmit={async e => {
      e.preventDefault();
      if (busy || (!body.trim() && !withPoll)) return;
      let poll: PollIn | undefined;
      if (withPoll) {
        const p = pollInput(question, options, closesOn, today);
        if (typeof p === 'string') {
          setErr(p === 'question' ? tt('Сауалнама сұрағын жазыңыз (200 таңбаға дейін).', 'Напишите вопрос опроса (до 200 символов).')
            : p === 'options' ? tt('2–6 әртүрлі нұсқа керек (әрқайсысы 80 таңбаға дейін).', 'Нужно 2–6 разных вариантов (каждый до 80 символов).')
              : tt('Жабылу күні — бүгіннен 60 күнге дейін.', 'Дата закрытия — от сегодня до 60 дней.'));
          return;
        }
        poll = p;
      }
      setBusy(true); setErr('');
      if (await onSave({ body: body.trim(), due_date: due, link_url: link.trim(), ...(poll ? { poll } : {}) })) reset();
      setBusy(false);
    }}>
      <div className="field"><label htmlFor="gbBody">{tt('Хабарлама', 'Объявление')} {withPoll ? <span className="cal-opt">{tt('бос болса — сауалнама сұрағы', 'если пусто — вопрос опроса')}</span> : null}</label>
        <textarea className="input" id="gbBody" rows={3} maxLength={1000} value={body} onChange={e => setBody(e.target.value)} /></div>
      <div className="cal-form-row">
        <div className="field"><label htmlFor="gbDue">{tt('Мерзімі', 'Срок')} <span className="cal-opt">{tt('күнтізбеге түседі', 'попадёт в календарь')}</span></label>
          <input className="input" id="gbDue" type="date" value={due} onChange={e => setDue(e.target.value)} /></div>
        <div className="field"><label htmlFor="gbLink">{tt('Сілтеме', 'Ссылка')} <span className="cal-opt">{tt('міндетті емес', 'необязательно')}</span></label>
          <input className="input" id="gbLink" type="url" inputMode="url" maxLength={500} placeholder="https://" value={link} onChange={e => setLink(e.target.value)} /></div>
      </div>
      <label className="check"><input type="checkbox" id="gbPollOn" checked={withPoll} onChange={e => { setWithPoll(e.target.checked); setErr(''); }} /> {tt('Сауалнама қосу', 'Добавить опрос')}</label>
      {withPoll ? (
        <fieldset className="group-poll-form" id="groupPollForm">
          <legend>{tt('Сауалнама: бір таңдау', 'Опрос: один выбор')}</legend>
          <div className="field"><label htmlFor="gpQ">{tt('Сұрақ', 'Вопрос')}</label>
            <input className="input" id="gpQ" maxLength={200} autoComplete="off" value={question} onChange={e => { setQuestion(e.target.value); setErr(''); }} /></div>
          {options.map((o, i) => (
            <div className="field group-poll-opt" key={i}><label htmlFor={`gpO${i}`}>{tt(`${i + 1}-нұсқа`, `Вариант ${i + 1}`)}</label>
              <span className="group-poll-opt-row">
                <input className="input" id={`gpO${i}`} maxLength={80} autoComplete="off" value={o} onChange={e => { setOptions(options.map((x, j) => (j === i ? e.target.value : x))); setErr(''); }} />
                {options.length > 2 ? <button className="icon-btn" type="button" aria-label={tt(`${i + 1}-нұсқаны алып тастау`, `Убрать вариант ${i + 1}`)} onClick={() => setOptions(options.filter((_, j) => j !== i))}><Icon n="x" s={18} /></button> : null}
              </span></div>
          ))}
          {options.length < 6 ? <button className="btn ghost" type="button" id="gpAdd" onClick={() => setOptions([...options, ''])}><Icon n="plus" s={18} /> {tt('Нұсқа қосу', 'Добавить вариант')}</button> : null}
          <div className="field"><label htmlFor="gpCloses">{tt('Жабылатын күні', 'Дата закрытия')} <span className="cal-opt">{tt('сол күннің соңында', 'в конце этого дня')}</span></label>
            <input className="input" id="gpCloses" type="date" min={today} max={addYmd(today, 60)} value={closesOn} onChange={e => { setCloses(e.target.value); setErr(''); }} /></div>
          <p className="tiny muted">{tt('Әр қатысушы бір рет дауыс береді. Нәтиже дауыс бергеннен кейін көрінеді; кім не таңдағаны ешкімге көрсетілмейді.', 'Каждый участник голосует один раз. Результаты видны после голосования; кто что выбрал, не показывается никому.')}</p>
        </fieldset>
      ) : null}
      <ErrorLine err={err} />
      <p className="tiny muted">{tt('Тәулігіне ең көбі 10 хабарлама. Қатысушылар жауап жаза алмайды — талқылау Telegram чатында.', 'Не больше 10 объявлений в сутки. Участники не отвечают здесь — обсуждение в чате Telegram.')}</p>
      <button className="btn" type="submit" disabled={busy || (!body.trim() && !withPoll)}><Icon n="megaphone" s={18} /> {tt('Топқа жіберу', 'Отправить группе')}</button>
    </form>
  );
}

/** 'YYYY-MM-DD' + n days */
function addYmd(ymd: string, n: number): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(ymd)) return '';
  const [y, m, d] = ymd.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10);
}

/** a poll under an announcement: choose and vote once, then the totals (never who chose what) */
function PollBox({ b, gid, onVoted }: { b: Broadcast; gid: number; onVoted: () => void }) {
  const { tt, lang, toast } = useApp();
  const p = b.poll!;
  const [pick, setPick] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const name = `poll-${b.id}`;
  const closes = new Date(p.closes_at).toLocaleString(lang === 'kk' ? 'kk-KZ' : lang, { timeZone: 'Asia/Almaty', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' });
  const results = p.total != null;
  const vote = async () => {
    if (pick == null || busy) return;
    setBusy(true);
    try {
      await api(`/api/groups/${gid}/broadcasts/${b.id}/vote`, { method: 'POST', body: { option: pick }, lang });
      toast(tt('Дауысыңыз қабылданды', 'Ваш голос принят'));
      onVoted();
    } catch (e) { toast(errText(e)); } finally { setBusy(false); }
  };
  return (
    <fieldset className="group-poll" id={`poll${b.id}`}>
      <legend className="row-title">{p.question}</legend>
      {results ? (
        <ul className="group-poll-results">{p.options.map(o => (
          <li key={o.idx}>
            <span>{o.label}{p.my_vote === o.idx ? <b> · {tt('сіздің таңдауыңыз', 'ваш выбор')}</b> : null}</span>
            <progress value={o.votes ?? 0} max={Math.max(1, p.total ?? 0)} aria-label={o.label} />
            <span className="tiny">{pollShare(o.votes, p.total)}% ({o.votes ?? 0})</span>
          </li>
        ))}</ul>
      ) : p.closed ? null : (
        <>
          {p.options.map(o => (
            <label className="check" key={o.idx}><input type="radio" name={name} value={o.idx} checked={pick === o.idx} onChange={() => setPick(o.idx)} /> {o.label}</label>
          ))}
          <button className="btn ghost" type="button" disabled={busy || pick == null || p.my_vote != null} onClick={() => void vote()}>{tt('Дауыс беру', 'Проголосовать')}</button>
        </>
      )}
      <span className="row-sub">{p.closed ? tt('Сауалнама жабылды', 'Опрос закрыт') : tt(`Жабылады: ${closes}`, `Закроется: ${closes}`)}{results ? ' · ' + tt(`${p.total} дауыс`, `голосов: ${p.total}`) : ''}</span>
    </fieldset>
  );
}

/** «Растау сұраулары»: a verified starosta confirms members' student status (method starosta, 60 per semester) */
function VerifyRequests({ gid }: { gid: number }) {
  const { tt, lang, toast, go, openSheet, closeSheet } = useApp();
  const q = useLoad<VerifyQueue>(`/api/groups/${gid}/verifications`);
  if (q.code === 'not_found') return null;
  const decide = async (id: number, approve: boolean, reason = '') => {
    try {
      await api(`/api/console/verifications/${id}`, { method: 'POST', body: { approve, reason }, lang });
      toast(approve ? tt('Растадыңыз', 'Подтверждено') : tt('Бас тартылды', 'Отклонено'));
      closeSheet();
      q.reload();
      return true;
    } catch (e) { toast(errText(e)); return false; }
  };
  const d = q.data;
  return (
    <section className="section" id="groupVerify">
      <SectionHead title={tt('Растау сұраулары', 'Запросы на подтверждение')} />
      {q.err && !d ? <ErrorLine err={q.err} /> : !d ? <Loading /> : !d.can_verify ? (
        <div className="card">
          <span className="row-sub">{tt('Топ мүшелерінің студент мәртебесін растау үшін алдымен өзіңіз осы университеттің расталған студенті болуыңыз керек.', 'Чтобы подтверждать статус студентов группы, сначала подтвердите свой статус студента этого университета.')}</span>
          <button className="btn ghost" type="button" onClick={() => go('profile')}><Icon n="shield" s={18} /> {tt('Мәртебемді растау', 'Подтвердить свой статус')}</button>
        </div>
      ) : (
        <>
          <p className="tiny muted" id="groupVerifyQuota">{tt(`Осы семестрде растағаныңыз: ${d.used} / ${d.limit}. Тек өз тобыңыздағы студентті растаңыз — әр шешім журналға жазылады, әкімші оны кері қайтара алады.`, `Подтверждено в этом семестре: ${d.used} / ${d.limit}. Подтверждайте только студентов своей группы — каждое решение записывается в журнал, администратор может его отозвать.`)}</p>
          {d.requests.length ? (
            <ul className="group">{d.requests.map(r => (
              <li key={r.id} className="row"><span className="row-main"><span className="row-title">{r.name || tt('Студент', 'Студент')}</span>
                <span className="row-sub">{[r.note, new Date(r.created_at).toLocaleDateString(lang === 'kk' ? 'kk-KZ' : lang)].filter(Boolean).join(' · ')}</span></span>
                <button className="btn" type="button" disabled={d.used >= d.limit} onClick={() => openSheet(<ConfirmSheet
                  msg={tt(`Растайсыз ба: ${r.name || tt('бұл студент', 'этот студент')} сіздің тобыңызда оқиды?`, `Подтверждаете: ${r.name || tt('бұл студент', 'этот студент')} учится в вашей группе?`)}
                  yesLabel={tt('Растау', 'Подтвердить')} yes={() => void decide(r.id, true)} />)}>{tt('Растау', 'Подтвердить')}</button>
                <button className="btn ghost" type="button" onClick={() => openSheet(<RejectSheet onReject={reason => decide(r.id, false, reason)} />)}>{tt('Бас тарту', 'Отклонить')}</button>
              </li>
            ))}</ul>
          ) : <p className="tiny muted">{tt('Қазір растау сұрауы жоқ. Студент профилінде «Деканат арқылы растау» өтінішін жібергенде осында көрінеді.', 'Сейчас запросов нет. Когда студент отправит в профиле заявку «Подтверждение через деканат», она появится здесь.')}</p>}
        </>
      )}
    </section>
  );
}

function RejectSheet({ onReject }: { onReject: (reason: string) => Promise<boolean> }) {
  const { tt } = useApp();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <form className="form" id="groupVerifyReject" onSubmit={async e => {
      e.preventDefault();
      if (!reason.trim() || busy) return;
      setBusy(true);
      await onReject(reason.trim());
      setBusy(false);
    }}>
      <h2>{tt('Бас тарту себебі', 'Причина отказа')}</h2>
      <div className="field"><label htmlFor="gvReason">{tt('Студентке көрсетіледі', 'Будет показана студенту')}</label>
        <textarea className="input" id="gvReason" rows={3} maxLength={300} value={reason} onChange={e => setReason(e.target.value)} /></div>
      <button className="btn" type="submit" disabled={busy || !reason.trim()}>{tt('Бас тарту', 'Отклонить')}</button>
    </form>
  );
}

function RepeatSheet({ e, dayName, onSave }: { e: GroupEntry; dayName: (wd: number) => string; onSave: (days: number[]) => Promise<boolean> }) {
  const { tt, closeSheet } = useApp();
  const [days, setDays] = useState<number[]>([]);
  return (
    <form className="form" onSubmit={ev => { ev.preventDefault(); if (days.length) void onSave(days); }}>
      <h2>{tt(`«${e.subject}» басқа күндерге`, `«${e.subject}» на другие дни`)}</h2>
      <fieldset className="field"><legend>{tt('Қай күндері қайталанады', 'В какие дни повторить')}</legend>
        {DAYS.filter(d => d !== e.wd).map(d => (
          <label key={d} className="check"><input type="checkbox" checked={days.includes(d)} onChange={x => setDays(x.target.checked ? [...days, d] : days.filter(y => y !== d))} /> {dayName(d)}</label>
        ))}
      </fieldset>
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!days.length}>{tt('Көшіру', 'Скопировать')}</button>
      </div>
    </form>
  );
}

/** the next dates the class happens on (parity applied), for the one-day change */
function nextDates(e: GroupEntry, start: string | null, n = 6): string[] {
  const out: string[] = [];
  const d = new Date();
  for (let i = 0; i < 120 && out.length < n; i++, d.setDate(d.getDate() + 1)) {
    const y = ymdOf(d);
    if (occurs(e, y, start)) out.push(y);
  }
  return out;
}

function OverrideSheet({ g, e, overrides, onSave, onRevert }: {
  g: Group; e: GroupEntry; overrides: GroupDetail['overrides'];
  onSave: (date: string, body: unknown) => Promise<boolean>; onRevert: (date: string) => Promise<boolean>;
}) {
  const { tt, closeSheet } = useApp();
  const dates = nextDates(e, g.semester_start);
  const [date, setDate] = useState(dates[0] ?? '');
  const cur = overrides.find(o => o.entry_id === e.id && o.date === date);
  const [cancelled, setCancelled] = useState(false);
  const [room, setRoom] = useState('');
  const [t, setT] = useState('');
  const [end, setEnd] = useState('');
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const fmt = (y: string) => y.split('-').reverse().slice(0, 2).join('.');
  if (!dates.length) return <p className="form">{tt('Жақын күндері бұл сабақ жоқ.', 'В ближайшие дни этой пары нет.')}</p>;
  return (
    <form className="form" id="overrideSheet" onSubmit={ev => {
      ev.preventDefault();
      const body: Record<string, unknown> = { cancelled, note: note.trim() };
      if (!cancelled) {
        if (room.trim()) body.room = room.trim();
        if (t || end) { if (!t || !end || end <= t) { setErr(tt('Уақытты толық көрсетіңіз.', 'Укажите время полностью.')); return; } body.t = t; body.end = end; }
        if (!body.room && !body.t) { setErr(tt('Жаңа аудиторияны не уақытты жазыңыз, не «Болмайды» деп белгілеңіз.', 'Укажите новую аудиторию или время, или отметьте «Отменена».')); return; }
      }
      void onSave(date, body);
    }}>
      <h2>{tt(`«${e.subject}»: бір күнге өзгеріс`, `«${e.subject}»: изменение на один день`)}</h2>
      <div className="field"><label htmlFor="ovDate">{tt('Күні', 'Дата')}</label>
        <select className="input" id="ovDate" value={date} onChange={x => setDate(x.target.value)}>{dates.map(y => <option key={y} value={y}>{fmt(y)} {e.t}</option>)}</select></div>
      {cur ? <p className="tiny">{cur.cancelled ? tt('Бұл күні сабақ болмайды деп белгіленген.', 'В этот день пара отмечена как отменённая.') : tt(`Бұл күнге өзгеріс бар: ${cur.room ?? e.room} ${cur.t ?? e.t}`, `На этот день уже есть изменение: ${cur.room ?? e.room} ${cur.t ?? e.t}`)}
        {' '}<button className="link-btn" type="button" onClick={() => void onRevert(date)}>{tt('Әдеттегідей қалдыру', 'Вернуть как обычно')}</button></p> : null}
      <label className="check"><input type="checkbox" id="ovCancel" checked={cancelled} onChange={x => setCancelled(x.target.checked)} /> {tt('Сабақ болмайды', 'Пара отменена')}</label>
      {!cancelled ? (
        <>
          <div className="field"><label htmlFor="ovRoom">{tt(`Жаңа аудитория (қазір ${e.room || '—'})`, `Новая аудитория (сейчас ${e.room || '—'})`)}</label>
            <input className="input" id="ovRoom" maxLength={40} autoComplete="off" value={room} onChange={x => { setRoom(x.target.value); setErr(''); }} /></div>
          <div className="cal-form-row cal-time-row">
            <div className="field"><label htmlFor="ovStart">{tt('Басталуы', 'Начало')}</label><input className="input" id="ovStart" type="time" value={t} onChange={x => setT(x.target.value)} /></div>
            <div className="field"><label htmlFor="ovEnd">{tt('Аяқталуы', 'Окончание')}</label><input className="input" id="ovEnd" type="time" value={end} onChange={x => setEnd(x.target.value)} /></div>
          </div>
        </>
      ) : null}
      <div className="field"><label htmlFor="ovNote">{tt('Түсініктеме', 'Комментарий')} <span className="cal-opt">{tt('міндетті емес', 'необязательно')}</span></label>
        <input className="input" id="ovNote" maxLength={200} value={note} onChange={x => setNote(x.target.value)} /></div>
      {err ? <p className="field-err" role="alert">{err}</p> : null}
      <p className="tiny muted">{tt('Топтың әр қатысушысына бір хабарлама барады.', 'Каждый участник группы получит одно уведомление.')}</p>
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" id="ovSave">{tt('Сақтау және хабарлау', 'Сохранить и уведомить')}</button>
      </div>
    </form>
  );
}
