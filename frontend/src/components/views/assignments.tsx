'use client';
/* Spec 02 «Тапсырмалар»: the assignment pieces the calendar's «Тапсырмалар» list, the subject page and the home card
   share — the status pill (one tap moves it on: Істеу керек → Істеп жатырмын → Тапсырылды → Бағаланды), the
   assignment row and the add/edit sheet (title, subject picked from the student's subjects or created inline, due date
   and time, status, grade when graded, note, link, reminders). Logic: lib/assignments.ts; data: AppState.deadlines. */
import { useState, type CSSProperties } from 'react';
import { useApp } from '@/components/app';
import { ConfirmSheet, Icon } from '@/components/ui';
import { track } from '@/features/analytics/track';
import { useAccount } from '@/lib/account';
import {
  applyStatus, isClosedStatus, isOverdue, nextStatus, nowMs, parseGrade, STATUS_LABEL, TASK_STATUSES, type TaskStatus,
} from '@/lib/assignments';
import { almatyYmd, cleanLink, isHm, isPriority, isYmd, PRIORITIES, type OwnDeadline, type Priority, type Ymd } from '@/lib/calendar';
import { PRIO_LABEL } from '@/lib/caltasks';
import { useConfig } from '@/lib/config';
import { saveSubject, useStudy } from '@/lib/studydb';
import { subjectsFrom, type Subject } from '@/lib/subjects';

const todayYmd = () => almatyYmd(Date.now());
/** planning events of the student's own assignments (no title, no subject: only that it happened) */
const trackClient = (name: 'task_done' | 'deadline_saved') => track(name, { source: 'own' });

/** the student's subjects (timetable first, own ones last), as on «Пәндер» */
export function useSubjectList(): Subject[] {
  const { S } = useApp();
  const study = useStudy();
  return subjectsFrom(S.timetable, study.subjects);
}

/** a subject's name by id ('' when none or no longer in the list) */
export function useSubjectName(): (id: string) => string {
  const list = useSubjectList();
  const m = new Map(list.map(s => [s.id, s.name]));
  return id => (id ? m.get(id) ?? '' : '');
}

/** the status pill: one tap moves the assignment on; done gives the undo toast, graded offers to enter the grade */
export function StatusPill({ d }: { d: OwnDeadline }) {
  const { tt, update, toast, openSheet } = useApp();
  const next = nextStatus(d.status);
  const label = tt(STATUS_LABEL[d.status].kk, STATUS_LABEL[d.status].ru);
  const nextLabel = tt(STATUS_LABEL[next].kk, STATUS_LABEL[next].ru);
  return (
    <button type="button" className={`st-pill st-${d.status}`} data-status={d.status}
      aria-label={tt(`Күйі: ${label}. Басып, «${nextLabel}» деп ауыстыру`, `Статус: ${label}. Нажмите, чтобы сменить на «${nextLabel}»`)}
      onClick={() => {
        const prev = d.status;
        update(s => { const x = (s.deadlines ?? []).find(y => y.id === d.id); if (x) applyStatus(x, next, Date.now()); });
        if (next === 'submitted') {
          trackClient('task_done');
          toast(tt('Тапсырылды', 'Сдано'), { label: tt('Қайтару', 'Отменить'), run: () => update(s => { const x = (s.deadlines ?? []).find(y => y.id === d.id); if (x) applyStatus(x, prev, Date.now()); }) });
        } else if (next === 'graded') {
          toast(tt('Бағаланды', 'Оценено'), { label: tt('Баға қою', 'Ввести оценку'), run: () => openSheet(<AssignmentSheet edit={{ ...d, status: 'graded' }} />) });
        }
      }}>
      <span className="st-dot" aria-hidden="true" />{label}
    </button>
  );
}

/** one assignment: status pill, title, subject, due, overdue (in words, not only colour), grade */
export function AssignmentRow({ d, subjectName, showSubject = true }: { d: OwnDeadline; subjectName: string; showSubject?: boolean }) {
  const { tt, I, openSheet } = useApp();
  const late = isOverdue(d, nowMs());
  const when = d.date ? `${I.fDate(new Date(d.date + 'T00:00:00'))}${d.time ? ', ' + d.time : ''}` : tt('Мерзімі жоқ', 'Без срока');
  return (
    <li className={`task asg${late ? ' is-late' : ''}${isClosedStatus(d.status) ? ' is-done' : ''}${d.prio === 'high' ? ' prio-high' : d.prio === 'low' ? ' prio-low' : ''}`}
      data-id={d.id} style={{ '--k': 'var(--cal-own)' } as CSSProperties}>
      <StatusPill d={d} />
      <button type="button" className="task-main asg-main" onClick={() => openSheet(<AssignmentSheet edit={d} />)}
        aria-label={tt('Өзгерту: ', 'Изменить: ') + d.title}>
        <span className="task-title">{d.title}</span>
        <span className="task-meta">
          {showSubject && subjectName ? <span className="asg-subj"><Icon n="book" s={12} /> {subjectName}</span> : null}
          <span className="num">{when}</span>
          {d.prio === 'high' || d.prio === 'low' ? <span className={`prio-tag prio-tag-${d.prio}`}>{d.prio === 'high' ? <Icon n="bolt" s={12} /> : null}{tt(PRIO_LABEL[d.prio].kk, PRIO_LABEL[d.prio].ru)}</span> : null}
          {late ? <span className="tag tag-warn asg-late">{tt('Мерзімі өтті', 'Просрочено')}</span> : null}
          {d.status === 'graded' && d.grade != null ? <span className="badge b-sky num asg-grade">{tt(`Баға: ${d.grade}`, `Оценка: ${d.grade}`)}</span> : null}
          {d.link ? <span className="asg-link"><Icon n="ext" s={12} /> {tt('Сілтеме', 'Ссылка')}</span> : null}
        </span>
      </button>
    </li>
  );
}

/** «Тапсырма қосу» / edit: an assignment with its subject, due moment, status, grade, note, link and reminders */
export function AssignmentSheet({ edit, date, subject }: { edit?: OwnDeadline; date?: Ymd; subject?: string }) {
  const { tt, update, toast, closeSheet, setUi, openSheet } = useApp();
  const subjects = useSubjectList();
  const acc = useAccount();
  const cfg = useConfig();
  const remindOn = !!acc.user && cfg.features.assignments === true;
  const [subj, setSubj] = useState(edit?.subject ?? subject ?? '');
  const [newSubj, setNewSubj] = useState<string | null>(null);
  const [status, setStatus] = useState<TaskStatus>(edit?.status ?? 'todo');
  const [err, setErr] = useState('');
  const dateRequired = !edit || !!edit.date;
  // a subject id the list no longer has (a timetable change): keep it selectable under its id
  const known = !subj || subjects.some(s => s.id === subj);
  return (
    <>
      <h2>{edit ? tt('Тапсырманы өзгерту', 'Изменить задание') : tt('Тапсырма қосу', 'Добавить задание')}</h2>
      <form className="form" id="deadlineForm" noValidate onSubmit={async e => {
        e.preventDefault();
        const f = e.currentTarget;
        const val = (id: string) => (f.querySelector<HTMLInputElement | HTMLTextAreaElement>('#' + id)?.value || '').trim();
        const title = val('dlTitle'), d = val('dlDate'), time = val('dlTime'), note = val('dlNote'), linkRaw = val('dlLink');
        const pr = f.querySelector<HTMLInputElement>('input[name="dlPrio"]:checked')?.value;
        const remind = f.querySelector<HTMLInputElement>('#dlRemind')?.checked ?? edit?.remind ?? true;
        if (!title) { setErr(tt('Атауын жазыңыз.', 'Укажите название.')); f.querySelector<HTMLInputElement>('#dlTitle')?.focus(); return; }
        if (d ? !isYmd(d) : dateRequired) { setErr(tt('Күнін таңдаңыз.', 'Выберите дату.')); f.querySelector<HTMLInputElement>('#dlDate')?.focus(); return; }
        const link = cleanLink(linkRaw);
        if (linkRaw && !link) { setErr(tt('Сілтеме https:// деп басталуы керек.', 'Ссылка должна начинаться с https://.')); f.querySelector<HTMLInputElement>('#dlLink')?.focus(); return; }
        const g = status === 'graded' ? parseGrade(val('dlGrade')) : null;
        if (g === 'invalid') { setErr(tt('Баға 0-ден 100-ге дейін болуы керек.', 'Оценка должна быть от 0 до 100.')); f.querySelector<HTMLInputElement>('#dlGrade')?.focus(); return; }
        let subjectId = subj;
        if (newSubj != null) {
          const n = newSubj.trim().slice(0, 120);
          if (!n) { setErr(tt('Пәннің атауын жазыңыз.', 'Укажите название предмета.')); f.querySelector<HTMLInputElement>('#dlNewSubj')?.focus(); return; }
          const dup = subjects.find(s => s.names.some(x => x.toLowerCase() === n.toLowerCase()));
          if (dup) subjectId = dup.id;
          else { subjectId = 'c' + Date.now().toString(36); void saveSubject({ id: subjectId, name: n, custom: true, exam: '' }); }
        }
        const now = nowMs();
        const rec: OwnDeadline = {
          id: edit?.id ?? 'dl' + now.toString(36), title: title.slice(0, 200), date: d, time: d && isHm(time) ? time : '', note: note.slice(0, 2000),
          created: edit?.created ?? now, prio: isPriority(pr) ? pr : 'mid', done: edit?.done ?? 0, end: '', place: edit?.place ?? '', color: 0,
          status: edit?.status ?? 'todo', subject: subjectId, grade: edit?.grade ?? null, link, remind,
        };
        applyStatus(rec, status, now);
        if (status === 'graded') rec.grade = g;
        update(s => {
          const list = (s.deadlines ?? []).filter(x => x.id !== rec.id);
          list.push(rec);
          s.deadlines = list;
        });
        if (!edit && d) trackClient('deadline_saved');
        if (isClosedStatus(status) && !(edit && isClosedStatus(edit.status))) trackClient('task_done');
        if (d) setUi({ calSel: d, calMonth: '' });
        toast(edit ? tt('Сақталды', 'Сохранено') : tt('Тапсырма қосылды', 'Задача добавлена'));
        closeSheet();
      }}>
        <div className="field"><label htmlFor="dlTitle">{tt('Атауы', 'Название')}</label>
          <input className="input" id="dlTitle" required maxLength={200} autoComplete="off" defaultValue={edit?.title ?? ''} onChange={() => setErr('')}
            placeholder={tt('Мысалы: СӨЖ 3, эссе', 'Например: СРО 3, эссе')} /></div>
        <div className="field"><label htmlFor="dlSubject">{tt('Пән', 'Предмет')}</label>
          {newSubj == null ? (
            <select className="input" id="dlSubject" value={subj} onChange={e => { if (e.target.value === '+') { setNewSubj(''); return; } setSubj(e.target.value); }}>
              <option value="">{tt('Пәнсіз', 'Без предмета')}</option>
              {subjects.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
              {known ? null : <option value={subj}>{tt('Тізімде жоқ пән', 'Предмет не из списка')}</option>}
              <option value="+">{tt('+ Жаңа пән', '+ Новый предмет')}</option>
            </select>
          ) : (
            <div className="task-add-row">
              <input className="input" id="dlNewSubj" maxLength={120} autoComplete="off" value={newSubj} autoFocus onChange={e => { setNewSubj(e.target.value); setErr(''); }}
                placeholder={tt('Жаңа пәннің атауы', 'Название нового предмета')} aria-label={tt('Жаңа пәннің атауы', 'Название нового предмета')} />
              <button className="btn ghost" type="button" onClick={() => setNewSubj(null)}>{tt('Болдырмау', 'Отмена')}</button>
            </div>
          )}
        </div>
        <div className="cal-form-row">
          <div className="field"><label htmlFor="dlDate">{dateRequired ? tt('Тапсыру күні', 'Срок сдачи') : tt('Күні (міндетті емес)', 'Дата (необязательно)')}</label>
            <input className="input" id="dlDate" type="date" required={dateRequired} defaultValue={edit ? edit.date : date ?? todayYmd()} onChange={() => setErr('')} /></div>
          <div className="field"><label htmlFor="dlTime">{tt('Уақыты (міндетті емес)', 'Время (необязательно)')}</label>
            <input className="input" id="dlTime" type="time" defaultValue={edit?.time ?? ''} /></div>
        </div>
        <fieldset className="prio-pick st-pick">
          <legend>{tt('Күйі', 'Статус')}</legend>
          <div className="prio-opts">
            {TASK_STATUSES.map(s => (
              <label key={s} className={`prio-opt st-opt-${s}`}>
                <input type="radio" name="dlStatus" value={s} checked={status === s} onChange={() => setStatus(s)} />
                <span>{tt(STATUS_LABEL[s].kk, STATUS_LABEL[s].ru)}</span>
              </label>
            ))}
          </div>
        </fieldset>
        {status === 'graded' ? (
          <div className="field"><label htmlFor="dlGrade">{tt('Баға (0–100, міндетті емес)', 'Оценка (0–100, необязательно)')}</label>
            <input className="input" id="dlGrade" inputMode="decimal" autoComplete="off" maxLength={5} defaultValue={edit?.grade != null ? String(edit.grade) : ''} onChange={() => setErr('')} /></div>
        ) : null}
        <PrioPick value={edit?.prio ?? 'mid'} />
        <div className="field"><label htmlFor="dlLink">{tt('Сілтеме (міндетті емес)', 'Ссылка (необязательно)')}</label>
          <input className="input" id="dlLink" type="url" inputMode="url" maxLength={500} autoComplete="off" defaultValue={edit?.link ?? ''} onChange={() => setErr('')}
            placeholder="https://" /></div>
        <div className="field"><label htmlFor="dlNote">{tt('Ескертпе (міндетті емес)', 'Заметка (необязательно)')}</label>
          <textarea className="input" id="dlNote" rows={3} maxLength={2000} defaultValue={edit?.note ?? ''} /></div>
        {remindOn ? (
          <label className="asg-remind">
            <input type="checkbox" id="dlRemind" defaultChecked={edit?.remind ?? true} />
            <span>{tt('Еске салу: алдыңғы күні кешке және 2 сағат бұрын', 'Напомнить: накануне вечером и за 2 часа')}
              <span className="tiny muted">{tt('Ол үшін тапсырма атауы мен мерзімі серверге жіберіледі. Тыныш сағаттар сақталады.', 'Для этого название и срок задания отправляются на сервер. Тихие часы соблюдаются.')}</span></span>
          </label>
        ) : null}
        {err ? <p className="field-err" role="alert">{err}</p> : null}
        <button className="btn" type="submit">{edit ? tt('Сақтау', 'Сохранить') : tt('Қосу', 'Добавить')}</button>
        {edit ? (
          <button className="btn danger" type="button" onClick={() => openSheet(<ConfirmSheet msg={tt(`«${edit.title}» тапсырмасын жою керек пе?`, `Удалить задание «${edit.title}»?`)} yes={() => {
            update(s => { s.deadlines = (s.deadlines ?? []).filter(x => x.id !== edit.id); });
            toast(tt('Тапсырма жойылды', 'Задание удалено'));
          }} />)}><Icon n="trash" s={18} /> {tt('Жою', 'Удалить')}</button>
        ) : null}
        <p className="tiny muted">{remindOn
          ? tt('Тапсырма осы құрылғыда сақталады.', 'Задание хранится на этом устройстве.')
          : tt('Тапсырма тек осы құрылғыда сақталады. Еске салу үшін аккаунтқа кіріңіз.', 'Задание хранится только на этом устройстве. Чтобы получать напоминания, войдите в аккаунт.')}</p>
      </form>
    </>
  );
}

function PrioPick({ value }: { value: Priority }) {
  const { tt } = useApp();
  return (
    <fieldset className="prio-pick">
      <legend>{tt('Маңыздылығы', 'Важность')}</legend>
      <div className="prio-opts">
        {PRIORITIES.map(p => (
          <label key={p} className={`prio-opt prio-opt-${p}`}>
            <input type="radio" name="dlPrio" value={p} defaultChecked={value === p} />
            <span>{tt(PRIO_LABEL[p].kk, PRIO_LABEL[p].ru)}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
