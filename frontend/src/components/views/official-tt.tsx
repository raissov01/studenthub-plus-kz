'use client';
/* The official KATU timetable (FEATURE_KATU_TIMETABLE; backend/internal/katutt, docs/KATU_TIMETABLE.md) on «Сабақ кестесі»:
   the followed group's week read-only, «Ресми кесте · жаңартылды DD.MM» with the university's file as the source, the
   change-alert switch (off until the student turns it on) and the picker institute -> course -> group. The group comes
   from the Platonus study group when it matches a code; the classes also reach «Бүгін», the calendar and the bot through
   GET /api/groups/mine (lib/groupstore.ts), so nothing here is needed for them. */
import { useMemo, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { ConsentSheet, SignInSheet } from '@/components/views/account';
import { ErrorLine, errText, hasAccount, useFeature, useLoad } from '@/components/views/common';
import { kindLabel } from '@/components/views/group';
import { api, useAccount } from '@/lib/account';
import { SEIFULLIN } from '@/lib/universities';
import { catalogMatches, catalogTree, ddmm, entryTitle, officialName, officialWeek, pickedSubgroup, subgroupLabel, type CatalogGroup, type Official, type SubgroupInfo } from '@/lib/groups';
import { reloadGroups, useGroupsFailed, useGroupsSavedAt, useMyGroups } from '@/lib/groupstore';
import type { Lang } from '@/lib/types';

type TT = (kk: string, ru: string) => string;
const langLabel = (l: string, tt: TT) => (l === 'kk' ? tt('қазақ тобы', 'казахская группа') : l === 'ru' ? tt('орыс тобы', 'русская группа') : l === 'en' ? tt('ағылшын тобы', 'английская группа') : l);

/** «Ресми кесте · жаңартылды 20.11» */
export function officialStamp(o: Pick<Official, 'updated_at'>, tt: TT) {
  return tt('Ресми кесте', 'Официальное расписание') + (o.updated_at ? ' · ' + tt('жаңартылды', 'обновлено') + ' ' + ddmm(o.updated_at) : '');
}

/** the source link: the university's own file */
export function OfficialSource({ o }: { o: Pick<Official, 'source_url'> }) {
  const { tt } = useApp();
  return <a className="link-btn" href={o.source_url} target="_blank" rel="noopener noreferrer">{tt('Дереккөз: kazatu.edu.kz', 'Источник: kazatu.edu.kz')}</a>;
}

async function setFollow(body: { mode: 'auto' | 'group' | 'hidden'; group_id?: number; notify?: boolean }, lang: Lang) {
  await api('/api/katu-timetable/follow', { method: 'PUT', body, lang });
  await reloadGroups();
}

/** «Сіз қай кіші топтасыз?»: the student's subgroup for the whole group (А / Б / білмеймін) and, folded away, one subject
    at a time (a subject whose markers differ from the rest). The server filters «Бүгін», the calendar and the week. */
function SubgroupChooser({ o, info }: { o: Official; info: SubgroupInfo }) {
  const { tt, lang, toast } = useApp();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [open, setOpen] = useState(() => Object.keys(info.choice.subjects).length > 0); // the initial state only: clearing the last override must not fold it
  const set = async (subject: string, subgroup: string) => {
    if (busy) return;
    setBusy(true); setErr('');
    try {
      await api('/api/katu-timetable/subgroup', { method: 'PUT', body: { group_id: o.group_id, subject, subgroup }, lang });
      await reloadGroups();
      toast(subgroup ? tt(`Кіші топ: ${subgroupLabel(subgroup)}`, `Подгруппа: ${subgroupLabel(subgroup)}`) : tt('Екі топтың сабағы да көрінеді', 'Показываем занятия обеих подгрупп'));
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  const all = info.choice.all;
  return (
    <div className="card form" id="subgroupChooser" role="group" aria-labelledby="subgroupQ">
      <span className="row-title" id="subgroupQ">{tt('Сіз қай кіші топтасыз?', 'В какой вы подгруппе?')}</span>
      <span className="row-sub">{tt('Зертханалық сабақтар А және Б топқа бөлінген: таңдағаныңыздың сабағы ғана көрінеді.', 'Лабораторные занятия делятся на подгруппы А и Б: останутся только занятия вашей.')}</span>
      <div className="chips wrap">
        {info.options.map(sub => (
          <button key={sub} type="button" className="chip" id={`subgroup-${sub}`} aria-pressed={all === sub} disabled={busy} onClick={() => void set('', sub)}>{subgroupLabel(sub)}</button>
        ))}
        <button type="button" className="chip" id="subgroup-none" aria-pressed={!all} disabled={busy} onClick={() => void set('', '')}>{tt('Білмеймін', 'Не знаю')}</button>
      </div>
      {!all ? <p className="note" id="subgroupHint">{tt(`Таңдалмаған: екі топтың сабағы да көрінеді, «${info.options.map(subgroupLabel).join('/')}» белгісімен. Топты таңдасаңыз, артық сабақтар жасырылады.`, `Не выбрано: показываем занятия обеих подгрупп с пометкой «${info.options.map(subgroupLabel).join('/')}». Выберите подгруппу — лишнее скроется.`)}</p> : null}
      <details id="subgroupSubjects" open={open} onToggle={e => setOpen(e.currentTarget.open)}>
        <summary className="small">{tt('Пәндер бойынша таңдау', 'Выбор по предметам')}</summary>
        <ul className="group">
          {info.subjects.map(sj => {
            const own = info.choice.subjects[sj.key] ?? '';
            const eff = pickedSubgroup(info, sj.key);
            return (
              <li key={sj.key} className="row" data-subject={sj.key}>
                <span className="row-main"><span className="row-title">{sj.name}</span>
                  <span className="row-sub">{own ? tt('Осы пән үшін бөлек таңдау', 'Отдельный выбор для предмета') : eff ? tt('Жалпы таңдау бойынша', 'По общему выбору') : tt('Таңдалмаған', 'Не выбрано')}</span></span>
                <span className="chips">
                  {sj.subs.map(sub => <button key={sub} type="button" className="chip" aria-pressed={own === sub} disabled={busy} aria-label={`${sj.name}: ${subgroupLabel(sub)}`} onClick={() => void set(sj.key, sub)}>{subgroupLabel(sub)}</button>)}
                  <button type="button" className="chip" aria-pressed={!own} disabled={busy} aria-label={`${sj.name}: ${tt('жалпы таңдау', 'общий выбор')}`} onClick={() => void set(sj.key, '')}>{tt('Жалпы', 'Общий')}</button>
                </span>
              </li>
            );
          })}
        </ul>
      </details>
      <ErrorLine err={err} />
    </div>
  );
}

export function OfficialCard() {
  const on = useFeature('katu_timetable');
  const acc = useAccount();
  if (!on) return null;
  if (!hasAccount(acc)) return acc.loaded ? <OfficialGuest /> : null;
  return <OfficialCardIn />;
}

/** a guest (or an account that has not given consent yet): the way to the official timetable is to sign in and pick a group */
function OfficialGuest() {
  const { tt, openSheet } = useApp();
  const acc = useAccount();
  return (
    <section className="section" id="officialGuest" aria-labelledby="officialGuestH">
      <SectionHead title={<span id="officialGuestH">{tt('Ресми сабақ кестесі', 'Официальное расписание')}</span>} />
      <div className="card form">
        <span className="row-sub">{tt('Алдымен топты таңда: сонда университеттің ресми кестесі «Бүгін» мен күнтізбеде шығады. Топты таңдау үшін аккаунтқа кіру керек.', 'Сначала выбери группу: тогда официальное расписание университета появится в «Сегодня» и в календаре. Для выбора группы нужен вход в аккаунт.')}</span>
        <div className="btn-row">
          <button className="btn" type="button" id="officialGuestSignIn" onClick={() => openSheet(acc.user ? <ConsentSheet /> : <SignInSheet />)}><Icon n="send" s={18} /> {tt('Кіру', 'Войти')}</button>
        </div>
      </div>
    </section>
  );
}

/** «Қолжетімсіз»: the groups could not be loaded and there is no copy on the device, so the official block says so and
    offers a retry instead of vanishing; with a copy it is the note under the week (stale) */
function OfficialUnavailable({ onRetry }: { onRetry: () => void }) {
  const { tt } = useApp();
  return (
    <section className="section" id="officialTT" aria-labelledby="officialTTH">
      <SectionHead title={<span id="officialTTH">{tt('Ресми сабақ кестесі', 'Официальное расписание')}</span>} />
      <div className="card net-state" role="alert" id="officialUnavailable">
        <b>{tt('Ресми кесте қазір қолжетімсіз', 'Официальное расписание сейчас недоступно')}</b>
        <p className="small">{tt('Кестені жүктей алмадық. Бұл кестенің жоғалғанын білдірмейді: қайта жүктеп көріңіз.', 'Не удалось загрузить расписание. Это не значит, что оно пропало: попробуйте загрузить снова.')}</p>
        <button className="btn" type="button" id="officialRetry" onClick={onRetry}>{tt('Қайта жүктеу', 'Загрузить снова')}</button>
      </div>
    </section>
  );
}

/** «Құрылғыдағы көшірме: DD.MM HH:MM»: shown while the refresh fails, so a stale week is not taken for the current one */
function CopyNote({ at }: { at: number | null }) {
  const { tt } = useApp();
  const d = at ? new Date(at) : null;
  const when = d ? `${String(d.getDate()).padStart(2, '0')}.${String(d.getMonth() + 1).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}` : '';
  return (
    <p className="note" id="officialCopy" role="status">
      {tt('Жаңартылмады: құрылғыдағы көшірме көрсетіліп тұр', 'Не обновилось: показана копия на устройстве') + (when ? ' · ' + when : '')}
    </p>
  );
}

function OfficialCardIn() {
  const { tt, wd, lang, toast } = useApp();
  const acc = useAccount();
  const mine = useMyGroups();
  const failed = useGroupsFailed();
  const savedAt = useGroupsSavedAt();
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const o = mine?.official ?? null;
  // the switch moves at once; it goes back if the server refuses (then the reloaded state wins again)
  const [notifyOn, setNotifyOn] = useState<boolean | null>(null);
  const week = officialWeek(mine);
  const dayName = (d: number) => wd[(d + 1) % 7];
  const run = async (body: Parameters<typeof setFollow>[0], done: string): Promise<boolean> => {
    if (busy) return false;
    setBusy(true); setErr('');
    try { await setFollow(body, lang); toast(done); setPicking(false); return true; } catch (e) { setErr(errText(e)); return false; } finally { setBusy(false); }
  };
  if (!mine) return failed && acc.user?.university === SEIFULLIN ? <OfficialUnavailable onRetry={() => void reloadGroups()} /> : null;
  // the picker only for KATU students (or a Platonus group that matched): other universities see nothing
  if (!o && !mine.official_match && acc.user?.university !== SEIFULLIN) return null;
  if (!o || picking) {
    return (
      <section className="section" id="officialTT" aria-labelledby="officialTTH">
        <SectionHead title={<span id="officialTTH">{tt('Ресми сабақ кестесі', 'Официальное расписание')}</span>} />
        <OfficialPicker match={mine.official_match ?? ''} busy={busy}
          onPick={g => void run({ mode: 'group', group_id: g.group_id }, tt(`${g.code} кестесі қосылды`, `Расписание ${g.code} подключено`))}
          onCancel={o ? () => setPicking(false) : undefined} />
        <ErrorLine err={err} />
      </section>
    );
  }
  const mode = o.auto ? 'auto' : 'group';
  return (
    <section className="section" id="officialTT" aria-labelledby="officialTTH">
      <SectionHead title={<span id="officialTTH">{tt('Ресми сабақ кестесі', 'Официальное расписание')}</span>} />
      {failed ? <CopyNote at={savedAt} /> : null}
      <div className="card official-card">
        <span className="row-title" id="officialCode">{officialName(o.code, l => langLabel(l, tt))}</span>
        <span className="row-sub">{[o.programme, o.course ? tt(`${o.course}-курс`, `${o.course} курс`) : '', o.institute].filter(Boolean).join(' · ')}</span>
        <span className="tiny muted" id="officialStamp">{officialStamp(o, tt)}{o.auto ? ' · ' + tt('Platonus тобыңыз бойынша', 'по вашей группе в Platonus') : ''}</span>
        <OfficialSource o={o} />
        {!o.active ? (
          <p className="note" id="officialInactive">{o.valid_to && o.valid_to < (mine.today || '') ? tt(`Бұл кесте ${ddmm(o.valid_to)} дейін болатын; университет жаңасын әлі жарияламады.`, `Это расписание действовало до ${ddmm(o.valid_to)}; университет ещё не опубликовал новое.`)
            : tt(`Бұл кесте ${ddmm(o.valid_from)} бастап басталады.`, `Это расписание начнётся с ${ddmm(o.valid_from)}.`)}</p>
        ) : null}
        {o.stale ? <p className="note">{tt('Университеттің соңғы файлында бұл топ табылмады — кесте бұрынғыдай қалды.', 'В последнем файле университета этой группы нет — расписание осталось прежним.')}</p> : null}
        <label className="row toggle-row">
          <span className="row-main"><span className="row-title">{tt('Кесте өзгерсе, хабарла', 'Сообщать об изменениях расписания')}</span>
            <span className="row-sub">{tt('Университет файлды жаңартқанда, тек осы топтың өзгерісі туралы', 'Когда университет обновит файл — только об изменениях этой группы')}</span></span>
          <input type="checkbox" id="officialNotify" checked={notifyOn ?? o.notify} disabled={busy}
            onChange={e => {
              const v = e.target.checked;
              setNotifyOn(v);
              void run({ mode, group_id: o.auto ? undefined : o.group_id, notify: v },
                v ? tt('Өзгеріс туралы хабарлаймыз', 'Сообщим об изменениях') : tt('Хабарлама өшірілді', 'Уведомления выключены'))
                .then(ok => { if (!ok) setNotifyOn(null); });
            }} />
        </label>
        <div className="btn-row">
          <button className="btn ghost" type="button" id="officialChange" onClick={() => setPicking(true)}><Icon n="users" s={18} /> {tt('Басқа топ', 'Другая группа')}</button>
          <button className="btn ghost" type="button" id="officialHide" disabled={busy} onClick={() => void run({ mode: 'hidden' }, tt('Ресми кесте жасырылды', 'Официальное расписание скрыто'))}>{tt('Көрсетпеу', 'Не показывать')}</button>
        </div>
        <ErrorLine err={err} />
      </div>
      {o.subgroup ? <SubgroupChooser o={o} info={o.subgroup} /> : null}
      {week.length ? (
        <div id="officialWeek">
          {[0, 1, 2, 3, 4, 5, 6].filter(d => week.some(e => e.wd === d)).map(d => (
            <section key={d} className="section" aria-label={dayName(d)}>
              <SectionHead title={dayName(d)} />
              <ul className="group">
                {week.filter(e => e.wd === d).map(e => (
                  <li key={e.id} className="row tt-row">
                    <span className="up-when"><b className="num">{e.t}</b><span className="num">{e.end}</span></span>
                    <span className="row-main"><span className="row-title">{entryTitle(e)}</span>
                      <span className="row-sub">{[kindLabel(e.kind, tt), e.room ? tt('аудитория', 'аудитория') + ' ' + e.room : '', e.teacher].filter(Boolean).join(', ')}</span></span>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      ) : null}
    </section>
  );
}

/** institute -> course -> group; a Platonus code with several official groups (subgroups) offers just those first */
function OfficialPicker({ match, busy, onPick, onCancel }: { match: string; busy: boolean; onPick: (g: CatalogGroup) => void; onCancel?: () => void }) {
  const { tt } = useApp();
  const { data, err } = useLoad<{ groups: CatalogGroup[] }>('/api/katu-timetable/catalog');
  const list = useMemo(() => data?.groups ?? [], [data]);
  const tree = useMemo(() => catalogTree(list), [list]);
  const [inst, setInst] = useState('');
  const [course, setCourse] = useState('');
  const [gid, setGid] = useState('');
  const matches = catalogMatches(list, match);
  const cur = tree.find(t => t.institute === inst);
  const groups = cur?.courses.find(c => String(c.course ?? '') === course)?.groups ?? [];
  const chosen = list.find(g => String(g.group_id) === gid);
  if (err) return <ErrorLine err={err} />;
  if (!data) return <p className="small muted">{tt('Жүктелуде…', 'Загрузка…')}</p>;
  if (!list.length) return <p className="small muted" id="officialNone">{tt('Ресми кестелер әлі жүктелмеген.', 'Официальные расписания ещё не загружены.')}</p>;
  return (
    <div className="card form" id="officialPicker">
      <span className="row-sub">{tt('Тобыңызды таңдаңыз — университеттің ресми кестесі «Бүгін» мен күнтізбеде көрінеді.', 'Выберите свою группу — официальное расписание университета появится в «Сегодня» и в календаре.')}</span>
      {matches.length ? (
        <div className="btn-row" id="officialMatches">
          {matches.map(g => <button key={g.group_id} type="button" className="btn ghost" disabled={busy} onClick={() => onPick(g)}>{officialName(g.code, l => langLabel(l, tt))}</button>)}
        </div>
      ) : null}
      <div className="field"><label htmlFor="offInst">{tt('Институт', 'Институт')}</label>
        <select className="input" id="offInst" value={inst} onChange={e => { setInst(e.target.value); setCourse(''); setGid(''); }}>
          <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
          {tree.map(t => <option key={t.institute} value={t.institute}>{t.institute}</option>)}
        </select></div>
      <div className="field"><label htmlFor="offCourse">{tt('Курс', 'Курс')}</label>
        <select className="input" id="offCourse" value={course} disabled={!cur} onChange={e => { setCourse(e.target.value); setGid(''); }}>
          <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
          {(cur?.courses ?? []).map(c => <option key={String(c.course)} value={String(c.course ?? '')}>{c.course ? tt(`${c.course}-курс`, `${c.course} курс`) : tt('Курсы белгісіз', 'Курс не указан')}</option>)}
        </select></div>
      <div className="field"><label htmlFor="offGroup">{tt('Топ', 'Группа')}</label>
        <select className="input" id="offGroup" value={gid} disabled={!groups.length} onChange={e => setGid(e.target.value)}>
          <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
          {groups.map(g => <option key={g.group_id} value={String(g.group_id)}>{[officialName(g.code, l => langLabel(l, tt)), g.programme].filter(Boolean).join(' — ')}</option>)}
        </select></div>
      <div className="btn-row">
        <button className="btn" type="button" id="officialSave" disabled={!chosen || busy} onClick={() => { if (chosen) onPick(chosen); }}><Icon n="check" s={18} /> {tt('Таңдау', 'Выбрать')}</button>
        {onCancel ? <button className="btn ghost" type="button" onClick={onCancel}>{tt('Болдырмау', 'Отмена')}</button> : null}
      </div>
    </div>
  );
}
